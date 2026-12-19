// One pull request on one screen. The left column is the brief: what it is,
// the agent's call, what the change does, its risk, what the agent checked,
// the files and what changed since your last read. The right column is only
// what needs you: your calls, then the diff of every file to read. Sign-off
// is a bar pinned to the foot of the window.

import { h, get, post, toast, plural, ago, prose, openExternal } from "./dom.js";
import { go, refresh, itemHref, showKeys } from "./app.js";
import { diffBlock, loadFile } from "./code.js";
import { levelOf } from "./risk.js";
import { sizeCard, kindOf } from "./size.js";
import { mapCard } from "./map.js";
import { patternsCard } from "./patterns.js";

// W is what the page calls things.
const W = { decision: "Call", decisions: "call", calls: "Your calls", signoff: "Sign-off",
  blocking: "Blocks the merge", ask: "Asks the author", accept: "Accepts it",
  call: { approve: "Approve", "request-changes": "Request changes", "needs-you": "Needs you" } };

const EVENT = { APPROVE: "Approve", COMMENT: "Comment", REQUEST_CHANGES: "Request changes" };
const STAMPED = { APPROVE: "Approved", COMMENT: "Commented", REQUEST_CHANGES: "Changes requested" };

// MOD is the key that goes with Enter to post: Cmd on a Mac, Ctrl elsewhere.
export const MOD = /Mac|iPhone|iPad/.test(navigator.platform || "") ? "⌘" : "Ctrl";

const isDone = (v, id) => !!(v.answers[id] || {}).option;
// isNew says whether a decision first appeared in this read, after the
// reviewer's last one.
const isNew = (v, id) => !!(v.brief && v.brief.since && (v.brief.since.new || []).includes(id));
const newStamp = (v, id) => isNew(v, id) && h("span.stamp.open.sm", "New");
const decN = (v, id) => (v.brief.decisions || []).findIndex((x) => x.id === id) + 1;

// --- moving around the page ------------------------------------------------------

// jump scrolls to a decision (by id) or to "signoff", and puts the keyboard
// on its first control.
function jump(target, focus = true) {
  const el = document.getElementById(target === "signoff" ? "signoff" : "d-" + target);
  if (!el) return;
  el.scrollIntoView({ block: "start", behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
  if (focus) {
    const ctl = el.querySelector(target === "signoff" ? "[data-post], [data-post-notes], button:not([disabled])" : "button.opt");
    if (ctl) ctl.focus({ preventScroll: true });
  }
}
const jumpLink = (target, ...kids) => h("a", { href: "#" + (target === "signoff" ? "signoff" : "d-" + target), onclick: (e) => { e.preventDefault(); jump(target); } }, ...kids);

// scrolledFor is the address the page last scrolled to on its own, so a
// redraw does not pull the reader back to it.
let scrolledFor = "";
function scrollToRoute(S) {
  const r = S.route;
  if (scrolledFor === location.hash) return;
  scrolledFor = location.hash;
  if (r.sheet === "d" && r.id) setTimeout(() => jump(r.id), 0);
  else if (r.sheet === "signoff") setTimeout(() => jump("signoff"), 0);
}

// current is the decision the number keys answer: the one the keyboard is
// in, else the first one whose head is in the upper part of the window.
function current(v) {
  const el = document.activeElement && document.activeElement.closest && document.activeElement.closest("[data-decision]");
  if (el) return el.dataset.decision;
  for (const d of document.querySelectorAll("[data-decision]")) {
    const r = d.getBoundingClientRect();
    if (r.bottom > 80 && r.top < innerHeight * 0.6) return d.dataset.decision;
  }
  return null;
}

export function reviewKeys(S, e) {
  const v = S.review;
  if (!v || !v.brief) return;
  if (e.key === "n" && v.status === "posted" && v.posted) { const r = nextItem(S); if (r) go(itemHref(r)); return; }
  if (e.key === "u") { const d = nextOpen(v, current(v)); if (d) jump(d.id); else toast(`Every ${W.decisions} is answered.`); return; }
  if (e.key === "s") { jump("signoff"); return; }
  if (e.key === "z" && lastAnswer && lastAnswer.key === v.key) { undoAnswer(v); return; }
  if (e.key === "Backspace" && advancedFrom) { e.preventDefault(); const back = advancedFrom; advancedFrom = null; jump(back); return; }
  if (/^[1-9]$/.test(e.key)) {
    const id = current(v);
    const d = id && v.brief.decisions.find((x) => x.id === id);
    const o = d && d.options[Number(e.key) - 1];
    if (o) { e.preventDefault(); answer(v, d, { option: o.id }); }
  }
}

// nextOpen is the first unanswered decision after the one with id after,
// wrapping round to the start; null when every decision is answered.
function nextOpen(v, after) {
  const ds = v.brief.decisions || [];
  const from = ds.findIndex((d) => d.id === after) + 1;
  for (let k = 0; k < ds.length; k++) {
    const d = ds[(from + k) % ds.length];
    if (d.id !== after && !(v.answers[d.id] || {}).option) return d;
  }
  return null;
}

// advancedFrom is the decision an answer moved the reviewer away from, so
// Backspace can bring them back.
let advancedFrom = null;
let advanceTimer;
// lastAnswer is the choice just made and what it replaced, so z can take it
// back: { key, id, prev }.
let lastAnswer = null;

// reviewShortcut handles the keys that work even while the cursor is in a
// field: Cmd or Ctrl with Enter picks the suggested verdict and puts the
// keyboard on Post, so the next Enter posts it. It says whether it took the
// key.
export function reviewShortcut(S, e) {
  if (!(e.metaKey || e.ctrlKey) || e.key !== "Enter" || !S.review || !S.review.brief) return false;
  const pick = document.querySelector("[data-suggested]:not([disabled])");
  const target = pick || document.querySelector("[data-post-notes]");
  if (!target) return false;
  e.preventDefault();
  // A field's last edit is saved on change, before the post reads it.
  if (document.activeElement && document.activeElement.blur) document.activeElement.blur();
  if (pick) {
    choose(S.review.key, pick.dataset.event);
    const btn = document.querySelector("[data-post]");
    if (btn) { btn.scrollIntoView({ block: "center" }); btn.focus({ preventScroll: true }); }
  } else target.click();
  return true;
}

// undoAnswer takes back the answer just given: the decision gets the answer
// it had before (usually none), and the page goes back to it.
async function undoAnswer(v) {
  const u = lastAnswer;
  lastAnswer = null;
  clearTimeout(advanceTimer);
  try { await post("/api/answer", { key: v.key, decision: u.id, option: u.prev.option || "", comment: u.prev.comment || "" }); }
  catch (e) { toast(e.message); return; }
  advancedFrom = null;
  toast(`Took back your answer to ${W.decisions} ${decN(v, u.id)}.`);
  await refresh(true);
  jump(u.id);
}

// drafted is the first words of what an answer will send, so a one-key
// answer still shows what goes out under the reviewer's name.
function drafted(v, o) {
  const text = (o.comment || "").replace(/`/g, "").replace(/\s+/g, " ").trim();
  if (!text) return `${W[o.effect] || o.label}: nothing drafted.`;
  return `${W[o.effect] || o.label}. Drafted: “${text.length > 90 ? text.slice(0, 88).trimEnd() + "…" : text}”`;
}

async function answer(v, d, patch) {
  const cur = v.answers[d.id] || {};
  const next = { option: cur.option || "", comment: cur.comment || "", ...patch };
  // Choosing a different option starts from that option's own draft.
  const chose = patch.option && patch.option !== cur.option;
  if (chose) next.comment = "";
  try { await post("/api/answer", { key: v.key, decision: d.id, ...next }); }
  catch (e) { toast(e.message); return; }
  if (chose) lastAnswer = { key: v.key, id: d.id, prev: cur };
  await refresh(true);
  if (chose) advanceAfter(v, d, d.options.find((o) => o.id === patch.option));
}

// advanceAfter moves on from a decision just answered: to the next open
// one, or to sign-off once none is left. It waits a beat so the choice is
// seen, and stays put if the reviewer starts typing first.
function advanceAfter(v, d, o) {
  clearTimeout(advanceTimer);
  if (o) toast(drafted(v, o), [["z", "takes it back"]]);
  advanceTimer = setTimeout(() => {
    const el = document.activeElement;
    if (el && (el.tagName === "TEXTAREA" || el.tagName === "INPUT")) return;
    const answers = { ...v.answers, [d.id]: { option: "x" } };
    const to = nextOpen({ ...v, answers }, d.id);
    advancedFrom = d.id;
    jump(to ? to.id : "signoff");
  }, 450);
}

// --- the page ---------------------------------------------------------------------

// A review answers six questions, in this order: what is this (the change),
// should I worry (the read), what can only I decide (your calls), can I trust
// it (what the agent checked), where should I look (the files), and what am I
// posting (the verdict, in the bar at the foot of the window).
export function renderReview(S) {
  const v = S.review, b = v.brief;
  const top = topStrip(S, v);
  const banners = bannersOf(v);
  if (!b) return [top, h("article.doc", header(S, v), banners, waiting(v))];
  scrollToRoute(S);
  return [top,
    h("article.doc",
      header(S, v),
      banners,
      facts(v),
      sizeCard(v.key, v.summary && v.summary.size),
      mapCard(v.key, v.map),
      patternsCard(v.brief),
      h("div.rv-cols",
        h("div.rv-main",
          b.since && sinceSection(v),
          decisionsSection(v),
          worthALook(v),
          filesSection(v)),
        checkedAside(v))),
    signoff(S, v)];
}

// topStrip stays at the top of the window: the way back, where you are, when
// it was read, and the ways out.
function topStrip(S, v) {
  const p = v.pr, b = v.brief;
  const decs = (b && b.decisions) || [];
  const answered = decs.filter((d) => isDone(v, d.id)).length;
  return h("header.pr-top",
    h("a.back", { href: "#/" }, "← Inbox"),
    h("span.ref", `${p.owner}/${p.repo} #${p.number}`),
    h("span.grow"),
    b && decs.length > 0 && h("span.narrow-hide", `${answered} of ${plural(decs.length, "call")} answered`),
    b && v.readSha && h("span.read-at.narrow-hide", `Read ${ago(v.readAt)}, at `, h("span.mono", v.readSha.slice(0, 7))),
    moreMenu(v),
    h("button.top-link", { title: "Every key", onclick: () => showKeys() }, "Keys"),
    h("a.top-link", { href: p.url || "#", target: "_blank", rel: "noreferrer", onclick: openExternal }, "Open on GitHub"));
}

// moreMenu holds what you rarely need: how the brief was read, a fresh read,
// and taking the pull request off your queue.
function moreMenu(v) {
  const remove = () => post("/api/remove", { key: v.key }).then(() => go("#/")).catch((e) => toast(e.message));
  return h("details.more",
    h("summary.top-link", "More"),
    h("div.more-menu",
      v.brief && aboutRead(v),
      v.brief && h("button.btn.small", { onclick: () => post("/api/reread", { key: v.key }).then(() => refresh(true), (e) => toast(e.message)) }, "Read it again"),
      h("button.btn.small", { onclick: remove }, "Remove from the queue")));
}

// header is the change: its title, who wrote it, how big it is, about how
// long it takes, and the branches.
function header(S, v) {
  const p = v.pr;
  const mins = v.brief && v.summary && v.summary.minutes;
  return h("header.doc-head",
    h("h1.doc-title", p.title),
    h("div.doc-meta",
      h("span", p.author),
      h("span.mono", `+${p.additions || 0} −${p.deletions || 0}${p.files ? ` in ${plural(p.files, "file")}` : ""}`),
      mins > 0 && h("span", { title: "About how long this takes you" }, `about ${mins} min`),
      p.baseRef && p.headRef && h("span", `${p.baseRef} ← ${p.headRef}`),
      p.draft && h("span.stamp.sm", "Draft")));
}

// heldDraft is someone else's draft the agent leaves unread until it is
// marked ready, unless the user added it by hand.
const heldDraft = (v) => !!v.pr.draft && !(v.pr.why || []).includes("added by hand");

function bannersOf(v) {
  const p = v.pr, b = v.brief, held = heldDraft(v);
  const list = [
    v.summary.pushed && v.status !== "reading" && v.status !== "queued" && h("div.banner.red", held ? `${p.author} pushed since this was read and it is a draft again. Your agent reads it once it's marked ready; your answers carry over for every decision that still stands.`
      : "The author pushed since this was read. A fresh read is queued; your answers carry over for every decision that still stands."),
    held && !v.summary.pushed && b && h("div.banner", `${p.author} turned it back into a draft. Your agent reads it again if it changes by the time it's marked ready.`),
    b && (v.status === "reading" || v.status === "queued") && h("div.banner", h("span.live"), "Reading again: ", h("span", { "data-activity": v.key }, v.activity || "queued"), ". What you see is the earlier read."),
    // A posted review says so in the sign-off bar; only a brief that is gone needs the banner.
    v.status === "posted" && v.posted && !b && h("div.banner", `You posted this review ${ago(v.posted.at)} (${(EVENT[v.posted.event] || v.posted.event).toLowerCase()}). `, h("a", { href: v.posted.url, target: "_blank", rel: "noreferrer", onclick: openExternal }, "See it on GitHub")),
  ].filter(Boolean);
  return list.length ? h("div.doc-banners", list) : null;
}

function waiting(v) {
  if (heldDraft(v) && v.status === "queued") {
    return h("div.block",
      h("h2.sec-h", `${v.pr.author} is still drafting this`),
      h("p.lede", "Your agent reads it once it's marked ready for review, so you don't spend a read on work in progress. It comes back to your inbox then."),
      h("div.row", h("button.btn.quiet", { onclick: () => post("/api/remove", { key: v.key }).then(() => go("#/")).catch((e) => toast(e.message)) }, "Remove from the queue")));
  }
  if (v.status === "failed") {
    return h("div.block",
      h("h2.sec-h", "This one could not be read"),
      h("pre.code.out.wrap", v.error),
      h("div.row", h("button.btn.primary", { onclick: () => post("/api/reread", { key: v.key }).then(() => refresh(true)).catch((e) => toast(e.message)) }, "Try again"),
        h("button.btn.quiet", { onclick: () => post("/api/remove", { key: v.key }).then(() => go("#/")).catch((e) => toast(e.message)) }, "Remove from the queue")));
  }
  return h("div.block",
    h("h2.sec-h", "Your agent is reading this"),
    h("p.lede", "It has the branch and the commit it forked from checked out side by side. It runs both, checks what the description claims, and comes back with what it proved, what it could not, which files you should read, and where you are needed."),
    h("div.pencil", h("div.label", "Now"), h("div", h("span.live"), h("span", { "data-activity": v.key }, v.activity || "Queued"))),
    h("p.small.muted", "You can leave. Docket tells you when it is ready."));
}

// --- 1 and 2. what it does, its risk, and the agent's read ------------------------------
// facts puts the three things that answer "should I worry?" side by side.
function facts(v) {
  const b = v.brief;
  const level = levelOf(b.risk);
  const word = W.call[b.call] || b.call;
  const fact = (label, ...body) => h("div.fact", h("span.label", label), h("div.fact-body", ...body));
  return h("section.card.facts", { id: "what", "aria-label": "The change and the read" },
    fact("What it does", prose(b.summary)),
    fact("Risk", level
      ? [h("b" + (level === "high" ? ".red" : ""), `${level[0].toUpperCase()}${level.slice(1)}.`), " ", prose(b.risk.why)]
      : h("span.muted", "Not scored. The agent gave no risk for this change.")),
    fact("The agent’s read", h("b", `${word}.`), " ", prose(b.callWhy)));
}

// --- 4. what the agent checked ---------------------------------------------------------
// checkedAside is the evidence: the claims and whether they held, what the
// agent ran and what came back, and what the description never mentions.
const MARK = { proved: ["✓", "", "Held"], contradicted: ["✕", ".broke", "Broke"], unproven: ["?", ".open", "Untested"], unstated: ["+", ".open", "Not in the description"] };
function checkedAside(v) {
  const claims = v.brief.claims || [];
  const stated = claims.filter((c) => c.status !== "unstated");
  const unstated = claims.filter((c) => c.status === "unstated");
  const held = stated.filter((c) => c.status === "proved").length;
  const claimLi = (c) => {
    const [mark, cls, word] = MARK[c.status] || ["·", "", c.status];
    const n = c.decision ? decN(v, c.decision) : 0;
    return h("div.claim-li",
      h("span.claim-mark" + cls, { "aria-label": word }, mark),
      h("div.stack", { class: "gap-s" },
        h("span.claim-text", prose(c.text)),
        h("span.claim-ev", c.status === "unstated" ? "" : `${word}. `, prose(c.evidence),
          n > 0 && [" ", jumpLink(c.decision, `See call ${n}.`)])));
  };
  const ran = ranOf(v);
  return h("aside.rv-aside", { "aria-labelledby": "checked-h" },
    h("h2.sec-h", { id: "checked-h" }, "What the agent checked"),
    h("div.card.checked",
      h("div.ck-part",
        h("span.label", stated.length ? `Claims in the description · ${held} of ${stated.length} held` : "Claims in the description"),
        stated.length ? stated.map(claimLi) : h("span.small.muted", "The description makes no claims to check.")),
      ran.length > 0 && h("div.ck-part",
        h("span.label", "What it ran"),
        ran.map((e) => h("div.ran", h("span.mono", e.command || e.title),
          e.passed === false ? h("span.fails", "fails") : e.passed === true ? h("span.passes", "passes") : h("span.passes", "ran")))),
      h("div.ck-part",
        h("span.label", "Not in the description"),
        unstated.length ? unstated.map(claimLi) : h("span.small.muted", "Nothing. Every change is one the description names."))));
}

// ranOf is every command or probe the agent ran for the calls, once each.
function ranOf(v) {
  const seen = new Set(), out = [];
  for (const d of v.brief.decisions || []) {
    for (const e of d.evidence || []) {
      if (e.kind !== "run" && e.kind !== "probe") continue;
      const k = e.command || e.title;
      if (seen.has(k)) continue;
      seen.add(k);
      out.push(e);
    }
  }
  return out;
}

// --- 3. your calls ---------------------------------------------------------------------
// code draws one file's diff as part of this review, so it can open the lines
// around a change and link them to GitHub at the commit that was read.
const code = (v) => (fd) => diffBlock(fd, { key: v.key, owner: v.pr.owner, repo: v.pr.repo, sha: v.readSha, fullText: v.fullText, unified: true, wrap: true });

function decisionsSection(v) {
  const decs = v.brief.decisions || [];
  if (!decs.length) {
    return h("section.rv-sec", { id: "calls", "aria-labelledby": "calls-h" },
      h("h2.sec-h", { id: "calls-h" }, W.calls, h("span.n", " · none")),
      h("div.card.calls-none", readRows(v).length
        ? "Nothing here needs your judgment. If you want to look anyway, the lines worth reading are below."
        : "Nothing here needs your judgment."));
  }
  const open = decs.filter((d) => !isDone(v, d.id)).length;
  return h("section.rv-sec", { id: "calls", "aria-labelledby": "calls-h" },
    h("h2.sec-h", { id: "calls-h" }, decs.length === 1 ? "Your call" : W.calls,
      h("span.n", ` · ${open ? `${open} of ${decs.length} open` : "all answered"}`)),
    decs.map((d, i) => decisionCard(v, d, i + 1, decs.length)));
}

// whyOf says why a decision is a question at all.
function whyOf(v, d) {
  const claims = (v.brief.claims || []).filter((c) => c.decision === d.id);
  return claims.some((c) => c.status === "contradicted") ? "The description says otherwise"
    : claims.some((c) => c.status === "unproven") ? "The description claims it, nothing proved it"
    : claims.some((c) => c.status === "unstated") ? "The pull request doesn’t mention it"
    : "Only you can answer it";
}

function evidenceOf(d) {
  return (d.evidence || []).map((e) => {
    const ran = e.kind === "probe" || e.kind === "run" || e.code;
    const verb = e.passed === false ? "✕ Fails" : e.passed === true ? "✓ Passes"
      : e.kind === "probe" ? "Probe" : e.kind === "run" ? "Ran" : e.kind === "search" ? "Searched" : "Read";
    const body = [
      e.output && (ran ? h("pre.code.out.wrap", e.output) : h("p.small", prose(e.output))),
      e.code && h("pre.code.wrap", e.code),
      e.command && h("div.small.mono.muted", "$ " + e.command),
      e.file && h("div.small.muted", "Saved as ", h("span.mono", e.file), " in this review's folder, so it can be rerun."),
    ].filter(Boolean);
    const head = [h("span.ev-verb" + (e.passed === false ? ".fails" : ""), verb), h("span.ev-title", prose(e.title))];
    return body.length ? h("details.ev", h("summary", head), h("div.ev-body", body)) : h("div.ev.flat", head);
  });
}

// EFFECT says what an option does to the verdict, in a word or two.
const EFFECT = { blocking: "Requests changes", accept: "Accepts", ask: "Comments" };

function decisionCard(v, d, n, count) {
  const a = v.answers[d.id] || {};
  const chosen = d.options.find((o) => o.id === a.option);
  const where = d.anchor && d.anchor.path ? `${d.anchor.path.split("/").pop()} line ${d.anchor.line}` : "";
  const hot = v.hotDiffs[d.id] || [];
  const asks = (v.asks || []).filter((q) => q.decision === d.id);
  const askInput = h("input.field", { placeholder: "Ask the agent to check something", "aria-label": "Question for the agent" });
  const ask = async () => {
    if (!askInput.value.trim()) return;
    try { await post("/api/ask", { key: v.key, decision: d.id, question: askInput.value }); askInput.value = ""; refresh(true); }
    catch (e) { toast(e.message); }
  };
  askInput.addEventListener("keydown", (e) => { if (e.key === "Enter") ask(); });
  const comment = chosen && h("textarea.field", { rows: 3, id: "comment-" + d.id, value: a.comment || chosen.comment || "",
    onchange: (e) => answer(v, d, { comment: e.target.value === chosen.comment ? "" : e.target.value }) });
  const label = chosen && chosen.effect === "accept" ? "A note to post, if you want one" : where ? `Posts on ${where}` : "Posts in the review";
  const evidence = evidenceOf(d);
  return h("article.dec" + (a.option ? ".done" : ""), { id: "d-" + d.id, "data-decision": d.id, "aria-labelledby": "dh-" + d.id },
    h("div.dec-top",
      h("div.dec-kick", count > 1 && h("span", `${n} of ${count} ·`), h("span", whyOf(v, d)), newStamp(v, d.id),
        a.option && h("span.stamp.sm", "Answered")),
      h("h3.dec-hl", { id: "dh-" + d.id, title: d.headline || null }, prose(d.title || d.headline)),
      d.detail && h("p.dec-detail", prose(d.detail))),
    hot.length > 0 && h("div.block", { class: "gap-u" }, hot.map((fd) => code(v)(fd))),
    evidence.length > 0 && h("div.evs", evidence),
    h("fieldset.opts", { style: { border: 0, margin: 0, padding: 0 } },
      h("legend.dec-q", { style: { padding: 0, marginBottom: "8px" } }, prose(d.question)),
      d.options.map((o, i) =>
        h("button.opt", { "aria-pressed": String(a.option === o.id), title: `Press ${i + 1}`, onclick: () => answer(v, d, { option: a.option === o.id ? "" : o.id }) },
          h("span.opt-k", { "aria-hidden": "true" }, i + 1),
          h("span.opt-b", h("b", o.label), o.detail && h("small", prose(o.detail))),
          h("span.opt-fx", EFFECT[o.effect] || o.effect)))),
    comment && h("div.dec-comment",
      h("label.label", { for: "comment-" + d.id }, label),
      comment,
      h("div.small.muted", (chosen.comment ? "Drafted by the agent. It goes out under your name, so make it yours. " : "") + "Nothing posts until you sign.")),
    h("details.dec-ask", { open: asks.length > 0 || null },
      h("summary", h("span", "Ask the agent a follow-up")),
      h("div.block", { class: "gap-u" },
        asks.map((q) => h("div.block", { class: "gap-s" }, h("div.small", { class: "strong" }, q.question),
          h("div.thread.small", { "data-ask": q.id }, q.pending ? "" : q.answer), q.pending && h("div.small.muted", h("span.live"), "The agent is looking"))),
        h("div.row", { class: "one-line gap-u" }, askInput, h("button.btn.small", { onclick: ask }, "Ask")))));
}

// --- 5. the files ---------------------------------------------------------------------------

// diffURL is the file's place in the pull request's diff on GitHub, which
// names a file by the SHA-256 of its path. Until that is worked out, or when
// the window cannot, it is the pull request's list of files.
function diffLink(v, path) {
  const base = v.pr.url ? v.pr.url.replace(/\/$/, "") + "/files" : "#";
  const a = h("a.fl-path", { href: base, target: "_blank", rel: "noreferrer", onclick: openExternal }, path);
  if (v.pr.url && window.crypto && crypto.subtle) {
    crypto.subtle.digest("SHA-256", new TextEncoder().encode(path)).then((buf) => {
      a.href = base + "#diff-" + [...new Uint8Array(buf)].map((x) => x.toString(16).padStart(2, "0")).join("");
    }).catch(() => {});
  }
  return a;
}

// fileRows pairs the brief's files with their counts in the diff, in the
// brief's order: the ones to read first.
function fileRows(v) {
  const all = v.files || [];
  const rows = (v.brief.files || []).map((f) => {
    const st = all.find((x) => x.path === f.path || x.oldPath === f.path);
    return { f, st, path: st ? st.path : f.path };
  });
  return [...rows.filter((r) => r.f.look === "read"), ...rows.filter((r) => r.f.look !== "read")];
}
const readRows = (v) => fileRows(v).filter((r) => r.f.look === "read");

const counts = (st) => st && h("span.fl-n", st.binary ? "binary" : `+${st.additions} −${st.deletions}`);

// shown keeps each file's diff once it has loaded, so a redraw draws it at
// once instead of waiting on the server again.
const shown = new Map();
// folded is the files the reviewer opened or closed, by review, so a redraw keeps them so.
const folded = {};

// fileDiff is a file's whole diff, loaded when it is first shown.
function fileDiff(v, r) {
  const ctx = { key: v.key, owner: v.pr.owner, repo: v.pr.repo, sha: v.readSha, fullText: v.fullText, unified: true, wrap: true };
  const k = v.key + "@" + v.readSha + "\n" + r.path;
  const box = h("div.rd", { id: "rd-" + r.path, "data-key": v.key + "\n" + r.path });
  const fill = (fd) => box.replaceChildren(fd.hunks && fd.hunks.length ? diffBlock(fd, ctx)
    : h("div.small.muted", h("span.mono", r.path), fd.missing ? ` · ${fd.missing}` : " · no lines to show"));
  if (shown.has(k)) fill(shown.get(k));
  else {
    box.append(h("div.small.muted", "Opening…"));
    loadFile(v.key, r.path).then((fd) => { shown.set(k, fd); fill(fd); },
      (e) => box.replaceChildren(h("div.small.muted", `Could not be opened: ${e.message}`), h("div", diffLink(v, r.path))));
  }
  return box;
}

// worthALook is the one file to read when nothing needs a call: optional,
// and right there.
function worthALook(v) {
  if ((v.brief.decisions || []).length) return null;
  const read = readRows(v);
  if (!read.length) return null;
  const r = read[0];
  return h("section.rv-sec", { id: "worth", "aria-labelledby": "worth-h" },
    h("h2.sec-h", { id: "worth-h" }, "Worth a look", h("span.n", ` · ${plural(read.length, "file")}, optional`)),
    h("p.small.text-2", prose(r.f.why)),
    fileDiff(v, r));
}

// filesSection lists every changed file once: Read, with its diff a click
// away, or Vouched, with what the agent ran to be sure.
function filesSection(v) {
  const rows = fileRows(v);
  if (!rows.length) return null;
  const set = folded[v.key] || (folded[v.key] = new Map());
  // A file whose lines a call already shows starts folded: no second copy of the same diff.
  const inCall = new Set(Object.values(v.hotDiffs || {}).flat().map((fd) => fd.path));
  const worth = !(v.brief.decisions || []).length && readRows(v)[0];
  if (worth) inCall.add(worth.path);
  const isOpen = (path) => set.has(path) ? set.get(path) : !inCall.has(path);
  const size = v.summary && v.summary.size;
  const badge = (r) => r.f.look === "read" ? h("span.stamp.sm.solid", "Read")
    : h("span.stamp.sm", kindOf(size, r.path) === "generated" ? "Generated" : "Vouched");
  const status = (r) => r.st && r.st.status !== "modified" && h("span.stamp.sm.faint", r.st.status);
  return h("section.rv-sec", { id: "files", "aria-labelledby": "files-h" },
    h("h2.sec-h", { id: "files-h" }, "Files", h("span.n", ` · ${rows.length}`)),
    h("div.card.files", rows.map((r) => {
      if (r.f.look !== "read") {
        return h("div.fl", h("div.fl-row",
          h("div.fl-who", h("span", diffLink(v, r.path), " ", status(r)), r.f.why && h("span.fl-why", prose(r.f.why))),
          counts(r.st), badge(r)));
      }
      const det = h("details.fl", { open: isOpen(r.path) || null, ontoggle: (e) => set.set(r.path, e.target.open) },
        h("summary",
          h("div.fl-who", h("span.fl-path", r.path, " ", status(r)),
            r.f.why && h("span.fl-why", prose(r.f.why)), inCall.has(r.path) && h("span.fl-why", worth && worth.path === r.path ? "It is under Worth a look, above." : "Its lines are in your call above.")),
          counts(r.st), badge(r)));
      // The diff is drawn when the file is open, and only then.
      const body = h("div.fl-diff");
      const draw = () => { if (det.open && !body.firstChild) body.append(fileDiff(v, r)); };
      det.append(body);
      det.addEventListener("toggle", draw);
      draw();
      return det;
    })));
}

// --- since your last read --------------------------------------------------------------
function sinceSection(v) {
  const s = v.brief.since;
  const decs = v.brief.decisions || [];
  return h("section.rv-sec", { id: "since", "aria-labelledby": "since-h" },
    h("h2.sec-h", { id: "since-h" }, "Since your last read"),
    h("div.card.since",
      h("p", prose(s.summary)),
      (s.resolved || []).length > 0 && h("p.small", `Resolved by the push: ${plural(s.resolved.length, "earlier call")} (${s.resolved.join(", ")}).`),
      (s.new || []).length > 0 && h("div.small", `New in this read: `, (s.new || []).map((id, i) => {
        const d = decs.find((x) => x.id === id);
        return [i ? ", " : "", d ? jumpLink(id, d.headline || d.title) : id];
      })),
      h("p.small.muted", "Your earlier answers carry over for every one that still stands.")));
}

// --- 9. sign-off ----------------------------------------------------------------------------

// A comment's failing probe rides at its end as a folded block. On the page
// it is an attachment: the words are the reviewer's, and the probe goes with
// them unless they take it off.
const PROBE = /\n\n<details><summary>([^<]*)<\/summary>([\s\S]*)<\/details>\s*$/;
// dropped lists the comments whose probe the reviewer took off, by review.
const dropped = {};
const commentID = (c) => c.decision || `${c.path}:${c.line}:${c.body.slice(0, 40)}`;
function splitProbe(key, c) {
  const m = (c.body || "").match(PROBE);
  if (!m) return { ...c };
  return { ...c, body: c.body.slice(0, m.index), extra: m[0], extraTitle: m[1].trim(), extraText: m[2].replace(/```\n?/g, "").trim() };
}
const keeps = (key, c) => !(dropped[key] || new Set()).has(commentID(c));
// outgoing is the comments as they post: each with its attachment back on.
const outgoing = (key, comments) => comments.map(({ extra, extraTitle, extraText, ...c }) => ({ ...c, body: c.body + (extra && keeps(key, c) ? extra : "") }));

function commentList(v, comments, emptyText) {
  const key = v.key;
  if (!comments.length) return h("p.small.muted", emptyText);
  return h("ul.outgoing", comments.map((c) => {
    const n = c.decision ? decN(v, c.decision) : 0;
    return h("li.out",
      h("div.out-head",
        h("span.stamp.sm" + (c.label === "Blocking" ? ".contra" : c.label === "Question" ? ".open" : ""), c.label),
        h("span.small.mono.muted", c.inline ? `${c.path}:${c.line}` : "In the review body"),
        n > 0 && jumpLink(c.decision, h("span.small", `Edit under ${W.decisions} ${n}`))),
      h("div.out-body", prose(c.body)),
      c.extra && h("div.attach",
        h("details", h("summary", h("span.label", `Attached: ${c.extraTitle}`)), h("pre.code.out.wrap", c.extraText)),
        h("label.check.small", h("input", { type: "checkbox", checked: keeps(key, c), onchange: (e) => {
          const set = dropped[key] || (dropped[key] = new Set());
          if (e.target.checked) set.delete(commentID(c)); else set.add(commentID(c));
        } }), "Send it with the comment, so the author can rerun it")));
  }));
}

// summaryText keeps the review summary the reviewer is writing across
// redraws, by review; chosenEvent the verdict they picked.
const summaryText = {};
const chosenEvent = {};
function choose(key, event) {
  chosenEvent[key] = event;
  for (const b of document.querySelectorAll("[data-event]")) b.setAttribute("aria-pressed", String(b.dataset.event === event));
  const p = document.querySelector("[data-post]");
  if (p) { p.disabled = false; p.textContent = `Post · ${EVENT[event]}`; }
}

// signoff is the bar pinned to the foot of the window: the verdict, why
// Approve is locked, a note, what will post (folded), and Post.
function signoff(S, v) {
  const d = S.draft;
  const bar = (...kids) => h("footer.rv-bar", { id: "signoff", "aria-label": W.signoff }, h("div.rv-bar-in", ...kids));
  if (!d) return bar(h("span.muted", "Loading…"));
  if (v.status === "posted" && v.posted && S.repost !== v.key) return bar(posted(S, v));
  const comments = (d.comments || []).map((c) => splitProbe(v.key, c));
  const locked = (d.locks || []).length > 0, suggested = d.event;
  let event = chosenEvent[v.key];
  if (!event || (event === "APPROVE" && locked)) event = suggested === "APPROVE" && locked ? "" : suggested;
  chosenEvent[v.key] = event;
  const box = h("textarea.field.rv-note", { rows: 1, id: "review-note", "data-kept": "", value: summaryText[v.key] || d.body || "", "aria-label": "A note in your own words",
    placeholder: "Add a note in your own words (optional)",
    oninput: (e) => { summaryText[v.key] = e.target.value; } });
  const btn = (ev, label, disabled) => h("button", {
    disabled: disabled || null, "aria-pressed": String(event === ev), "data-event": ev, "data-suggested": suggested === ev && !disabled ? "" : null,
    title: suggested === ev && !disabled ? "The agent's suggestion" : null,
    onclick: () => choose(v.key, ev),
  }, disabled ? `${label} · locked` : label);
  const postBtn = h("button.btn.post", { "data-post": "", disabled: !event || null, onclick: (e) => send(S, v, chosenEvent[v.key], summaryText[v.key] || "", comments, e) },
    event ? `Post · ${EVENT[event].toLowerCase()}` : "Post");
  const sha = v.readSha ? v.readSha.slice(0, 7) : "the commit that was read";
  const inline = comments.filter((c) => c.inline && c.body.trim()).length;
  const warns = d.warnings || [];
  const decs = v.brief.decisions || [];
  const open = decs.filter((x) => !isDone(v, x.id)).length;
  const note = locked ? reason(v, d.locks[0])
    : !decs.length ? "Nothing to answer."
    : open ? `Answer your ${open === 1 ? "call" : `${open} calls`} to post.`
    : "Every call answered.";
  return bar(
    h("div.seg", { role: "group", "aria-label": "Verdict" },
      btn("REQUEST_CHANGES", "Request changes"),
      btn("COMMENT", "Comment"),
      btn("APPROVE", "Approve", locked)),
    h("span.bar-note", note),
    box,
    h("details.bar-out",
      h("summary", `${plural(comments.length, "comment")}${warns.length ? ` · ${plural(warns.length, "warning")}` : ""}`),
      h("div.bar-pop",
        locked && h("div.locks", h("div.small", "Approve unlocks when none of these remain:"),
          h("ul.small", d.locks.map((l) => h("li", reason(v, l))))),
        warns.length > 0 && h("ul.small.muted.warns", warns.map((w) => h("li", reason(v, w)))),
        h("h3.sec-h", `What will post · ${plural(comments.length, "comment")}`),
        commentList(v, comments, decs.length ? "No comments yet. Each call you answer drafts one here." : "No comments. Nothing in this change needed one."),
        h("p.small.muted", `Posts to GitHub on ${sha}${inline ? `, with ${plural(inline, "inline comment")}` : ""}.`))),
    postBtn);
}

// reason makes a lock or warning lead to the decision behind it.
function reason(v, r) {
  const n = r.decision ? decN(v, r.decision) : 0;
  return n ? jumpLink(r.decision, `${r.text} → ${W.decision} ${n}`) : h("span", prose(r.text));
}

async function send(S, v, event, body, comments, ev) {
  const btn = ev && ev.currentTarget;
  if (!event) return;
  if (btn) btn.disabled = true;
  try {
    await post("/api/post", { key: v.key, event, body, comments: outgoing(v.key, comments) });
    S.repost = null;
    delete summaryText[v.key];
    delete chosenEvent[v.key];
    delete dropped[v.key];
    // What is posted is past taking back with a key.
    lastAnswer = null;
    toast("Posted to GitHub.");
    await refresh(true);
    jump("signoff", false);
  } catch (e) {
    toast(e.message);
    if (btn) btn.disabled = false;
  }
}

// posted replaces the verdicts once the review is up: what went, and the way
// on to whatever the inbox has next.
function posted(S, v) {
  const next = nextItem(S);
  const sha = v.posted.sha ? v.posted.sha.slice(0, 7) : "";
  return [
    h("div.bar-done",
      h("b", STAMPED[v.posted.event] || "Posted"), ` ${ago(v.posted.at)}${sha ? ` on ${sha}` : ""}. `,
      v.posted.url && h("a", { href: v.posted.url, target: "_blank", rel: "noreferrer", onclick: openExternal }, "See it on GitHub")),
    h("button.btn.quiet.small", { onclick: () => { S.repost = v.key; refresh(true); } }, "Post another review"),
    h("span.grow"),
    next
      ? h("div.bar-next",
        h("div.small.text-2", "Next up · ", h("span.mono", `${next.pr.owner}/${next.pr.repo} #${next.pr.number}`), next.mine ? " · yours" : ""),
        h("div.bar-next-t", next.pr.title))
      : h("span.small.muted", "Nothing else to do"),
    next ? h("a.btn.red", { href: itemHref(next), title: "n opens it" }, `${next.action} · ${next.minutes} min →`) : h("a.btn", { href: "#/" }, "Back to your inbox"),
  ];
}

// --- what is behind More --------------------------------------------------------------------
function aboutRead(v) {
  const took = v.readTookSeconds ? ` in ${Math.max(1, Math.round(v.readTookSeconds / 60))} min` : "";
  return h("p.small.muted", `Read by ${v.agent || "the agent"}${v.model && v.model !== v.agent ? ` (${v.model})` : ""}${took}, ${ago(v.readAt)}, at `, h("span.mono", (v.readSha || "").slice(0, 7)), `. About ${Math.max(v.summary.minutes || 0, 1)} min of your time.`,
    v.isolation === "soft" ? " It used its own tools, so Docket's directory limits were not enforced." : "");
}

// nextItem is the first thing in the inbox to do after this review: the
// inbox's own order, so it may be one of the user's pull requests.
export function nextItem(S) {
  return ((S.st && S.st.inbox) || []).find((it) => it.key !== S.route.key && it.band === "needs-you") || null;
}

// loadDraft reads what sign-off would post for a review.
export const loadDraft = (key) => get("/api/draft?key=" + encodeURIComponent(key));

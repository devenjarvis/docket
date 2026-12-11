// One pull request on one page, read top to bottom: what it is, the agent's
// call, what the change does, its risk, what the agent checked, the calls
// that are yours, where to look, what changed since your last read, and
// sign-off. A self-review is the same page, with findings to settle and a
// wrap-up instead of a verdict.

import { h, get, post, toast, plural, ago, prose, openExternal } from "./dom.js";
import { go, refresh, itemHref } from "./app.js";
import { act } from "./conversation.js";
import { mineHref } from "./mine.js";
import { diffBlock } from "./code.js";
import { riskLine } from "./risk.js";

// A claim's status, and the stamp it is printed with.
const CLAIM = { proved: ["Proved", ""], contradicted: ["Contradicted", ".contra"], unproven: ["Unproven", ".open"], unstated: ["Unstated", ".faint"] };

// words are what the page calls things: a review for someone else, or a
// self-review of the user's own pull request, where a decision is a finding
// and sign-off is the wrap-up.
const REVIEW_WORDS = { decision: "Decision", decisions: "decision", calls: "Your calls", signoff: "Sign-off",
  blocking: "Blocks the merge", ask: "Asks the author", accept: "Accepts it",
  call: { approve: "Approve", "request-changes": "Request changes", "needs-you": "Needs you" } };
const SELF_WORDS = { decision: "Finding", decisions: "finding", calls: "Your findings", signoff: "Wrap up",
  blocking: "Fix first", ask: "Note for reviewers", accept: "Fine as is",
  call: { approve: "Ready for review", "request-changes": "Fix before review", "needs-you": "Needs you" } };
export const words = (v) => (v && v.self ? SELF_WORDS : REVIEW_WORDS);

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
  if (e.key === "u") { const d = nextOpen(v, current(v)); if (d) jump(d.id); else toast(`Every ${words(v).decisions} is answered.`); return; }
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
  toast(`Took back your answer to ${words(v).decisions} ${decN(v, u.id)}.`);
  await refresh(true);
  jump(u.id);
}

// drafted is the first words of what an answer will send, so a one-key
// answer still shows what goes out under the reviewer's name.
function drafted(v, o) {
  const W = words(v);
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

export function renderReview(S) {
  const v = S.review, b = v.brief;
  const top = topStrip(S, v);
  const banners = bannersOf(v);
  if (!b) return [top, h("article.doc", header(S, v), banners, waiting(v))];
  scrollToRoute(S);
  return [top, h("article.doc",
    header(S, v),
    banners,
    callSection(v),
    section("summary", "What it does", h("p.doc-summary", prose(b.summary))),
    section("risk", "Risk", riskLine(b.risk)),
    claimsSection(v),
    decisionsSection(v),
    filesSection(v),
    b.since && sinceSection(v),
    v.self ? wrapUp(S, v) : signoff(S, v),
    aboutRead(v),
    keysLine(S, v))];
}

function section(id, title, ...kids) {
  return h("section.doc-sec", { id, "aria-labelledby": id + "-h" }, h("h2.sec-h", { id: id + "-h" }, title), ...kids);
}

// topStrip stays at the top of the window: the way back, where you are with
// your calls, and the ways out.
function topStrip(S, v) {
  const p = v.pr, b = v.brief, W = words(v);
  const decs = (b && b.decisions) || [];
  const answered = decs.filter((d) => isDone(v, d.id)).length;
  return h("header.pr-top",
    h("a.brand", { href: "#/", title: "Back to your inbox" }, "Docket"),
    h("a.back", { href: "#/" }, "← Inbox"),
    h("span.ref", `${p.owner}/${p.repo} #${p.number}`),
    h("span.grow"),
    b && decs.length > 0 && h("span.small.text-2", `${answered} of ${plural(decs.length, W.decisions)} answered`),
    b && h("a.top-link", { href: "#signoff", onclick: (e) => { e.preventDefault(); jump("signoff"); } }, `${W.signoff} ↓`),
    v.self ? h("a.top-link", { href: mineHref(v.key) }, "Your pull request")
      : h("a.top-link", { href: "#/", onclick: (ev) => { ev.preventDefault(); post("/api/remove", { key: v.key }).then(() => go("#/")).catch((e) => toast(e.message)); } }, "Remove from the queue"));
}

// ciStatus says how the pull request's checks stand, when Docket knows: it
// does for the user's own pull requests.
function ciStatus(S, v) {
  const m = (S.st.mine || []).find((x) => `${x.pr.owner}/${x.pr.repo}#${x.pr.number}` === v.key);
  const checks = (m && m.checks) || [];
  if (!checks.length) return null;
  const done = checks.filter((c) => c.status === "COMPLETED");
  const failed = done.filter((c) => !["SUCCESS", "NEUTRAL", "SKIPPED"].includes(c.conclusion)).length;
  if (failed) return h("span.stamp.contra.sm", `CI: ${failed} failing`);
  if (done.length < checks.length) return h("span.stamp.open.sm", "CI running");
  return h("span.stamp.sm", "CI passing");
}

function header(S, v) {
  const p = v.pr;
  return h("header.doc-head",
    h("h1.doc-title", p.title),
    h("div.doc-meta",
      h("span", v.self ? "Your pull request" : `By ${p.author}`),
      h("span.mono", `${p.owner}/${p.repo}#${p.number}`),
      h("span.mono", h("span", `+${p.additions || 0}`), " ", h("span", `−${p.deletions || 0}`), p.files ? ` in ${plural(p.files, "file")}` : ""),
      p.draft && h("span.stamp.faint.sm", "Draft"),
      ciStatus(S, v),
      h("a", { href: p.url || "#", target: "_blank", rel: "noreferrer", onclick: openExternal }, "Open on GitHub")));
}

// heldDraft is someone else's draft the agent leaves unread until it is
// marked ready, unless the user added it by hand.
const heldDraft = (v) => !!v.pr.draft && !v.self && !(v.pr.why || []).includes("added by hand");

function bannersOf(v) {
  const p = v.pr, b = v.brief, held = heldDraft(v);
  const list = [
    v.summary.pushed && v.status !== "reading" && v.status !== "queued" && h("div.banner.red", v.self
      ? ["You pushed since this was read. Your answers carry over to the next read for every finding that still stands. ", h("button.btn.small", { onclick: () => post("/api/self", { key: v.key }).then(() => refresh(true), (e) => toast(e.message)) }, "Read it again")]
      : held ? `${p.author} pushed since this was read and it is a draft again. Your agent reads it once it's marked ready; your answers carry over for every decision that still stands.`
      : "The author pushed since this was read. A fresh read is queued; your answers carry over for every decision that still stands."),
    held && !v.summary.pushed && b && h("div.banner", `${p.author} turned it back into a draft. Your agent reads it again if it changes by the time it's marked ready.`),
    b && (v.status === "reading" || v.status === "queued") && h("div.banner", h("span.live"), "Reading again: ", h("span", { "data-activity": v.key }, v.activity || "queued"), ". What you see is the earlier read."),
    v.status === "posted" && v.posted && h("div.banner", `You posted this review ${ago(v.posted.at)} (${(EVENT[v.posted.event] || v.posted.event).toLowerCase()}). `, h("a", { href: v.posted.url, target: "_blank", rel: "noreferrer", onclick: openExternal }, "See it on GitHub")),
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
      h("div.row", h("button.btn.primary", { onclick: () => post(v.self ? "/api/self" : "/api/reread", { key: v.key }).then(() => refresh(true)).catch((e) => toast(e.message)) }, "Try again"),
        !v.self && h("button.btn.quiet", { onclick: () => post("/api/remove", { key: v.key }).then(() => go("#/")).catch((e) => toast(e.message)) }, "Remove from the queue")));
  }
  return h("div.block",
    h("h2.sec-h", v.self ? "Your agent is reviewing your pull request" : "Your agent is reading this"),
    h("p.lede", v.self
      ? "It reads it the way you read other people's: it runs the branch and the commit it forked from side by side, checks what the description claims, and comes back with what a reviewer would stop on, so you can settle it before anyone else looks."
      : "It has the branch and the commit it forked from checked out side by side. It runs both, checks what the description claims, and comes back with what it proved, what it could not, which files you should read, and where you are needed."),
    h("div.pencil", h("div.label", "Now"), h("div", h("span.live"), h("span", { "data-activity": v.key }, v.activity || "Queued"))),
    h("p.small.muted", "You can leave. Docket tells you when it is ready."));
}

// --- 2. the agent's call -------------------------------------------------------------
function callSection(v) {
  const b = v.brief, W = words(v);
  const word = W.call[b.call] || b.call;
  return h("section.doc-sec.call", { id: "call", "aria-label": "The agent's call" },
    h("div.label", v.self ? "Your agent suggests" : "The agent suggests"),
    h("div.call-word", word),
    h("p.call-why", prose(b.callWhy)),
    h("p.small.muted", v.self ? "A suggestion. You settle each finding below." : "A suggestion, not a verdict. You choose what posts, at the bottom of the page."));
}

// --- 5. what the agent checked ---------------------------------------------------------
function claimsSection(v) {
  const claims = v.brief.claims || [];
  const count = (st) => claims.filter((c) => c.status === st).length;
  const tally = Object.entries(CLAIM).map(([st, [word]]) => [count(st), word.toLowerCase()]).filter(([n]) => n).map(([n, w]) => `${n} ${w}`).join(", ");
  return section("checked", "What the agent checked",
    claims.length ? [
      h("p.small.muted", `${plural(claims.length, "claim")}: ${tally}. Open one for its evidence.`),
      h("ul.claims", claims.map((c) => {
        const [word, cls] = CLAIM[c.status] || [c.status, ""];
        const n = c.decision ? decN(v, c.decision) : 0;
        return h("li", h("details.claim",
          h("summary", h("span.stamp.sm" + cls, word), h("span.claim-text", prose(c.text))),
          h("div.claim-ev", h("p", prose(c.evidence)),
            n > 0 && jumpLink(c.decision, `${words(v).decision} ${n}: ${(v.brief.decisions[n - 1].headline || v.brief.decisions[n - 1].title)}`))));
      }))]
      : h("p.muted", "The description makes no checkable claims."));
}

// --- 6. your calls ---------------------------------------------------------------------
// code draws one file's diff as part of this review, so it can open the lines
// around a change and link them to GitHub at the commit that was read.
const code = (v) => (fd) => diffBlock(fd, { key: v.key, owner: v.pr.owner, repo: v.pr.repo, sha: v.readSha, fullText: v.fullText, unified: true, wrap: true });

function decisionsSection(v) {
  const decs = v.brief.decisions || [], W = words(v);
  if (!decs.length) {
    return section("calls", W.calls, h("p.muted", v.self ? "Your agent found nothing a reviewer would stop on." : "Nothing here needs your judgment."));
  }
  const open = decs.filter((d) => !isDone(v, d.id)).length;
  return section("calls", W.calls,
    h("p.small.muted", open ? `${plural(open, W.decisions)} open. Press a number to answer the one in view.` : `Every ${W.decisions} is answered.`),
    decs.map((d, i) => decisionCard(v, d, i + 1, decs.length)));
}

// whyOf says why a decision is a question at all.
function whyOf(v, d) {
  const claims = (v.brief.claims || []).filter((c) => c.decision === d.id);
  return claims.some((c) => c.status === "contradicted") ? "the description says otherwise"
    : claims.some((c) => c.status === "unproven") ? "the description claims it, nothing proved it"
    : claims.some((c) => c.status === "unstated") ? "the pull request doesn't mention it"
    : v.self ? "a reviewer would stop on it" : "only you can answer it";
}

function evidenceOf(d) {
  const verb = (e) => e.kind === "probe" ? "Probe" : e.kind === "run" ? "Ran" : e.kind === "search" ? "Searched" : "Read";
  return (d.evidence || []).map((e) => {
    const ran = e.kind === "probe" || e.kind === "run" || e.code;
    const body = [
      e.output && (ran ? h("pre.code.out.wrap", e.output) : h("p.small", prose(e.output))),
      e.code && h("pre.code.wrap", e.code),
      e.command && h("div.small.mono.muted", "$ " + e.command),
      e.file && h("div.small.muted", "Saved as ", h("span.mono", e.file), " in this review's folder, so it can be rerun."),
    ].filter(Boolean);
    const head = [h("span.label", verb(e)), h("span.ev-title", prose(e.title)),
      e.passed === false ? h("span.stamp.solid.sm", "Fails") : e.passed === true ? h("span.stamp.sm", "Passes") : null];
    return body.length ? h("details.ev", h("summary", head), h("div.ev-body", body)) : h("div.ev.flat", head);
  });
}

function decisionCard(v, d, n, count) {
  const a = v.answers[d.id] || {}, W = words(v);
  const chosen = d.options.find((o) => o.id === a.option);
  const where = d.anchor && d.anchor.path ? `${d.anchor.path.split("/").pop()}:${d.anchor.line}` : "";
  const hot = v.hotDiffs[d.id] || [];
  const asks = (v.asks || []).filter((q) => q.decision === d.id);
  const askInput = h("input.field", { placeholder: "Ask the agent to check something", "aria-label": "Question for the agent" });
  const ask = async () => {
    if (!askInput.value.trim()) return;
    try { await post("/api/ask", { key: v.key, decision: d.id, question: askInput.value }); askInput.value = ""; refresh(true); }
    catch (e) { toast(e.message); }
  };
  askInput.addEventListener("keydown", (e) => { if (e.key === "Enter") ask(); });
  const comment = chosen && !(v.self && chosen.effect === "accept") && h("textarea.field", { rows: 4, id: "comment-" + d.id, value: a.comment || chosen.comment || "",
    onchange: (e) => answer(v, d, { comment: e.target.value === chosen.comment ? "" : e.target.value }) });
  const label = v.self
    ? (chosen && chosen.effect === "blocking" ? "The fix, as your agent will get it" : where ? `Note for reviewers on ${where}` : "Note for reviewers")
    : chosen && chosen.effect === "accept" ? "A note to post, if you want one" : where ? `Comment on ${where}` : "Comment for the review";
  const evidence = evidenceOf(d);
  return h("article.dec" + (a.option ? ".done" : ""), { id: "d-" + d.id, "data-decision": d.id, "aria-labelledby": "dh-" + d.id },
    h("div.dec-kick", h("span.dec-n", { "aria-hidden": "true" }, n), h("span.label", `${W.decision} ${n} of ${count} · ${whyOf(v, d)}`), newStamp(v, d.id),
      a.option && h("span.stamp.solid.sm", "Answered")),
    h("h3.dec-hl", { id: "dh-" + d.id }, prose(d.headline || d.title)),
    d.headline && h("p.dec-title", prose(d.title)),
    d.detail && h("p.dec-detail", prose(d.detail)),
    hot.length > 0 && h("div.block", { class: "gap-u" }, hot.map((fd) => code(v)(fd))),
    evidence.length > 0 && h("div.evs", h("div.label", "What the agent found"), evidence),
    h("div.dec-q", prose(d.question)),
    h("div.opts", { role: "group", "aria-label": d.question }, d.options.map((o, i) =>
      h("button.opt", { "aria-pressed": String(a.option === o.id), onclick: () => answer(v, d, { option: a.option === o.id ? "" : o.id }) },
        h("span.opt-k", { "aria-hidden": "true" }, i + 1),
        h("span.opt-b", h("b", o.label), o.detail && h("small", prose(o.detail))),
        h("span.stamp.sm" + (o.effect === "blocking" ? ".red" : o.effect === "ask" ? ".open" : ""), W[o.effect] || o.effect)))),
    comment && h("div.dec-comment",
      h("label.label", { for: "comment-" + d.id }, label),
      comment,
      h("div.small.muted", v.self
        ? (chosen.effect === "blocking" ? "Drafted by the agent. Your agent works from this when you hand it the fixes, or fix it yourself." : "Drafted by the agent. It posts under your name only when you post your notes, so make it yours.")
        : (chosen.comment ? "Drafted by the agent. It goes out under your name, so make it yours. " : "") + "Nothing posts until you sign.")),
    h("details.dec-ask", { open: asks.length > 0 || null },
      h("summary", h("span.label", "Not sure? Ask the agent")),
      h("div.block", { class: "gap-u" },
        asks.map((q) => h("div.block", { class: "gap-s" }, h("div.small", { class: "strong" }, q.question),
          h("div.thread.small", { "data-ask": q.id }, q.pending ? "" : q.answer), q.pending && h("div.small.muted", h("span.live"), "The agent is looking"))),
        h("div.row", { class: "one-line gap-u" }, askInput, h("button.btn.small", { onclick: ask }, "Ask")))));
}

// --- 7. where to look ---------------------------------------------------------------------

// diffURL is the file's place in the pull request's diff on GitHub, which
// names a file by the SHA-256 of its path. Until that is worked out, or when
// the window cannot, it is the pull request's list of files.
function diffLink(v, path) {
  const base = v.pr.url ? v.pr.url.replace(/\/$/, "") + "/files" : "#";
  const a = h("a.mono.fl-path", { href: base, target: "_blank", rel: "noreferrer", onclick: openExternal }, path);
  if (v.pr.url && window.crypto && crypto.subtle) {
    crypto.subtle.digest("SHA-256", new TextEncoder().encode(path)).then((buf) => {
      a.href = base + "#diff-" + [...new Uint8Array(buf)].map((x) => x.toString(16).padStart(2, "0")).join("");
    }).catch(() => {});
  }
  return a;
}

function filesSection(v) {
  const listed = v.brief.files || [], all = v.files || [];
  const statOf = (p) => all.find((f) => f.path === p || f.oldPath === p);
  const row = (f) => {
    const st = statOf(f.path);
    const path = st ? st.path : f.path;
    return h("li.fl",
      h("div.fl-top", diffLink(v, path),
        st && h("span.mono.small.muted", st.binary ? "binary" : `+${st.additions} −${st.deletions}`),
        st && st.status !== "modified" && h("span.stamp.faint.sm", st.status),
        st && st.oldPath && h("span.small.muted", "was ", h("span.mono", st.oldPath))),
      h("p.fl-why", prose(f.why)));
  };
  const read = listed.filter((f) => f.look === "read"), vouched = listed.filter((f) => f.look === "vouched");
  return section("files", "Where to look",
    h("div.fl-group",
      h("h3.fl-h", `Read this · ${read.length}`),
      read.length ? h("ul.fls", read.map(row)) : h("p.small.muted", "Nothing: the agent vouched for every file.")),
    h("div.fl-group",
      h("h3.fl-h", `Agent vouched for it · ${vouched.length}`),
      h("p.small.muted", "The agent checked these and says how. Skip them, or open one to see for yourself."),
      vouched.length ? h("ul.fls.vouched", vouched.map(row)) : h("p.small.muted", "None.")));
}

// --- 8. since your last read --------------------------------------------------------------
function sinceSection(v) {
  const s = v.brief.since, W = words(v);
  const decs = v.brief.decisions || [];
  return section("since", "Since your last read",
    h("p", prose(s.summary)),
    (s.resolved || []).length > 0 && h("p.small", `Resolved by the push: ${plural(s.resolved.length, "earlier " + W.decisions)} (${s.resolved.join(", ")}).`),
    (s.new || []).length > 0 && h("div.small", `New in this read: `, (s.new || []).map((id, i) => {
      const d = decs.find((x) => x.id === id);
      return [i ? ", " : "", d ? jumpLink(id, d.headline || d.title) : id];
    })),
    h("p.small.muted", "Your earlier answers carry over for every one that still stands."));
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
        !v.self && h("span.stamp.sm" + (c.label === "Blocking" ? ".contra" : c.label === "Question" ? ".open" : ""), c.label),
        h("span.small.mono.muted", c.inline ? `${c.path}:${c.line}` : v.self ? "In the comment body" : "In the review body"),
        n > 0 && jumpLink(c.decision, h("span.small", `Edit under ${words(v).decisions} ${n}`))),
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

function signoff(S, v) {
  const d = S.draft;
  if (!d) return section("signoff", "Sign-off", h("p.muted", "Loading…"));
  if (v.status === "posted" && v.posted && S.repost !== v.key) return section("signoff", "Sign-off", h("div.yours", posted(S, v)));
  const comments = (d.comments || []).map((c) => splitProbe(v.key, c));
  const locked = (d.locks || []).length > 0, suggested = d.event;
  let event = chosenEvent[v.key];
  if (!event || (event === "APPROVE" && locked)) event = suggested === "APPROVE" && locked ? "" : suggested;
  chosenEvent[v.key] = event;
  const box = h("textarea.field", { rows: 4, id: "summary", "data-kept": "", value: summaryText[v.key] || d.body || "", "aria-label": "Review summary",
    placeholder: "Anything you want to say in your own words. Comments that cannot sit on a line are added on their own.",
    oninput: (e) => { summaryText[v.key] = e.target.value; } });
  const btn = (ev, label, disabled) => h("button.verdict", {
    disabled: disabled || null, "aria-pressed": String(event === ev), "data-event": ev, "data-suggested": suggested === ev && !disabled ? "" : null,
    onclick: () => choose(v.key, ev),
  }, h("b", label), suggested === ev && !disabled && h("small", "suggested"));
  const postBtn = h("button.btn.red", { "data-post": "", disabled: !event || null, onclick: (e) => send(S, v, chosenEvent[v.key], summaryText[v.key] || "", comments, e) },
    event ? `Post · ${EVENT[event]}` : "Post");
  const sha = v.readSha ? v.readSha.slice(0, 7) : "the commit that was read";
  const inline = comments.filter((c) => c.inline && c.body.trim()).length;
  return section("signoff", "Sign-off",
    h("div.verdicts", { role: "group", "aria-label": "Verdict" },
      btn("REQUEST_CHANGES", "Request changes"),
      btn("COMMENT", "Comment"),
      btn("APPROVE", locked ? "Approve · locked" : "Approve", locked)),
    locked && h("div.locks", h("div.small", "Approve unlocks when none of these remain:"),
      h("ul.small", d.locks.map((l) => h("li", reason(v, l))))),
    (d.warnings || []).length > 0 && h("ul.small.muted.warns", d.warnings.map((w) => h("li", reason(v, w)))),
    h("div.block", { class: "gap-u" },
      h("h3.fl-h", `What will post · ${plural(comments.length, "comment")}`),
      commentList(v, comments, (v.brief.decisions || []).length ? "No comments yet. Each call you answer drafts one here." : "No comments. Nothing in this change needed one.")),
    h("div.block", { class: "gap-u" },
      h("label.fl-h", { for: "summary" }, "Summary"),
      box),
    h("div.row", { class: "mid gap-m" },
      postBtn,
      h("span.small.muted", `Posts to GitHub on ${sha}${inline ? `, with ${plural(inline, "inline comment")}` : ""}. `,
        h("span.kbd", MOD), " ", h("span.kbd", "Enter"), " picks the suggested verdict; ", h("span.kbd", "Enter"), " again posts it.")),
    h("div.small.muted", "When the author pushes, Docket reads it again and brings you only what changed."));
}

// reason makes a lock or warning lead to the decision behind it.
function reason(v, r) {
  const n = r.decision ? decN(v, r.decision) : 0;
  return n ? jumpLink(r.decision, `${r.text} → ${words(v).decision} ${n}`) : h("span", prose(r.text));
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
    toast(v.self ? "Your notes are on GitHub." : "Posted to GitHub.");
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
    h("div.label", "Posted"),
    h("div", h("b", STAMPED[v.posted.event] || "Posted"), ` ${ago(v.posted.at)}${sha ? ` on ${sha}` : ""}. `,
      v.posted.url && h("a", { href: v.posted.url, target: "_blank", rel: "noreferrer", onclick: openExternal }, "See it on GitHub")),
    next
      ? h("div.block", { class: "gap-s" },
        h("div.label", "Next up"),
        h("div.small", h("span.mono", `${next.pr.owner}/${next.pr.repo} #${next.pr.number}`), next.mine ? " · yours" : ""),
        h("div", { class: "strong" }, next.pr.title),
        h("div.small.text-2", next.why),
        h("div.row", { class: "mid gap-m" }, h("a.btn.primary", { href: itemHref(next) }, `${next.action} · ${next.minutes} min →`), h("span.small.muted", h("span.kbd", "n"), " opens it")))
      : h("div.block", { class: "gap-s" }, h("div", { class: "strong" }, "Nothing else to do"), h("a.btn", { href: "#/" }, "Back to your inbox")),
    h("button.btn.quiet.small", { onclick: () => { S.repost = v.key; refresh(true); } }, "Post another review"),
  ];
}

// wrapUp is a self-review's sign-off: fixes go to the agent or to the
// author, notes for reviewers post as one comment review, and nothing is
// approved. Then the pull request's next move.
function wrapUp(S, v) {
  const d = S.draft, b = v.brief;
  if (!d) return section("signoff", "Wrap up", h("p.muted", "Loading…"));
  const key = v.key, p = v.pr;
  const m = (S.st.mine || []).find((x) => `${x.pr.owner}/${x.pr.repo}#${x.pr.number}` === key);
  const t = m && m.tend;
  const tendOff = (S.st.config.tend || "auto") === "off";
  const rows = (b.decisions || []).map((dec, i) => {
    const a = v.answers[dec.id] || {};
    return { dec, n: i + 1, a, o: dec.options.find((x) => x.id === a.option) };
  });
  const open = rows.filter((r) => !r.o).length;
  const fixes = rows.filter((r) => r.o && r.o.effect === "blocking");
  const handed = v.handed && v.handed.sha === v.readSha ? v.handed : null;
  const postedNotes = v.posted && v.posted.sha === v.readSha ? v.posted : null;
  const comments = (d.comments || []).map((c) => splitProbe(key, c));
  const hand = (by, msg) => async (ev) => {
    const btn = ev.currentTarget;
    btn.disabled = true;
    try { await post("/api/handoff", { key, by }); toast(msg); refresh(true); } catch (e) { toast(e.message); btn.disabled = false; }
  };
  let fixState = null;
  if (fixes.length && handed && handed.by === "you") fixState = h("p.small", "You're fixing these yourself. When you push, Docket reads it again and says which findings the push resolved.");
  else if (fixes.length && handed) {
    const held = t ? (t.actions || []).filter((a) => a.state === "waiting").length : 0;
    fixState = h("div.pencil",
      h("div.label", "Handed to your agent " + ago(handed.at)),
      t && t.status === "running" ? h("div", h("span.live"), h("span", { "data-tend": key }, t.activity || "Working")) :
        held ? h("div", `${plural(held, "step")} ${held === 1 ? "waits" : "wait"} for your OK. `, h("a", { href: mineHref(key) }, "Check it")) :
          h("div", t && t.summary ? prose(t.summary) : "It's done. ", " ", h("a", { href: mineHref(key) }, "See what it did")),
      h("div.small.muted", { class: "mt-s" }, "Each commit goes through the same gate as any step on your pull requests. When one is pushed, Docket reads it again."));
  } else if (fixes.length) {
    fixState = h("div.block", { class: "gap-s" },
      h("div.row", { class: "mid gap-u" },
        h("button.btn.red", { disabled: tendOff || null, title: tendOff ? "The agent is off for your pull requests. Turn it on in Settings." : null,
          onclick: hand("agent", "Your agent is on it.") }, fixes.length === 1 ? "Have the agent fix it" : "Have the agent fix them"),
        h("button.btn.quiet", { onclick: hand("you", "Noted. Push when you're done; Docket reads it again.") }, "I'll fix them myself")),
      h("p.small.muted", "Your agent commits on top of your branch. A small, clearly asked fix goes ahead on its own; anything bigger waits for your OK, with an Undo either way."));
  }
  const confirmRow = h("div.block.hidden", { class: "gap-u well" });
  const askPost = () => {
    const inline = comments.filter((c) => c.inline && c.body.trim()).length;
    confirmRow.replaceChildren(
      h("div", `Post ${plural(comments.length, "note")} as one comment on your pull request${inline ? `, ${inline} on their lines` : ""}?`),
      h("div.row", { class: "mid gap-u" },
        h("button.btn.red", { onclick: (ev) => send(S, v, "COMMENT", "", comments, ev) }, "Post notes"),
        h("button.btn.quiet", { onclick: () => confirmRow.classList.add("hidden") }, "Cancel")));
    confirmRow.classList.remove("hidden");
    confirmRow.querySelector("button").focus();
  };
  const next = nextItem(S);
  return section("signoff", "Wrap up",
    h("p.small.muted.measure", open ? `${plural(open, "finding")} still to settle above. ` : "", "What you chose to fix goes to your agent, or stays with you. What you chose to explain posts as notes on your pull request, so reviewers read your reasoning before they have to ask. Nothing here approves anything."),
    fixes.length > 0 && h("div.block", { class: "gap-u" },
      h("h3.fl-h", `Fix before review · ${fixes.length}`),
      h("ul.outgoing", fixes.map((r) => h("li.out",
        h("div.out-head", jumpLink(r.dec.id, h("span.strong", prose(r.dec.headline || r.dec.title))),
          r.dec.anchor && r.dec.anchor.path && h("span.small.mono.muted", `${r.dec.anchor.path}:${r.dec.anchor.line}`)),
        h("div.out-body", prose(r.a.comment || r.o.comment || r.o.label))))),
      fixState),
    h("div.block", { class: "gap-u" },
      h("h3.fl-h", `Notes for reviewers · ${comments.length}`),
      commentList(v, comments, "No notes. A finding you choose to leave and explain becomes one."),
      postedNotes ? h("div.small", `Posted ${ago(postedNotes.at)}. `, postedNotes.url && h("a", { href: postedNotes.url, target: "_blank", rel: "noreferrer", onclick: openExternal }, "See them on GitHub"))
        : comments.length > 0 && h("div", h("button.btn", { "data-post-notes": "", onclick: askPost }, "Post notes…")),
      confirmRow),
    (d.warnings || []).length > 0 && h("ul.small.muted.warns", d.warnings.map((w) => h("li", reason(v, w)))),
    h("div.yours",
      h("div.label", "Then"),
      h("div.row", { class: "mid gap-u" },
        p.draft && h("button.btn" + (!open && (!fixes.length || handed) ? ".red" : ""), { onclick: async (ev) => {
          ev.currentTarget.disabled = true;
          if (await act(key, { kind: "ready" })) { toast("Marked ready for review."); refresh(true); } else ev.currentTarget.disabled = false;
        } }, "Mark ready for review"),
        h("a.btn", { href: mineHref(key) }, "Back to your pull request")),
      next && h("div.block", { class: "gap-s" },
        h("div.label", "Next up"),
        h("div.small", h("span.mono", `${next.pr.owner}/${next.pr.repo} #${next.pr.number}`), next.mine ? " · yours" : ""),
        h("div", { class: "strong" }, next.pr.title),
        h("a.btn.primary", { href: itemHref(next) }, `${next.action} · ${next.minutes} min →`)),
      h("div.small.muted", "When you push, Docket reads it again and carries your answers over for every finding that still stands.")));
}

// --- the foot of the page -----------------------------------------------------------------
function aboutRead(v) {
  const took = v.readTookSeconds ? ` in ${Math.max(1, Math.round(v.readTookSeconds / 60))} min` : "";
  return h("footer.doc-foot",
    h("span.small.muted", `Read by ${v.agent || "the agent"}${v.model && v.model !== v.agent ? ` (${v.model})` : ""}${took}, ${ago(v.readAt)}, at `, h("span.mono", (v.readSha || "").slice(0, 7)), `. About ${Math.max(v.summary.minutes || 0, 1)} min of your time.`,
      v.isolation === "soft" ? " It used its own tools, so Docket's directory limits were not enforced." : ""),
    h("button.btn.quiet.small", { onclick: () => post(v.self ? "/api/self" : "/api/reread", { key: v.key }).then(() => refresh(true), (e) => toast(e.message)) }, "Read it again"));
}

function keysLine(S, v) {
  const W = words(v);
  const open = (v.brief.decisions || []).some((d) => !isDone(v, d.id));
  return h("div.keys-line",
    (v.brief.decisions || []).length > 0 && h("span", h("span.kbd", "1"), "–", h("span.kbd", "9"), " answer the one in view"),
    lastAnswer && lastAnswer.key === v.key && h("span", h("span.kbd", "z"), " take it back"),
    open && h("span", h("span.kbd", "u"), ` next open ${W.decisions}`),
    h("span", h("span.kbd", "s"), ` ${W.signoff.toLowerCase()}`),
    h("span", h("span.kbd", MOD), " ", h("span.kbd", "Enter"), v.self ? " post notes" : " pick the verdict"),
    h("span", h("span.kbd", "?"), " all keys"));
}

// nextItem is the first thing in the inbox to do after this review: the
// inbox's own order, so it may be one of the user's pull requests.
export function nextItem(S) {
  return ((S.st && S.st.inbox) || []).find((it) => it.key !== S.route.key && ["quick", "closer", "skim"].includes(it.band)) || null;
}

// loadDraft reads what sign-off would post for a review.
export const loadDraft = (key) => get("/api/draft?key=" + encodeURIComponent(key));

// One pull request, as an issue of a zine you flip through two facing pages
// at a time: a wraparound cover, the contents and fact check, the context,
// a feature spread per decision, the full text in reading order, the
// letters page, and sign-off.

import { h, get, post, toast, plural, clock, ago, ticket, prose, openExternal } from "./dom.js";
import { beforeAfter, excerpt } from "./viz.js";
import { renderConversation } from "./conversation.js";
import { href, go, refresh, itemHref } from "./app.js";
import { act } from "./conversation.js";
import { mineHref } from "./mine.js";
import { diffBlock, diffTools } from "./code.js";
import { riskBox, riskLine, riskSpread, overallOf } from "./risk.js";

const KIND = { judgment: "Needs you", skim: "Verified, skim", mechanical: "Mechanical, proven" };
// A claim's status, in a fact-checker's words.
const CLAIM = { proved: ["True", ""], contradicted: ["False", ".contra"], unproven: ["Can't tell", ".open"], unstated: ["Not said", ".faint"] };

// words are what a sheet calls things: a review for someone else, or a
// self-review of the user's own pull request, where a decision is a finding
// and sign-off is the wrap-up.
const REVIEW_WORDS = { decision: "Decision", decisions: "decision", signoff: "Sign-off", toSignoff: "sign-off",
  blocking: "Blocks the merge", ask: "Stays open", accept: "Accepts it" };
const SELF_WORDS = { decision: "Finding", decisions: "finding", signoff: "Wrap up", toSignoff: "wrap up",
  blocking: "Fix first", ask: "Note for reviewers", accept: "Fine as is" };
export const words = (v) => (v && v.self ? SELF_WORDS : REVIEW_WORDS);

// PLAIN is what a spread is in plain words, for a tooltip: the page keeps the
// zine's name for it.
const PLAIN = { cover: "The summary", brief: "Contents and the fact check", risk: "The risk, axis by axis", context: "Background on the code", diff: "The diff", conversation: "The conversation", signoff: "Post your review" };

function sheetsOf(v) {
  const b = v.brief;
  if (!b) return [];
  const W = words(v);
  const out = [{ sheet: "cover", label: "Cover" }, { sheet: "brief", label: "Contents" }];
  if (overallOf(b.risk)) out.push({ sheet: "risk", label: "The risk" });
  if (b.context) out.push({ sheet: "context", label: "Previously" });
  (b.decisions || []).forEach((d, i) => out.push({ sheet: "d", id: d.id, n: i + 1, label: `${W.decision} ${i + 1}`, decision: d }));
  out.push({ sheet: "diff", label: "The full text" });
  out.push({ sheet: "conversation", label: "Letters" });
  out.push({ sheet: "signoff", label: W.signoff });
  return out;
}

// pagesOf is where a spread falls in the issue: the cover is page 1, and
// every spread after it is two facing pages.
const pagesOf = (i) => (i <= 0 ? [0, 1] : [2 * i, 2 * i + 1]);
const isDone = (v, id) => !!(v.answers[id] || {}).option;
// isNew says whether a decision first appeared in this read, after the
// reviewer's last look.
const isNew = (v, id) => !!(v.brief && v.brief.since && (v.brief.since.new || []).includes(id));
const newStamp = (v, id) => isNew(v, id) && h("span.stamp.open", { class: "count" }, "New");

const at = (S, list) => Math.max(0, list.findIndex((s) => s.sheet === S.route.sheet && (s.sheet !== "d" || s.id === S.route.id)));

// The id that active time is counted against for the sheet on screen.
export function currentTimeTarget(S) {
  const r = S.route;
  if (r.sheet === "d") return r.id;
  if (r.sheet === "cover" || r.sheet === "brief" || r.sheet === "risk") return "brief";
  if (r.sheet === "context") return "context";
  if (r.sheet === "diff") {
    // The section whose heading most recently passed the top of the window.
    let best = null;
    for (const el of document.querySelectorAll("[data-section]")) {
      if (el.getBoundingClientRect().top < innerHeight * 0.4) best = el.dataset.section;
    }
    return best;
  }
  return null;
}

export function reviewKeys(S, e) {
  const v = S.review;
  if (!v || !v.brief) return;
  const list = sheetsOf(v), i = at(S, list);
  const to = (j) => { const s = list[j]; if (s) go(href(v.key, s.sheet, s.id)); };
  // A focused button or link keeps Enter for itself.
  const onControl = e.target.closest && e.target.closest("button, a, summary, [role=button]");
  if (e.key === "n" && S.route.sheet === "signoff") { const r = nextItem(S); if (r) go(itemHref(r)); }
  else if (e.key === "ArrowRight" || e.key === "n") to(i + 1);
  else if (e.key === "Enter" && S.route.sheet === "cover" && !onControl) to(1);
  else if (e.key === "u") { const d = nextOpen(v, S.route.id); if (d) go(href(v.key, "d", d.id)); else toast(`Every ${words(v).decisions} is answered.`); }
  else if (e.key === "s") go(href(v.key, "signoff"));
  else if (e.key === "z" && lastAnswer && lastAnswer.key === v.key) undoAnswer(v);
  else if (e.key === "Backspace" && advancedFrom) { e.preventDefault(); const back = advancedFrom; advancedFrom = null; go(back); }
  else if (e.key === "ArrowLeft" || e.key === "p") to(i - 1);
  else if (S.route.sheet === "d" && /^[1-9]$/.test(e.key)) {
    const d = v.brief.decisions.find((x) => x.id === S.route.id);
    const o = d && d.options[Number(e.key) - 1];
    if (o) answer(v, d, { option: o.id });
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

// advancedFrom is the decision sheet an answer moved the reviewer away
// from, so Backspace can bring them back.
let advancedFrom = null;
let advanceTimer;
// lastAnswer is the choice just made and what it replaced, so z can take it
// back: { key, id, prev, from }.
let lastAnswer = null;
// quickTurn makes the next page turn a short one: the turn after an answer
// is Docket's move, not the reader's, so it does not make them wait.
let quickTurn = false;

// reviewShortcut handles the keys that work even while the cursor is in a
// field: Cmd or Ctrl with Enter on Sign-off picks the suggested verdict, and
// the confirm row it opens takes the next Enter. It says whether it took the key.
export function reviewShortcut(S, e) {
  if (!(e.metaKey || e.ctrlKey) || e.key !== "Enter" || S.route.sheet !== "signoff") return false;
  const btn = document.querySelector("[data-suggested]:not([disabled])") || document.querySelector("[data-post-notes]");
  if (!btn) return false;
  e.preventDefault();
  // A field's last edit is saved on change, before the confirm row reads it.
  if (document.activeElement && document.activeElement.blur) document.activeElement.blur();
  btn.click();
  return true;
}

// undoAnswer takes back the answer just given: the decision gets the answer
// it had before (usually none), and the reviewer is put back on its spread.
async function undoAnswer(v) {
  const u = lastAnswer;
  lastAnswer = null;
  clearTimeout(advanceTimer);
  try { await post("/api/answer", { key: v.key, decision: u.id, option: u.prev.option || "", comment: u.prev.comment || "", feedback: u.prev.feedback || "" }); }
  catch (e) { toast(e.message); return; }
  const n = v.brief.decisions.findIndex((x) => x.id === u.id) + 1;
  advancedFrom = null;
  toast(`Took back your answer to ${words(v).decisions} ${n}.`);
  if (location.hash !== u.from) go(u.from); else refresh(true);
}

// drafted is the first words of what an answer will send, so a one-key
// answer still shows what goes out under the reviewer's name.
function drafted(v, o) {
  const W = words(v);
  const text = (o.comment || "").replace(/`/g, "").replace(/\s+/g, " ").trim();
  if (!text) return `${W[o.effect] || o.label}: nothing drafted.`;
  return `${W[o.effect] || o.label}. Drafted: \u201C${text.length > 90 ? text.slice(0, 88).trimEnd() + "\u2026" : text}\u201D`;
}

async function answer(v, d, patch) {
  const cur = v.answers[d.id] || {};
  const next = { option: cur.option || "", comment: cur.comment || "", feedback: cur.feedback || "", ...patch };
  // Choosing a different option starts from that option's own draft.
  const chose = patch.option && patch.option !== cur.option;
  if (chose) next.comment = "";
  try { await post("/api/answer", { key: v.key, decision: d.id, ...next }); }
  catch (e) { toast(e.message); return; }
  if (chose) lastAnswer = { key: v.key, id: d.id, prev: cur, from: location.hash };
  await refresh(true);
  if (chose) advanceAfter(v, d, d.options.find((o) => o.id === patch.option));
}

// advanceAfter moves on from a decision just answered: to the next open
// decision, or to Sign-off once none is left. It waits a beat so the choice
// is seen, and stays put if the reviewer starts typing or moves first.
function advanceAfter(v, d, o) {
  clearTimeout(advanceTimer);
  const here = location.hash;
  // What the choice drafted shows at once; where it leads follows.
  if (o) toast(drafted(v, o), [["z", "takes it back"]]);
  advanceTimer = setTimeout(() => {
    const el = document.activeElement;
    if (location.hash !== here || (el && (el.tagName === "TEXTAREA" || el.tagName === "INPUT"))) return;
    const answers = { ...v.answers, [d.id]: { option: "x" } };
    const to = nextOpen({ ...v, answers }, d.id);
    advancedFrom = here;
    quickTurn = true;
    go(to ? href(v.key, "d", to.id) : href(v.key, "signoff"));
  }, 400);
}

// --- frame: the issue, open on the table ---------------------------------------
const DAY = new Intl.DateTimeFormat("en-GB", { weekday: "short", day: "numeric", month: "short" });

// lastSpread is the spread drawn last, so moving to another one in the same
// issue turns a page, and a redraw of the same one does not.
let lastSpread = null;

export function renderReview(S) {
  const v = S.review, p = v.pr, b = v.brief;
  const list = sheetsOf(v), i = at(S, list), cur = list[i];
  const top = h("header.issue-top",
    h("a.brand", { href: "#/", title: "Back to today's issue, your inbox" }, "Docket"),
    h("a.back", { href: "#/", title: "Back to your inbox" }, "← Today's issue"),
    h("span.ref.narrow-hide", `${p.owner}/${p.repo} #${p.number}`),
    p.draft && !v.self && h("span.stamp.faint", { title: `${p.author} hasn't marked it ready for review` }, "Draft"),
    h("span.grow"),
    h("a.top-link", { href: p.url || "#", target: "_blank", rel: "noreferrer", onclick: openExternal }, "On GitHub"),
    v.self ? h("a.top-link", { href: mineHref(v.key) }, "Your pull request")
      : h("a.top-link", { href: "#/", onclick: (ev) => { ev.preventDefault(); post("/api/remove", { key: v.key }).then(() => go("#/")).catch((e) => toast(e.message)); } }, "Remove from the queue"));

  const held = heldDraft(v);
  const banners = [
    v.summary.pushed && v.status !== "reading" && v.status !== "queued" && h("div.banner.red", v.self
      ? ["You pushed since this was read. Your answers carry over to the next read for every finding that still stands. ", h("button.btn.small", { onclick: () => post("/api/self", { key: v.key }).then(() => refresh(true), (e) => toast(e.message)) }, "Read it again")]
      : held ? `${p.author} pushed since this was read and it is a draft again. Your agent reads it once it's marked ready; your answers carry over for every decision that still stands.`
      : "The author pushed since this was read. A fresh read is queued; your answers carry over for every decision that still stands."),
    held && !v.summary.pushed && b && h("div.banner", `${p.author} turned it back into a draft. Your agent reads it again if it changes by the time it's marked ready.`),
    b && (v.status === "reading" || v.status === "queued") && h("div.banner", h("span.live"), "Reading again: ", h("span", { "data-activity": v.key }, v.activity || "queued"), ". What you see is the earlier read."),
    b && b.since && h("div.banner", h("b", "Since your last look: "), prose(b.since.summary)),
    v.status === "posted" && v.posted && h("div.banner", `You posted this review ${ago(v.posted.at)} (${v.posted.event.toLowerCase().replace("_", " ")}). `, h("a", { href: v.posted.url, target: "_blank", rel: "noreferrer", onclick: openExternal }, "See it on GitHub")),
    v.self && b && b.since && (b.since.resolved || []).length > 0 && h("div.banner", `${plural(b.since.resolved.length, "earlier finding")} resolved by the push.`),
  ].filter(Boolean);
  const bannerBox = banners.length ? h("div.issue-banners", banners) : null;

  if (!b) return [top, bannerBox, h("div.booklet.centrefold", h("div.pg.full", waiting(v)))].filter(Boolean);

  let sp;
  if (cur.sheet === "cover") sp = cover(S, v, list);
  else if (cur.sheet === "risk" && overallOf(b.risk)) sp = riskSpread(v);
  else if (cur.sheet === "context" && b.context) sp = context(v);
  else if (cur.sheet === "d") sp = decision(v, cur, list);
  else if (cur.sheet === "diff") sp = { full: fullDiff(v) };
  else if (cur.sheet === "conversation") sp = { full: letters(S, v) };
  else if (cur.sheet === "signoff") sp = v.self ? wrapUp(S, v) : signoff(S, v);
  else sp = contents(S, v, list);

  const turn = lastSpread && lastSpread.key === v.key && lastSpread.i !== i ? (i > lastSpread.i ? "fwd" : "back") : "";
  lastSpread = { key: v.key, i };
  // The dock stays at the foot of the window: where you are in the issue,
  // and the keys that move you through it.
  return [top, bannerBox, booklet(v, list, i, sp, turn), h("div.dock", flatplan(v, list, i), keysLine(S, v, cur))].filter(Boolean);
}

// booklet lays a spread out as two facing pages with the fold between them,
// a running head, a folio on each page and a dog-ear on each outer corner
// that turns the page. A spread is { left, right }, optionally with a head
// that runs across the fold; { full }, one page across both; or the cover,
// { back, front }, which wraps round the spine.
function booklet(v, list, i, sp, turn) {
  const p = v.pr, cur = list[i], [l, r] = pagesOf(i);
  const prev = list[i - 1], next = list[i + 1];
  const ear = (dir, s) => s && h("a.ear." + dir, { href: href(v.key, s.sheet, s.id), title: s.label,
    "aria-label": `${dir === "next" ? "Turn to" : "Back to"} ${s.label}` },
  h("span", dir === "next" ? `${s.label} →` : `← ${s.label}`));
  const folio = (n, side) => h("div.folio." + side, { "aria-hidden": "true" }, n);
  const where = `${p.owner}/${p.repo} #${p.number}`;
  const title = cur.decision ? `${cur.label} of ${v.brief.decisions.length}` : cur.label;
  const kids = [];
  if (sp.front) {
    kids.push(h("div.pg.l.back-cover", sp.back),
      h("div.pg.r.front-cover", sp.front, ear("next", next)),
      h("div.spine", { "aria-hidden": "true" }, h("b", "Docket"), h("span", `Issue #${p.number} · ${p.owner}/${p.repo}`), h("span", DAY.format(new Date()))));
  } else {
    kids.push(h("div.runheads", { "aria-hidden": "true" }, h("span", where), h("span", title)));
    if (sp.head) kids.push(h("div.spread-head", sp.head));
    if (sp.full) kids.push(h("div.pg.full", sp.full, folio(l, "l"), folio(r, "r"), ear("prev", prev), ear("next", next)));
    else kids.push(h("div.pg.l", sp.left, folio(l, "l"), ear("prev", prev)), h("div.pg.r", sp.right, folio(r, "r"), ear("next", next)));
  }
  if (turn) kids.push(h("div.leaf." + turn + (quickTurn ? ".quick" : ""), { "aria-hidden": "true", onanimationend: (e) => e.currentTarget.remove() }));
  quickTurn = false;
  return h("div.booklet" + (sp.front ? ".wrap-cover" : "") + (sp.full ? ".centrefold" : "") + (sp.head ? ".headed" : ""), kids);
}

// flatplan is the printer's plan of the issue: every spread as a thumbnail,
// in order. A decision's spread carries its ticket.
function flatplan(v, list, i) {
  return h("nav.flatplan", { "aria-label": "Every spread in this issue" }, list.map((s, k) => {
    const [l, r] = pagesOf(k);
    return h("a.fp", { href: href(v.key, s.sheet, s.id), "aria-current": k === i ? "page" : null, title: s.decision ? s.decision.headline || s.decision.title : PLAIN[s.sheet] || s.label },
      h("span.mini" + (s.sheet === "cover" ? ".art" : s.sheet === "diff" || s.sheet === "conversation" ? ".whole" : ""), { "aria-hidden": "true" },
        h("i"), h("i"), s.decision && ticket(s.n, isDone(v, s.id)), s.decision && isNew(v, s.id) && h("em", "New")),
      h("b", s.label),
      h("small", k === 0 ? "p. 1" : `pp. ${l}\u2013${r}`));
  }));
}

// MOD is the key that goes with Enter to post: Cmd on a Mac, Ctrl elsewhere.
export const MOD = /Mac|iPhone|iPad/.test(navigator.platform || "") ? "\u2318" : "Ctrl";

function keysLine(S, v, cur) {
  const W = words(v);
  const open = (v.brief.decisions || []).some((d) => !isDone(v, d.id));
  const posted = v.status === "posted" && v.posted && S.repost !== v.key;
  return h("div.keys-line",
    cur.sheet === "cover" && h("span", h("span.kbd", "Enter"), " open the issue"),
    h("span", h("span.kbd", "←"), " ", h("span.kbd", "→"), " turn the page"),
    cur.decision && h("span", h("span.kbd", "1"), " to ", h("span.kbd", String(cur.decision.options.length)), " tick a box"),
    lastAnswer && lastAnswer.key === v.key && h("span", h("span.kbd", "z"), " take it back"),
    open && h("span", h("span.kbd", "u"), ` next open ${W.decisions}`),
    cur.sheet === "signoff"
      ? (posted ? nextItem(S) && h("span", h("span.kbd", "n"), " next up") : h("span", h("span.kbd", MOD), " ", h("span.kbd", "Enter"), v.self ? " post notes" : " post"))
      : h("span", h("span.kbd", "s"), ` ${W.toSignoff}`),
    h("span", h("span.kbd", "?"), " all keys"));
}

// whyOf says why a decision is a question at all.
function whyOf(v, d) {
  const claims = (v.brief.claims || []).filter((c) => c.decision === d.id);
  const rule = d.rule && v.rules[d.rule];
  return claims.some((c) => c.status === "contradicted") ? "the description says otherwise"
    : claims.some((c) => c.status === "unproven") ? "the description claims it, nothing proved it"
    : claims.some((c) => c.status === "unstated") ? "the pull request doesn't mention it"
    : d.risk ? `the ${d.risk} rating suggests it`
    : rule ? `your rule ${rule.id} raised it` : d.rule === "repo" ? "the repository's conventions"
    : d.lens ? `the ${lensName(v, d.lens)} lens raised it` : readersWhy(d.readers)
    || (v.self ? "a reviewer would stop on it" : "only you can answer it");
}

// readersWhy says which of a pair's readers raised a decision, or "".
function readersWhy(readers) {
  const r = readers || [];
  if (r.includes("blind") && r.includes("sighted")) return "both readers raised it";
  if (r.includes("blind")) return "the reader without the description raised it";
  if (r.includes("sighted")) return "the reader with the description raised it";
  return "";
}

// pageOf is the first page of a sheet's spread.
const pageOf = (list, sheet, id) => pagesOf(list.findIndex((s) => s.sheet === sheet && (!id || s.id === id)))[0];

// barcode prints the commit that was read: each hex digit sets a bar and the gap after it.
function barcode(sha) {
  const s = (sha || "0000000").slice(0, 12);
  return h("div.barcode", { role: "img", "aria-label": `Read at ${s.slice(0, 7)}` },
    h("div.bars", s.split("").map((c) => { const n = parseInt(c, 16) || 0; return h("i", { style: { width: `${1 + (n & 3)}px`, marginRight: `${1 + (n >> 2)}px` } }); })),
    h("small", s.slice(0, 7)));
}

// attn is the bar of where the changed lines go.
function attn(b) {
  const total = b.sections.reduce((n, s) => n + s.lines, 0) || 1;
  const by = (k) => b.sections.filter((s) => s.kind === k).reduce((n, s) => n + s.lines, 0);
  return h("div.block", { class: "gap-u" },
    h("div.label.ink", `Where the ${total} changed lines go`),
    h("div.attn", { role: "img", "aria-label": `${by("judgment")} lines need you, ${by("skim")} verified, ${by("mechanical")} mechanical` },
      b.sections.map((s) => h("div.fill-" + s.kind, { style: { flex: `${Math.max(s.lines, 1)} 0 0` }, title: `${s.title}: ${s.lines} lines` }))),
    h("div.row.small", { class: "gap-2d" },
      h("span", h("span.key-sw.fill-judgment"), `Needs you: ${by("judgment")}`),
      h("span", h("span.key-sw.fill-skim"), `Verified, worth a skim: ${by("skim")}`),
      h("span", h("span.key-sw.fill-mechanical"), `Mechanical, proven: ${by("mechanical")}`)));
}

// factCheck is the corrections box: every claim the pull request makes, as
// a fact-checker would mark it, each linked to the call it bears on.
function factCheck(v, list) {
  const b = v.brief, claims = b.claims || [];
  const decN = (id) => b.decisions.findIndex((x) => x.id === id) + 1;
  return h("section.corrections", { "aria-label": "Fact check" },
    h("header", h("b", "Fact check"), h("span", "What the pull request says about itself")),
    claims.length ? claims.map((c) => {
      const [word, cls] = CLAIM[c.status] || [c.status, ""];
      const n = c.decision ? decN(c.decision) : 0;
      return h("div.corr",
        h("span.stamp" + cls, word),
        h("div", h("div.said", prose(c.text)), h("div.ev", prose(c.evidence)),
          n > 0 && h("a.small.tix-link", { href: href(v.key, "d", c.decision), class: "mt-s" }, ticket(n, isDone(v, c.decision)), `your call, p. ${pageOf(list, "d", c.decision)}`)));
    }) : h("p.corr.muted", "The description makes no checkable claims."));
}

// --- the cover: a wraparound, back and front -------------------------------------
function cover(S, v, list) {
  const b = v.brief, p = v.pr, sum = v.summary, W = words(v);
  // Nothing needs the reviewer: offer the short way, one random hunk and
  // then the same confirm row as Sign-off.
  const fast = sum.lane === "clear" && v.status === "ready" ? { el: h("div") } : null;
  if (fast && S.fast && S.fast.key === v.key) setTimeout(() => spotAndApprove(S, v, fast), 0);
  const decs = b.decisions || [];
  const open = decs.filter((d) => !isDone(v, d.id)).length;
  const claims = b.claims || [];
  const count = (st) => claims.filter((c) => c.status === st).length;
  const factPage = pageOf(list, "brief") + 1;
  const riskPage = pageOf(list, "risk");
  const riskAt = riskLine(b.risk, riskPage, href(v.key, "risk"));
  const minutes = Math.max(sum.minutes || 0, 1);
  const also = list.filter((s) => s.sheet === "context" || s.sheet === "diff" || s.sheet === "conversation");
  const alsoNote = { context: "What the change leans on, if you have not read it lately.", diff: "Every changed line, in reading order.", conversation: "What everyone else wrote." };
  const first = list[1], firstDec = list.find((s) => s.decision);

  const back = [
    h("div.label.ink", "On the back · what it does, as the agent ran it"),
    h("p.blurb", prose(b.summary)),
    h("small.blurb-by", `${v.agent || "The agent"}, after it ran the code on both commits. It gives no verdict.`),
    claims.length ? h("div.tally-block",
      h("div.label.ink", `The fact check, p. ${factPage} · ${plural(claims.length, "claim")}`),
      h("div.tally-cells", Object.entries(CLAIM).map(([st, [word, cls]]) => h("div", h("b", count(st)), h("span.stamp" + cls, word)))))
      : h("p.muted", "The description makes no checkable claims."),
    riskBox(b.risk, riskPage),
    attn(b),
    also.length > 0 && h("div.also", also.map((s) => h("a", { href: href(v.key, s.sheet) }, h("b", `${s.label}, p. ${pageOf(list, s.sheet)}`), h("small", alsoNote[s.sheet])))),
    h("div.colophon",
      h("p", v.self ? "Your own pull request" : `By ${p.author}`, h("br"), `${p.owner}/${p.repo} #${p.number}`, h("br"),
        `Read by ${v.agent || "the agent"}${v.readTookSeconds ? ` in ${clock(v.readTookSeconds)}` : ""} · ${ago(v.readAt)}`),
      barcode(v.readSha)),
  ];

  const front = [
    h("div.cv-art", { "aria-hidden": "true" }, h("i"), h("i"), h("i")),
    h("div.cv-mast", h("b", "Docket"), h("span", `Issue #${p.number}`, h("br"), `${p.owner}/${p.repo}`, h("br"), DAY.format(new Date()))),
    h("h1.cv-title" + (p.title.length > 34 ? ".long" : ""), p.title),
    h("p.cv-by", v.self ? "Your own pull request, read by your agent before anyone else looks. " : `By ${p.author}. `,
      claims.length ? "Every claim checked; " : "",
      open ? `${plural(open, W.decisions === "finding" ? "finding" : "call")} left for you.` : decs.length ? "every call is made." : "nothing waits on you."),
    // The way in sits under the byline, so it is above the fold however long the cover runs.
    h("div.row", { class: "mid gap-m cv-go" },
      v.self && !decs.length ? h("a.btn.red", { href: mineHref(v.key) }, "Back to your pull request")
        : h("a.btn.red", { href: href(v.key, first.sheet) }, "Open the issue →"),
      firstDec && h("a.small", { href: href(v.key, "d", firstDec.id) }, `Straight to ${W.decisions} 1`),
      fast && !v.self && h("button.btn", { onclick: () => spotAndApprove(S, v, fast) }, "Spot-check and approve")),
    (decs.length > 0 || count("contradicted") > 0 || riskAt) && h("div.cv-lines",
      decs.map((d, k) => h("a.cv-line", { href: href(v.key, "d", d.id) },
        ticket(k + 1, isDone(v, d.id)),
        h("span.cvt", h("b", d.headline || d.title), h("small", `p. ${pageOf(list, "d", d.id)} · ${whyOf(v, d)}`)))),
      riskAt,
      count("contradicted") > 0 && h("a.cv-line", { href: href(v.key, "brief") }, h("span.stamp.contra", "False"),
        h("span.cvt", h("b", "The fact check"), h("small", `p. ${factPage} · ${CLAIMS_LINE(count)}`)))),
    fast && fast.el,
    h("div.burst", { role: "img", "aria-label": `About ${minutes} min${decs.length ? `, ${open} open` : ""}` },
      h("div", h("b", minutes), h("small", "min", h("br"), decs.length ? `${open} open` : "skim it"))),
  ];
  return { back, front };
}

const CLAIMS_LINE = (count) => Object.entries(CLAIM).map(([st, [word]]) => [count(st), word.toLowerCase()]).filter(([n]) => n).map(([n, w]) => `${n} ${w}`).join(", ");

// --- contents and fact check ---------------------------------------------------------
function contents(S, v, list) {
  const b = v.brief, sum = v.summary, W = words(v);
  const first = list.find((s) => s.sheet === "context" || s.decision) || list.find((s) => s.sheet === "diff");
  const startLabel = first.sheet === "context" ? "Start with the context" : first.decision ? `Start with ${W.decisions} 1` : "Read the full text";
  const howMuch = sum.decisions ? `${plural(sum.decisions, W.decisions)}, about ${Math.max(sum.minutes, 1)} min`
    : v.self ? "Nothing a reviewer would stop on" : "No decisions for you";
  const sub = (s) => s.decision ? prose(s.decision.title)
    : s.sheet === "risk" ? `Reach, severity, reversibility and detectability, and how to lower it.`
    : s.sheet === "context" ? prose(b.context.title)
    : s.sheet === "diff" ? `${plural(b.sections.length, "part")}, ${plural(b.sections.reduce((n, x) => n + x.lines, 0), "changed line")}, in reading order.` + (looseCount(v) ? ` ${plural(looseCount(v), "line")} in no part.` : "")
    : s.sheet === "conversation" ? "Reviews, threads and comments from everyone on it."
    : v.self ? "What to fix, what to explain, and what to post." : "What you send, and the card it goes on.";
  const entries = list.filter((s) => s.sheet !== "cover" && s.sheet !== "brief");

  const left = [
    h("div.kick", "In this issue"),
    h("h1.pg-title", v.pr.title),
    h("div.row", { class: "mid gap-m" },
      v.self && !sum.decisions ? h("a.btn.primary", { href: mineHref(v.key) }, "Back to your pull request") : h("a.btn.primary", { href: href(v.key, first.sheet, first.id) }, startLabel),
      h("span.small.text-2", howMuch)),
    h("ol.toc", entries.map((s, k) => h("li",
      h("span.toc-n", s.decision ? ticket(s.n, isDone(v, s.id)) : String(k + 1).padStart(2, "0")),
      h("div",
        h("a", { href: href(v.key, s.sheet, s.id) }, h("b", s.decision ? s.decision.headline || s.label : s.label), h("span.lead"), h("span.pn", pageOf(list, s.sheet, s.id))),
        h("p", sub(s), s.decision && newStamp(v, s.id)))))),
    attn(b),
    h("div.block", { class: "gap-u" },
      h("div.label.ink", "The full text, part by part"),
      h("div.scroll-x", h("table.reg",
        h("thead", h("tr", h("th", ""), h("th", "Part, and how it was covered"), h("th.r", "Lines"))),
        h("tbody", b.sections.map((s, i) => h("tr.go", { onclick: () => go(href(v.key, "diff") + "/" + s.id) },
          h("td.num", i + 1),
          h("td", h("div", { class: "strong" }, s.title), h("div.small.muted.mono", s.files.map((f) => f.path).join(", ")),
            h("div.small", { class: "mt-s" }, s.kind === "judgment" ? h("span.stamp.red", "Needs you") : [h("span.stamp" + (s.kind === "mechanical" ? ".faint" : ".open"), KIND[s.kind]), h("div.muted", { class: "mt-s" }, prose(s.proof))])),
          h("td.r.num", s.lines))),
          looseCount(v) ? h("tr.go", { onclick: () => go(href(v.key, "diff") + "/" + LOOSE) },
            h("td.num", b.sections.length + 1),
            h("td", h("div", { class: "strong" }, "In no part of the brief"), h("div.small.muted.mono", v.looseDiffs.map((f) => f.path).join(", ")),
              h("div.small", { class: "mt-s" }, h("span.stamp.open", "Unread"), h("div.muted", { class: "mt-s" }, "Changed lines the agent's parts leave out. Nothing here was explained or proved."))),
            h("td.r.num", looseCount(v))) : null)))),
  ];

  const right = [
    factCheck(v, list),
    classifieds(v),
    v.self ? h("div.block", { class: "gap-u" },
      h("div.label.ink", "Your pull request"),
      h("div.small", "Your agent reviewed it for you, the way it reviews other people's, before anyone else looks. What you mark to fix goes to your agent; what you explain posts as a note for reviewers."),
      h("a.small", { href: mineHref(v.key) }, "Checks, conversation and merge")) : h("div.block", { class: "gap-u" },
      h("div.label.ink", "Why you are here"),
      h("div", (v.pr.why || []).join(", ") || "added by hand"),
      v.slice && v.slice.length ? h("div.small.muted", `${v.slice.length} of the changed files fall to you by CODEOWNERS. The rest are in sections marked outside your slice.`) : null),
    (b.uncovered || []).length ? h("div.block", { class: "gap-u" },
      h("div.label.ink", "Nothing looked at"),
      h("ul.small", { class: "list" }, b.uncovered.map((u) => h("li", prose(u))))) : null,
    h("div.pencil",
      h("div.label", `What ${v.agent || "the agent"} did`),
      h("div.small", { class: "work" }, (b.work || []).map((w) => [h("span", prose(w.did)), h("span.mono.muted", w.result)])),
      howRead(v),
      h("div.small.muted", { class: "mt" },
        `${v.model || ""}${v.readTookSeconds ? ` · took ${clock(v.readTookSeconds)}` : ""} · ${ago(v.readAt)}. It gives no verdict.`,
        v.isolation === "soft" ? " It used its own tools, so Docket's directory limits were not enforced." : ""),
      h("button.btn.quiet.small", { class: "mt", onclick: () => post(v.self ? "/api/self" : "/api/reread", { key: v.key }).then(() => refresh(true), (e) => toast(e.message)) }, "Read it again")),
  ];
  return { left, right };
}

// classifieds are your rules on this change, as small boxed ads.
function classifieds(v) {
  const hits = v.brief.ruleHits || [];
  return h("div.block", { class: "gap-u" },
    h("div.label.ink", "Classifieds: your rules on this change"),
    hits.length ? h("div.classifieds", hits.map((r) => {
      const rule = v.rules[r.rule];
      return h("div.ad",
        h("span.stamp" + (r.result === "violated" ? ".red" : r.result === "passed" ? "" : ".open"), r.rule === "repo" ? "Repo" : r.rule),
        h("b", rule ? rule.text : r.rule === "repo" ? "The repository's own conventions" : ""),
        h("em", prose(r.note)));
    })) : h("div.small.muted", "None of your rules applies to this change."),
    h("a.small", { href: "#/rules" }, "Open the rulebook"));
}

// heldDraft is someone else's draft the agent leaves unread until it is
// marked ready, unless the user added it by hand.
const heldDraft = (v) => !!v.pr.draft && !v.self && !(v.pr.why || []).includes("added by hand");

function waiting(v) {
  if (heldDraft(v) && v.status === "queued") {
    return h("div.block",
      h("h1.title", `${v.pr.author} is still drafting this`),
      h("p.lede", "Your agent reads it once it's marked ready for review, so you don't spend a read on work in progress. It comes back to your inbox then."),
      h("div.row", h("a.btn.quiet", { href: v.pr.url || "#", target: "_blank", rel: "noreferrer", onclick: openExternal }, "See it on GitHub"),
        h("button.btn.quiet", { onclick: () => post("/api/remove", { key: v.key }).then(() => go("#/")).catch((e) => toast(e.message)) }, "Remove from the queue")));
  }
  if (v.status === "failed") {
    return h("div.block",
      h("h1.title", "This one could not be read"),
      h("pre.code.out", v.error),
      h("div.row", h("button.btn.primary", { onclick: () => post("/api/reread", { key: v.key }).then(() => refresh(true)).catch((e) => toast(e.message)) }, "Try again"),
        !v.self && h("button.btn.quiet", { onclick: () => post("/api/remove", { key: v.key }).then(() => go("#/")).catch((e) => toast(e.message)) }, "Remove from the queue")));
  }
  if (v.self) {
    return h("div.block",
      h("h1.title", "Your agent is reviewing your pull request"),
      h("p.lede", "It reads it the way you read other people's: it runs the branch and the commit it forked from side by side, checks what the description claims, holds it to your rulebook, and comes back with what a reviewer would stop on, so you can settle it before anyone else looks."),
      h("div.pencil", h("div.label", "Now"), h("div", h("span.live"), h("span", { "data-activity": v.key }, v.activity || "Queued"))),
      h("p.small.muted", "You can leave. Docket tells you when it is ready."));
  }
  return h("div.block",
    h("h1.title", "Your agent is reading this"),
    h("p.lede", "It has the branch and the commit it forked from checked out side by side. It runs both, checks what the description claims, applies your rulebook, and comes back with what it proved, what it could not, and where you are needed."),
    h("div.pencil", h("div.label", "Now"), h("div", h("span.live"), h("span", { "data-activity": v.key }, v.activity || "Queued"))),
    h("p.small.muted", "You can leave. Docket tells you when it is ready."));
}


// lensName is a lens's name as it ran on this read, or its id.
function lensName(v, id) {
  const l = (v.lenses || []).find((x) => x.id === id);
  return l ? l.name : id;
}

// howRead says how the brief was read, when it was more than one session:
// the lenses and what came of their leads, or what the critic removed.
function howRead(v) {
  const lenses = v.lenses || [], c = v.critic, p = v.pair;
  if (!lenses.length && !c && !p) return null;
  const parts = [];
  if (p) parts.push(pairNote(v, p));
  if (lenses.length) {
    const ran = lenses.filter((l) => !l.failed);
    const leads = ran.reduce((n, l) => n + l.leads, 0), kept = ran.reduce((n, l) => n + l.kept, 0);
    const model = [...new Set(ran.map((l) => l.model).filter(Boolean))].join(", ");
    parts.push(h("div.small", { class: "mt" },
      `${v.strategy === "swarm" ? "A swarm" : "A panel"} of ${plural(lenses.length, "lens", "lenses")}${model ? ` on ${model}` : ""} read it first: ${plural(leads, "lead")}, ${kept} made ${kept === 1 ? "a decision" : "decisions"}.`),
      h("div.small", { style: { display: "grid", gridTemplateColumns: "1fr auto", gap: "2px 12px" } },
        lenses.map((l) => [h("span", l.name), h("span.mono.muted", { title: l.error || "" }, l.failed ? "failed" : `${l.kept} of ${l.leads}`)])));
  }
  if (c) {
    parts.push(h("div.small", { class: "mt" }, c.failed
      ? `The critic could not finish (${c.error}), so the first brief stands.`
      : c.dropped && c.dropped.length
        ? [`A critic checked the brief and removed ${plural(c.dropped.length, "decision")}`, c.changed ? ` and changed ${plural(c.changed, "claim")}` : "", ": ",
          c.dropped.map((t, i) => [i ? "; " : "", h("i", prose(t))]), "."]
        : `A critic checked the brief and removed nothing${c.changed ? `, but changed ${plural(c.changed, "claim")}` : ""}.`));
  }
  return parts;
}

// pairNote says how a pair read went: one reader, or two and the merge, and
// whose brief stands when something failed.
function pairNote(v, p) {
  const readers = p.readers || [];
  const name = (role) => (role === "blind" ? "the reader without the description" : "the reader with the description");
  const model = [...new Set(readers.map((r) => r.model).filter(Boolean))].join(", ");
  if (readers.length === 1) {
    return h("div.small", { class: "mt" }, `The change was small, so one reader${model ? ` on ${model}` : ""} read it, with no merge.`);
  }
  const did = readers.map((r) => r.failed ? `${name(r.role)} could not finish` : `${name(r.role)} raised ${plural(r.decisions, "decision")}`);
  let after;
  if (p.merge === "ran") {
    const counts = { blind: 0, sighted: 0, both: 0 };
    for (const d of (v.brief && v.brief.decisions) || []) {
      const r = d.readers || [];
      if (r.includes("blind") && r.includes("sighted")) counts.both++;
      else if (r.includes("blind")) counts.blind++;
      else if (r.includes("sighted")) counts.sighted++;
    }
    after = `A merge on ${v.model || "your agent's own model"} wrote this brief from theirs: ${counts.both} found by both, ${counts.blind} only without the description, ${counts.sighted} only with it.`;
  } else {
    after = `The merge could not finish${p.mergeError ? ` (${p.mergeError})` : ""}, so the brief from ${name(p.stood)} stands.`;
  }
  return h("div.small", { class: "mt" },
    `Two readers${model ? ` on ${model}` : ""} read it at once: ${did.join("; ")}. ${after} Their briefs are kept beside it as blind-brief.json and sighted-brief.json.`);
}

// spotAndApprove picks one hunk from the sections taken on proof, and once the
// reviewer says the proof holds for it, records the spot-check and asks to
// post Approve.
function spotAndApprove(S, v, fast) {
  const hunks = v.brief.sections.filter((s) => s.kind !== "judgment").flatMap((s) =>
    (v.sectionDiffs[s.id] || []).flatMap((fd) => (fd.hunks || []).map((hk) => ({ section: s, fd: { ...fd, hunks: [hk] } }))));
  if (!hunks.length) { go(href(v.key, "signoff")); return; }
  // The pick is kept, so a refresh from a live update shows the same hunk.
  if (!S.fast || S.fast.key !== v.key || S.fast.n >= hunks.length) S.fast = { key: v.key, n: Math.floor(Math.random() * hunks.length) };
  const pick = hunks[S.fast.n];
  const confirm = h("div.block.hidden", { class: "gap-u well" });
  // The draft is kept on S too: recording the spot-check sends a live update
  // that redraws the Brief, and the confirm row has to survive it.
  const showConfirm = (d) => {
    confirm.replaceChildren(...confirmPost(S, v, "APPROVE", d.comments || [], () => "", () => !!d.includeReceipt, () => { S.fast = null; fast.el.replaceChildren(); }));
    confirm.classList.remove("hidden");
    confirm.querySelector("button").focus();
  };
  const holds = async (ev) => {
    const btn = ev.currentTarget;
    btn.disabled = true;
    try {
      await post("/api/audit", { key: v.key, section: pick.section.id, done: true });
      const d = await get("/api/draft?key=" + encodeURIComponent(v.key));
      if ((d.locks || []).length) { toast("Approve is locked: " + d.locks.map((l) => l.text).join(", ")); go(href(v.key, "signoff")); return; }
      S.fast.draft = d;
      showConfirm(d);
    } catch (e) { toast(e.message); btn.disabled = false; }
  };
  if (S.fast.draft) setTimeout(() => showConfirm(S.fast.draft), 0);
  fast.el.replaceChildren(h("div.block",
    h("div.label", `One hunk, picked at random from ${pick.section.title}`),
    h("div.pencil", h("div.label", "The agent's proof"), h("div", prose(pick.section.proof))),
    code(v)(pick.fd),
    h("div.row", { class: "mid gap-u" },
      h("button.btn.primary", { onclick: holds }, "The proof holds: approve"),
      h("a.btn.quiet", { href: href(v.key, "diff") + "/" + pick.section.id }, "Read the whole section")),
    confirm));
}

// --- context helpers and diffs ------------------------------------------------------
function freshness(last) {
  if (!last || last.startsWith("0001")) return 0;
  const months = (Date.now() - new Date(last).getTime()) / (86400e3 * 30);
  return Math.max(0.15, 1 - months / 12);
}
const outURL = (v, file) => `/api/out?key=${encodeURIComponent(v.key)}&file=${encodeURIComponent(file)}`;

// --- diff ---------------------------------------------------------------------------
// code draws one file's diff as part of this review, so it can open the lines
// around a change and link them to GitHub at the commit that was read.
// A decision's lines sit on one page of a spread, too narrow to set side by
// side, so they are always unified.
const code = (v, unified) => (fd, more) => diffBlock(fd, { key: v.key, owner: v.pr.owner, repo: v.pr.repo, sha: v.readSha, fullText: v.fullText, unified, ...more });

// --- previously: the context ------------------------------------------------------
function context(v) {
  const c = v.brief.context;
  // A step with no words is an empty box that says nothing, so it is left
  // out; a path of fewer than two steps is no path at all.
  const steps = (c.path || []).filter((s) => (s.label || "").trim() || (s.note || "").trim());
  const left = [
    h("div.kick", "Previously"),
    h("h1.pg-title", c.title),
    h("p.lede", prose(c.lede)),
    steps.length > 1 ? h("div.block", { class: "gap-u" }, h("div.label.ink", "The path this change sits on"),
      h("ol.route", steps.map((s) => h("li" + (s.changed ? ".changed" : ""),
        h("div.route-top", h("b", prose(s.label || s.note)), s.changed ? h("span.stamp.sm.solid", "Changed here") : null),
        s.label && s.note ? h("div.route-note", prose(s.note)) : null,
        s.excerpt ? h("details", h("summary", h("span.label", "Show the code")), excerpt(s.excerpt))
          : s.at ? h("div.small.mono.muted", s.at) : null)))) : null,
    beforeAfter(c.beforeAfter, (f) => outURL(v, f)),
  ];
  const right = [
    (c.facts || []).length ? h("div.block", { class: "gap-u" }, h("div.label.ink", "Worth holding in mind"),
      h("ol.footnotes", c.facts.map((f) => h("li", h("div", prose(f.text), excerpt(f.excerpt), f.source || (f.at && !f.excerpt) ? h("cite", [f.at && !f.excerpt ? f.at : null, f.source].filter(Boolean).join(" · ")) : null))))) : null,
    c.analogy ? h("div.block", { class: "gap-u" }, h("div.label.ink", "Like something you know"), h("p", prose(c.analogy.text)), h("div.small.mono.muted", c.analogy.source)) : null,
    h("div.block", { class: "gap-u" }, h("div.label.ink", "Your map of this repository"),
      (v.areas || []).map((a) => h("div.small",
        h("div.row", { class: "spread gap-u" }, h("span.mono", a.area), h("span.muted", a.reviews ? `${plural(a.reviews, "review")}, ${ago(a.last)}` : "not reviewed here")),
        h("div.bar", h("i", { style: { width: Math.min(100, (a.reviews || 0) * 12) * freshness(a.last) + "%" } })))),
      h("p.small.muted", "Counted from reviews you signed in Docket. It fades with time, so this page covers what you have lost or never had.")),
    h("div.pencil", h("div.label", `Built from ${plural((c.sources || []).length, "source")}`),
      h("div.small.mono", (c.sources || []).map((s) => h("div", s.ref, s.note ? h("span.muted", " · " + s.note) : null)))),
  ];
  return { left, right };
}

// --- the full text: every changed line, in reading order -------------------------------
// The full text: every part of the brief in reading order, then any changed
// lines no part prints, so nothing in the change can appear nowhere.
function fullDiff(v) {
  const want = location.hash.split("/")[6];
  setTimeout(() => { const el = want && document.querySelector(`[data-section="${want}"]`); if (el) el.scrollIntoView(); }, 0);
  return h("div.block", { class: "gap-xl" },
    h("div.block", h("div.kick", "The full text"), h("h1.pg-title", "The whole change, in reading order"),
      h("p.lede", "Sections that need you are open. The rest are closed with the agent's proof on the lid; open one to skim it, or spot-check a hunk to keep the proof honest."),
      h("div.row", { class: "spread mid mt" }, diffTools(), h("span.small.muted", "Click a line number to copy where it is. A fold opens the lines around a change."))),
    readingOrder(v, want),
    looseLines(v));
}

// LOOSE is the id of the closing part: what no part of the brief prints.
const LOOSE = "loose";
const looseCount = (v) => (v.looseDiffs || []).reduce((n, fd) => n + (fd.hunks || []).reduce((m, hk) => m + hk.lines.filter((l) => l.k !== " ").length, 0), 0);

// looseLines is the closing part, when the brief left changed lines out of
// every part. Nobody vouched for them, so it is open, and each line carries
// the agent's dotted bar.
function looseLines(v) {
  const fds = v.looseDiffs || [];
  if (!fds.length) return null;
  const n = looseCount(v), covered = new Set();
  return h("section.block.rule-top", { "data-section": LOOSE },
    h("div.row", { class: "base gap-m" },
      h("span.part-no", v.brief.sections.length + 1),
      h("div.grow", h("h2.h2", "In no part of the brief"),
        h("div.small.muted", `The agent's parts leave out ${plural(n, "changed line")} in ${plural(fds.length, "file")}. Nothing here was explained or proved.`)),
      h("span.stamp.open", "Unread"),
      h("span.num.small.muted", plural(n, "line"))),
    h("div.block", fds.map((fd) => code(v)(fd, { covered }))));
}

function readingOrder(v, want) {
  const b = v.brief;
  return h("div.block", { class: "gap-xl" },
    b.sections.map((s, i) => {
      const fds = v.sectionDiffs[s.id] || [];
      const closed = s.kind !== "judgment" && want !== s.id;
      const hunks = fds.flatMap((fd) => (fd.hunks || []).map((hk) => ({ ...fd, hunks: [hk] })));
      const sample = h("div");
      const spot = () => {
        const pick = hunks[Math.floor(Math.random() * hunks.length)];
        sample.replaceChildren(h("div.block", h("div.label", "One hunk, picked at random"), code(v)(pick),
          h("label.check", h("input", { type: "checkbox", checked: !!v.audited[s.id], onchange: (e) => { const box = e.target; post("/api/audit", { key: v.key, section: s.id, done: box.checked }).catch((err) => { box.checked = !box.checked; toast(err.message); }); } }),
            "I checked this hunk and the proof holds for it")));
      };
      const lid = h("div.row", { class: "base gap-m" },
        h("span.part-no", i + 1),
        h("div.grow", h("h2.h2", s.title), h("div.small.muted", prose(s.why))),
        s.kind === "judgment" ? h("span.stamp.red", "Needs you") : h("span.stamp" + (s.kind === "mechanical" ? ".faint" : ".open"), KIND[s.kind]),
        h("span.num.small.muted", plural(s.lines, "line")));
      const decs = b.decisions.map((d, n) => [d, n + 1]).filter(([d]) => d.section === s.id);
      return h("section.block.rule-top", { "data-section": s.id },
        lid,
        decs.length ? h("div.row", { class: "gap-2d" }, decs.map(([d, n]) => h("a.small.tix-link", { href: href(v.key, "d", d.id) }, ticket(n, isDone(v, d.id)), d.title))) : null,
        s.kind !== "judgment" && h("div.pencil", h("div.label", "Proof"), h("div", prose(s.proof)),
          hunks.length ? h("div.row", { class: "mt mid" },
            h("button.btn.small", { onclick: spot }, "Spot-check a hunk"),
            v.audited[s.id] && h("span.stamp", "Spot-checked by you")) : null, sample),
        closed
          ? h("details", h("summary", h("span.label.ink", `Show all ${plural(s.lines, "line")} in ${plural(fds.length, "file")}`)), h("div.block", fds.map((fd) => code(v)(fd))))
          : h("div.block", fds.map((fd) => code(v)(fd))));
    }));
}

// --- the letters page: the conversation --------------------------------------------------
function letters(S, v) {
  return h("div.block", { class: "gap-l" },
    h("div.block", h("div.kick", "Letters"), h("h1.pg-title", "The letters page"),
      h("p.lede", "Reviews, line threads and comments from everyone on this pull request. Reply, resolve and comment without opening GitHub.")),
    S.conv ? renderConversation(v.key, S.conv, S.st.queue.viewer, v.pr.author, () => refresh(true)) : h("p.muted", "Could not read the conversation."));
}

// --- one decision: a feature spread ------------------------------------------------------
function decision(v, sheet, list) {
  const d = sheet.decision, a = v.answers[d.id] || {};
  const chosen = d.options.find((o) => o.id === a.option);
  const rule = d.rule && v.rules[d.rule];
  const count = v.brief.decisions.length;
  const next = nextOpen(v, d.id);
  const W = words(v);
  const where = d.anchor && d.anchor.path ? `${d.anchor.path.split("/").pop()}:${d.anchor.line}` : "";

  // Evidence the agent gathered is pasted in, as clippings: what it showed
  // first, and how it showed it folded away underneath.
  const verb = (e) => e.kind === "probe" ? "The agent wrote and ran a probe" : e.kind === "run" ? "The agent ran" : e.kind === "search" ? "The agent searched" : "The agent read";
  const evidence = (d.evidence || []).map((e, k) => {
    const ran = e.kind === "probe" || e.kind === "run" || e.code;
    const how = [e.code && h("pre.code", e.code), e.command && h("div.small.mono.muted", "$ " + e.command),
      e.file && h("div.small.muted", "Saved as ", h("span.mono", e.file), " in this review's folder, so it can be rerun.")].filter(Boolean);
    return h("div.clip" + (k % 2 ? ".tilt" : ""),
      h("div.row", { class: "spread base mb" },
        h("div.block", { class: "gap-s" }, h("div.label", verb(e)), h("b", prose(e.title))),
        e.passed === false ? h("span.stamp.solid", "Fails") : e.passed === true ? h("span.stamp", "Passes") : null),
      e.output && (ran ? h("pre.code.out", e.output) : h("p.ag", prose(e.output))),
      how.length ? h("details.how", h("summary", h("span.label", e.kind === "probe" ? "Show the probe" : "Show how")), h("div.block", { class: "gap-s" }, how)) : null);
  });

  // The pull request's own words on this point, as the fact check marked
  // them. The rest of its claims are on the contents page.
  const said = (v.brief.claims || []).filter((c) => c.decision === d.id).map((c) => {
    const [word, cls] = CLAIM[c.status] || [c.status, ""];
    return h("div.corr.here", h("span.stamp" + cls, word), h("div", h("div.said", prose(c.text)), h("div.ev", prose(c.evidence))));
  });

  const asks = (v.asks || []).filter((q) => q.decision === d.id);
  const askInput = h("input.field", { placeholder: "Ask the agent to check something", "aria-label": "Question for the agent" });
  const ask = async () => {
    if (!askInput.value.trim()) return;
    try { await post("/api/ask", { key: v.key, decision: d.id, question: askInput.value }); askInput.value = ""; refresh(true); }
    catch (e) { toast(e.message); }
  };
  askInput.addEventListener("keydown", (e) => { if (e.key === "Enter") ask(); });

  const comment = chosen && h("textarea.field.ruled", { rows: 5, id: "comment-" + d.id, value: a.comment || chosen.comment || "",
    onchange: (e) => answer(v, d, { comment: e.target.value === chosen.comment ? "" : e.target.value }) });

  const fb = (id, label) => h("button.btn.small" + (a.feedback === id ? ".primary" : ""), { onclick: () => answer(v, d, { feedback: id }) }, label);
  const makeRule = async () => {
    try {
      const r = await post("/api/rule", { text: d.proposedRule.text, applies: d.proposedRule.applies, scope: `${v.pr.owner}/${v.pr.repo}`, severity: chosen && chosen.effect === "blocking" ? "blocking" : "note", status: "trial",
        origin: `Drafted from your decision on ${v.pr.owner}/${v.pr.repo} #${v.pr.number}`, why: "drafted from a decision, on trial" });
      toast(`${r.id} added, on trial in ${v.pr.owner}/${v.pr.repo} only.`);
    } catch (e) { toast(e.message); }
  };

  // The headline and the finding run across the fold, so the spread opens
  // on what is wrong. While the decision waits on you, a pass of the spot
  // drum runs under the headline.
  const head = [
    h("div.kicker", ticket(sheet.n, !!a.option, true), h("span.label.ink", `${W.decision} ${sheet.n} of ${count} · ${whyOf(v, d)}`), newStamp(v, d.id)),
    d.headline ? h("h1.headline", h("span" + (a.option ? "" : ".hl"), d.headline)) : null,
    d.headline ? h("p.statement", prose(d.title)) : h("h1.statement", prose(d.title)),
    // On one column the case comes first, in reading order; this is the short way to the call.
    h("a.small.to-call", { href: "#", onclick: (e) => { e.preventDefault(); const el = document.querySelector(".coupon"); if (el) { el.scrollIntoView({ block: "start" }); const b = el.querySelector("button"); if (b) b.focus({ preventScroll: true }); } } }, "Your call \u2193"),
  ];

  // The left page is the case: how it happens, what the pull request said
  // about it, what it does, and the proof.
  const left = [
    h("p.lede-body", prose(d.detail)),
    said.length ? h("section.corrections.one", { "aria-label": "What the pull request says" },
      h("header", h("span", "What the pull request says")), said) : null,
    beforeAfter(d.beforeAfter, (f) => outURL(v, f)),
    (v.hotDiffs[d.id] || []).length ? h("div.block", { class: "gap-u" },
      h("div.row", { class: "spread base" }, h("div.label.ink", "The lines that matter"), d.section && h("a.small", { href: href(v.key, "diff") + "/" + d.section }, "See the whole section")),
      (v.hotDiffs[d.id] || []).map((fd) => code(v, true)(fd, { wrap: true }))) : null,
    evidence.length ? h("div.block", { class: "gap-u" }, h("div.label.ink", "What the agent found"), evidence) : null,
  ];

  const coupon = h("div.coupon",
    h("span.scissors", { "aria-hidden": "true" }, "✂"),
    h("div.coupon-in", { role: "group", "aria-label": "Your call" },
      h("div.chead", h("b", "Your call"), h("span", v.self ? "Settle it before anyone else looks" : `Clip and return to ${v.pr.author}`)),
      h("div.question", prose(d.question)),
      h("div.block", { class: "gap-u" }, d.options.map((o, i) =>
        h("button.tick", { "aria-pressed": String(a.option === o.id), onclick: () => answer(v, d, { option: a.option === o.id ? "" : o.id }) },
          h("span.box", { "aria-hidden": "true" }, i + 1),
          h("span", h("b", o.label), h("small", prose(o.detail))),
          h("span.stamp" + (o.effect === "blocking" ? ".red" : o.effect === "ask" ? ".open" : ""), W[o.effect] || o.effect)))),
      chosen && !(v.self && chosen.effect === "accept") && h("div.letter",
        h("label.label", { for: "comment-" + d.id }, v.self
          ? (chosen.effect === "blocking" ? "The fix, as your agent will get it" : where ? `Note for reviewers on ${where}` : "Note for reviewers")
          : chosen.effect === "accept" ? "A note to post, if you want one" : where ? `Comment on ${where}` : "Comment for the review"),
        comment,
        h("div.small.muted", v.self
          ? (chosen.effect === "blocking" ? "Drafted by the agent. Your agent works from this when you hand it the fixes, or fix it yourself." : "Drafted by the agent. It posts under your name only when you post your notes, so make it yours.")
          : (chosen.comment ? "Drafted by the agent. It goes out under your name, so make it yours. " : "") + "Nothing posts until you sign.")),
      a.option && h("div.coupon-foot", h("span"),
        h("a.btn.red.small", { href: next ? href(v.key, "d", next.id) : href(v.key, "signoff") },
          next ? `Next: ${W.decisions} ${v.brief.decisions.indexOf(next) + 1} →` : `On to ${W.toSignoff} →`)),
      h("div.block.rule-top", { class: "gap-s" },
        h("div.label", "Not sure? Ask the agent"),
        asks.map((q) => h("div.block", { class: "gap-s" }, h("div.small", { class: "strong" }, q.question),
          h("div.thread.small", { "data-ask": q.id }, q.pending ? "" : q.answer), q.pending && h("div.small.muted", h("span.live"), "The agent is looking"))),
        h("div.row", { class: "one-line gap-u" }, askInput, h("button.btn.small", { onclick: ask }, "Ask")))));

  // The right page is the call alone, on a rail that stays in view while
  // the case scrolls beside it. Feedback on the rule that raised it comes
  // last: it is about the next review, not this one.
  const right = h("div.call-rail",
    coupon,
    rule && h("div.pencil.rule-note",
      h("div.small", "Raised by your rule ", h("b", rule.id), ": ", rule.text),
      h("div.row", { class: "mid gap-s" }, h("span.small.muted", "Right to stop you?"), fb("useful", "Yes"), fb("not-here", "Not in this repo"), fb("stop", "Stop raising it"))),
    !rule && d.proposedRule && h("div.pencil.rule-note",
      h("div.small", "No rule of yours raised this. Want to be stopped here again?"),
      h("div.small", { class: "strong" }, d.proposedRule.text),
      h("div", h("button.btn.small", { onclick: makeRule }, "Make it a rule, on trial"))));
  return { head, left, right };
}

// A comment's failing probe rides at its end as a folded block. On the page
// it is an attachment: the words stay the reviewer's to edit, and the probe
// goes with them unless they take it off.
const PROBE = /\n\n<details><summary>([^<]*)<\/summary>([\s\S]*)<\/details>\s*$/;
function splitProbe(c) {
  const m = (c.body || "").match(PROBE);
  if (!m) return { ...c };
  return { ...c, body: c.body.slice(0, m.index), extra: m[0], extraTitle: m[1].trim(), extraText: m[2].replace(/```\n?/g, "").trim(), keep: true };
}
// outgoing is the comments as they post: each with its attachment back on.
const outgoing = (comments) => comments.map(({ extra, extraTitle, extraText, keep, ...c }) => ({ ...c, body: c.body + (extra && keep ? extra : "") }));
const attachment = (c) => c.extra && h("div.attach",
  h("details.how", h("summary", h("span.label", `Attached: ${c.extraTitle}`)), h("pre.code.out", c.extraText)),
  h("label.check.small", h("input", { type: "checkbox", checked: c.keep, onchange: (e) => { c.keep = e.target.checked; } }), "Send it with the comment, so the author can rerun it"));

// --- sign-off: letters to the author, and the card they go on ----------------------------
function signoff(S, v) {
  const d = S.draft, b = v.brief;
  if (!d) return { full: h("p", "Loading") };
  const comments = (d.comments || []).map(splitProbe);
  const sent = v.status === "posted" && v.posted && S.repost !== v.key;
  const bodyBox = h("textarea.field.ruled", { rows: 4, id: "summary", value: d.body || "", "aria-label": "Review summary",
    placeholder: sent ? "" : "Anything you want to say in your own words. Comments that cannot sit on a line are added on their own." });
  // Whether the receipt goes in: the setting decides the default, and the
  // reviewer can change it for this one review.
  if (!S.receipt || S.receipt.key !== v.key) S.receipt = { key: v.key, on: !!d.includeReceipt };
  const decN = (id) => b.decisions.findIndex((x) => x.id === id) + 1;
  const files = v.pr.files || Object.values(v.sectionDiffs).flat().length;

  const left = [
    h("div.kick", "What you're sending"),
    h("h1.pg-title", "Letters to the author"),
    comments.length ? h("div.letters", comments.map((c) => h("div.lt",
      h("div.re",
        c.decision && decN(c.decision) ? ticket(decN(c.decision), true) : null,
        h("span.stamp" + (c.label === "Blocking" ? ".contra" : c.label === "Question" ? ".open" : ""), c.label),
        c.standard && h("span.stamp.faint", c.standard),
        h("span", c.inline ? `Re: ${c.path}:${c.line}` : "In the review body")),
      h("textarea.field.ruled", { rows: Math.min(8, 1 + Math.ceil(c.body.length / 62)), value: c.body, "aria-label": "Comment", oninput: (e) => { c.body = e.target.value; } }),
      attachment(c))))
      : h("p.muted", b.decisions.length ? "No comments yet. Each decision you answer drafts one here." : "No comments. Nothing in this change needed one."),
    h("div.block", { class: "gap-u" }, h("div.label.ink", "What you decided"),
      b.decisions.length ? h("div.scroll-x", h("table.reg", h("tbody", b.decisions.map((dec, i) => {
        const a = v.answers[dec.id] || {}, o = dec.options.find((x) => x.id === a.option);
        return h("tr.go", { onclick: () => go(href(v.key, "d", dec.id)) },
          h("td", { class: "fit" }, ticket(i + 1, !!o)),
          h("td", h("div", { class: "strong" }, prose(dec.headline || dec.title), newStamp(v, dec.id)), h("div.small.muted", o ? `${o.label}. ${o.detail}` : "Not answered")),
          h("td.r", { class: "fit" }, !o ? h("span.stamp.open", "Open") : o.effect === "blocking" ? h("span.stamp.contra", "Blocking") : o.effect === "ask" ? h("span.stamp.open", "Asked") : h("span.stamp", "Accepted")),
          h("td.r.num.muted", { class: "fit" }, clock(v.seconds[dec.id] || 0)));
      })))) : h("p.muted", "The agent found nothing that needs a person's judgment.")),
  ];

  const right = [
    h("div.kick", `You are signing ${plural(b.decisions.length, "decision")}, not ${plural(files, "file")}`),
    postcard(v, d, bodyBox, comments, sent),
    verdict(S, v, d, comments, bodyBox),
    receipt(S, v, d),
  ];
  return { left, right };
}

// postcard is the review as a card: your summary on the left, the address
// and a stamp on the right. Once posted, the verdict is stamped across it.
function postcard(v, d, bodyBox, comments, posted) {
  const p = v.pr, sha = v.readSha ? v.readSha.slice(0, 7) : "not yet read";
  const sent = posted && v.posted;
  const ready = sent || !(d.locks || []).length;
  // The stamp lands once, when the review has just posted; after that it is printed.
  const fresh = sent && Date.now() - new Date(v.posted.at).getTime() < 8000;
  return h("div.postcard",
    h("div.pc-msg",
      h("label.label.ink", { for: "summary" }, `Dear ${p.author},`),
      bodyBox,
      !sent && h("div.small.text-2", comments.length ? `${plural(comments.length, "comment")} on the left ${comments.length === 1 ? "goes" : "go"} with it.` : "Nothing else goes with it.")),
    h("div.pc-addr",
      h("div.pstamp" + (ready ? ".paid" : ""), ready ? h("div", h("b", `#${p.number}`), sent ? "posted" : "ready to post") : h("div", "Approve is locked")),
      h("div.addr", h("span", `To: ${p.author}`), h("span", `${p.owner}/${p.repo} #${p.number}`), h("span", `at ${sha}`))),
    sent && h("div.vstamp" + (fresh ? ".fresh" : ""), { role: "img", "aria-label": `${EVENT[v.posted.event] || "Posted"}, posted ${ago(v.posted.at)}` },
      STAMPED[v.posted.event] || "Posted", h("small", `${ago(v.posted.at)} · ${sha}`)));
}
const STAMPED = { APPROVE: "Approved", COMMENT: "Commented", REQUEST_CHANGES: "Changes requested" };

// receipt is the attention receipt, as a till slip.
function receipt(S, v, d) {
  const p = v.pr;
  return h("div.receipt",
    h("h4", "Attention receipt"),
    h("div.c", `${p.owner}/${p.repo} #${p.number}`, h("br"), `read at ${v.readSha ? v.readSha.slice(0, 7) : "-"}`),
    h("hr"),
    (d.receipt || []).map((l) => h("div.r", h("span", l.title, h("em", `${plural(l.lines, "line")} · ${l.covered}`)), h("span", clock(l.seconds)))),
    h("hr"),
    h("div.r.tot", h("span", "Your time"), h("span", clock(d.totalSeconds || 0))),
    h("label.check", h("input", { type: "checkbox", checked: S.receipt.on, onchange: (e) => { S.receipt.on = e.target.checked; } }), "Include it in the review"),
    h("div.c", "Nobody downstream has to guess whether approved meant read. It posts folded, under your summary, with the time as it stands when you post."));
}

// --- wrap up (a self-review's sign-off) -------------------------------------------
// wrapUp settles what the author decided: fixes go to their agent or to
// them, notes for reviewers post as one comment review, and nothing is
// approved. Then the pull request's next move.
function wrapUp(S, v) {
  const d = S.draft, b = v.brief, W = words(v);
  if (!d) return { full: h("p", "Loading") };
  const key = v.key, p = v.pr;
  const m = (S.st.mine || []).find((x) => `${x.pr.owner}/${x.pr.repo}#${x.pr.number}` === key);
  const t = m && m.tend;
  const tendOff = (S.st.config.tend || "auto") === "off";
  const rows = b.decisions.map((dec, i) => {
    const a = v.answers[dec.id] || {};
    return { dec, n: i + 1, a, o: dec.options.find((x) => x.id === a.option) };
  });
  const open = rows.filter((r) => !r.o).length;
  const fixes = rows.filter((r) => r.o && r.o.effect === "blocking");
  const handed = v.handed && v.handed.sha === v.readSha ? v.handed : null;
  const posted = v.posted && v.posted.sha === v.readSha ? v.posted : null;
  const comments = (d.comments || []).map(splitProbe);
  const decN = (id) => b.decisions.findIndex((x) => x.id === id) + 1;
  const hand = (by, msg) => async (ev) => {
    const btn = ev.currentTarget;
    btn.disabled = true;
    try { await post("/api/handoff", { key, by }); toast(msg); refresh(true); } catch (e) { toast(e.message); btn.disabled = false; }
  };

  let fixState;
  if (!fixes.length) fixState = null;
  else if (handed && handed.by === "you") fixState = h("p.small", "You're fixing these yourself. When you push, Docket reads it again and says which findings the push resolved.");
  else if (handed) {
    const held = t ? (t.actions || []).filter((a) => a.state === "waiting").length : 0;
    fixState = h("div.pencil",
      h("div.label", "Handed to your agent " + ago(handed.at)),
      t && t.status === "running" ? h("div", h("span.live"), h("span", { "data-tend": key }, t.activity || "Working")) :
        held ? h("div", `${plural(held, "step")} ${held === 1 ? "waits" : "wait"} for your OK. `, h("a", { href: mineHref(key) }, "Check it")) :
          h("div", t && t.summary ? prose(t.summary) : "It's done. ", " ", h("a", { href: mineHref(key) }, "See what it did")),
      h("div.small.muted", { class: "mt-s" }, "Each commit goes through the same gate as any step on your pull requests. When one is pushed, Docket reads it again."));
  } else {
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
        h("button.btn.red", { onclick: (ev) => send(S, v, "COMMENT", "", comments, false, ev) }, "Post notes"),
        h("button.btn.quiet", { onclick: () => confirmRow.classList.add("hidden") }, "Cancel")));
    confirmRow.classList.remove("hidden");
    confirmRow.querySelector("button").focus();
  };

  const next = nextItem(S);
  const left = [
    h("div.kick", "Wrap up"),
    h("h1.pg-title", open ? `${plural(open, "finding")} still to settle` : "Wrap up your self-review"),
    h("p.lede", "What you chose to fix goes to your agent, or stays with you. What you chose to explain posts as notes on your pull request, so reviewers read your reasoning before they have to ask. Nothing here approves anything."),
    h("div.block", { class: "gap-u" }, h("div.label.ink", "Your findings"),
      rows.length ? h("div.scroll-x", h("table.reg", h("tbody", rows.map((r) => h("tr.go", { onclick: () => go(href(key, "d", r.dec.id)) },
        h("td", { class: "fit" }, ticket(r.n, !!r.o)),
        h("td", h("div", { class: "strong" }, prose(r.dec.headline || r.dec.title), newStamp(v, r.dec.id)), h("div.small.muted", r.o ? `${r.o.label}.` : "Not settled")),
        h("td.r", { class: "fit" }, !r.o ? h("span.stamp.open", "Open") : h("span.stamp" + (r.o.effect === "blocking" ? ".contra" : r.o.effect === "ask" ? ".open" : ""), W[r.o.effect]))))))) :
        h("p.muted", "Your agent found nothing a reviewer would stop on.")),
    fixes.length > 0 && h("div.block", { class: "gap-u" }, h("div.label.ink", `Fix before review · ${fixes.length}`),
      fixes.map((r) => h("div.block", { class: "gap-s" },
        h("div.row", { class: "mid gap-u" }, ticket(r.n, true), h("span", { class: "strong" }, prose(r.dec.headline || r.dec.title)),
          r.dec.anchor && r.dec.anchor.path && h("span.small.mono.muted", `${r.dec.anchor.path}:${r.dec.anchor.line}`)),
        h("div.small", prose(r.a.comment || r.o.comment || r.o.label)))),
      fixState),
  ];

  const right = [
    h("div.kick", "Notes for reviewers"),
    comments.length ? h("div.letters", comments.map((c) => h("div.lt",
      h("div.re", c.decision && decN(c.decision) ? ticket(decN(c.decision), true) : null, h("span", c.inline ? `Re: ${c.path}:${c.line}` : "In the comment body")),
      h("textarea.field.ruled", { rows: Math.min(8, 1 + Math.ceil(c.body.length / 62)), value: c.body, "aria-label": "Note", oninput: (e) => { c.body = e.target.value; } }),
      attachment(c))))
      : h("p.muted", "No notes. A finding you choose to leave and explain becomes one."),
    posted ? h("div.small", `Posted ${ago(posted.at)}. `, posted.url && h("a", { href: posted.url, target: "_blank", rel: "noreferrer", onclick: openExternal }, "See them on GitHub"))
      : comments.length > 0 && h("div", h("button.btn", { "data-post-notes": "", onclick: askPost }, "Post notes…")),
    confirmRow,
    (d.warnings || []).length > 0 && h("div.block", { class: "gap-s" }, d.warnings.map((w) => reasonLink(v, w, h("span.small.muted", prose(w.text))))),
    h("div.yours",
      h("div.label", "Then"),
      p.draft && h("button.btn" + (!open && (!fixes.length || handed) ? ".red" : ""), { onclick: async (ev) => {
        ev.currentTarget.disabled = true;
        if (await act(key, { kind: "ready" })) { toast("Marked ready for review."); refresh(true); } else ev.currentTarget.disabled = false;
      } }, "Mark ready for review"),
      h("a.btn", { href: mineHref(key) }, "Back to your pull request"),
      next && h("div.block", { class: "gap-s rule-top" },
        h("div.label", "Next up"),
        h("div.small", h("span.mono", `${next.pr.owner}/${next.pr.repo} #${next.pr.number}`), next.mine ? " · yours" : ""),
        h("div", { class: "strong" }, next.pr.title),
        h("a.btn.primary", { href: itemHref(next) }, `${next.action} · ${next.minutes} min →`)),
      h("div.small.muted", "When you push, Docket reads it again and carries your answers over for every finding that still stands.")),
  ];
  return { left, right };
}

const EVENT = { APPROVE: "Approve", COMMENT: "Comment only", REQUEST_CHANGES: "Request changes" };

// verdict is how the card is sent. The verdict Docket suggests is your move,
// printed over the spot drum. A verdict button only opens a confirm row, as
// Merge does on your own pull requests: nothing posts on one click. Once the
// review is posted, this becomes the way on to the next pull request.
function verdict(S, v, d, comments, bodyBox) {
  if (v.status === "posted" && v.posted && S.repost !== v.key) return h("div.yours", posted(S, v));
  const locked = (d.locks || []).length > 0, suggested = d.event;
  const confirmRow = h("div.block.hidden", { class: "gap-u well" });
  const ask = (event) => {
    confirmRow.replaceChildren(...confirmPost(S, v, event, comments, () => bodyBox.value, () => S.receipt.on, () => confirmRow.classList.add("hidden")));
    confirmRow.classList.remove("hidden");
    confirmRow.querySelector("button").focus();
  };
  const btn = (event, label, disabled) => h("button.btn" + (suggested === event && !disabled ? ".red" : ""), { disabled, "data-suggested": suggested === event ? "" : null, onclick: () => ask(event) }, label);
  const pick = EVENT[suggested] && !(suggested === "APPROVE" && locked);
  return h("div.block.verdicts", { class: "gap-m" },
    h("div.row", { class: "mid gap-m" },
      btn("REQUEST_CHANGES", "Request changes"),
      btn("COMMENT", "Comment only"),
      btn("APPROVE", locked ? "Approve · locked" : "Approve", locked)),
    pick && h("div.small.muted", h("span.kbd", MOD), " ", h("span.kbd", "Enter"), " picks ", h("i", EVENT[suggested]), ", and ", h("span.kbd", "Enter"), " again posts it."),
    confirmRow,
    locked && h("div.block", { class: "gap-s" }, h("div.small", "Approve unlocks when none of these remain:"),
      d.locks.map((l) => reasonLink(v, l, h("span.small", l.text)))),
    (d.warnings || []).map((w) => reasonLink(v, w, h("span.small.muted", prose(w.text)))),
    h("div.small.muted", "When the author pushes, Docket reads again and brings you only what changed."));
}

// confirmPost is the confirm row's content: what will post, where, and the
// one button that posts it.
function confirmPost(S, v, event, comments, body, receipt, cancel) {
  const inline = comments.filter((c) => c.inline && c.body.trim()).length;
  const sha = v.readSha ? v.readSha.slice(0, 7) : "the commit that was read";
  return [
    h("div", "Post ", h("i", EVENT[event]), ` with ${inline ? plural(inline, "inline comment") : "no inline comments"} on `, h("span.mono", sha), "?"),
    h("div.row", { class: "mid gap-u" },
      h("button.btn.red", { onclick: (ev) => send(S, v, event, body(), comments, receipt(), ev) }, "Post review"),
      h("button.btn.quiet", { onclick: cancel }, "Cancel")),
  ];
}

// reasonLink makes a lock or warning lead to where it is settled: the
// decision behind it, or the section to spot-check.
function reasonLink(v, r, text) {
  const n = r.decision ? v.brief.decisions.findIndex((x) => x.id === r.decision) + 1 : 0;
  if (n) return h("a.small.tix-link", { href: href(v.key, "d", r.decision) }, ticket(n, isDone(v, r.decision)), text);
  if (r.section) return h("div", text, " ", h("a.small", { href: href(v.key, "diff") + "/" + r.section }, "Spot-check one"));
  return h("div", text);
}

async function send(S, v, event, body, comments, receipt, ev) {
  const btn = ev && ev.currentTarget;
  if (btn) btn.disabled = true;
  try {
    await post("/api/post", { key: v.key, event, body, comments: outgoing(comments), receipt });
    S.repost = null;
    S.fast = null;
    // What is posted is past taking back with a key.
    lastAnswer = null;
    toast(v.self ? "Your notes are on GitHub." : "Posted to GitHub.");
    // The way on to the next review is on Sign-off.
    if (S.route.sheet !== "signoff") go(href(v.key, "signoff")); else refresh(true);
  } catch (e) {
    toast(e.message);
    if (btn) btn.disabled = false;
  }
}

// posted is the receipt that replaces the verdict buttons, and the way on to
// whatever the inbox has next, review or not.
function posted(S, v) {
  const next = nextItem(S);
  return [
    h("div.label", "Posted"),
    h("div", "You posted ", h("i", EVENT[v.posted.event] || "a review"), " ", ago(v.posted.at), "."),
    v.posted.url && h("a.small", { href: v.posted.url, target: "_blank", rel: "noreferrer", onclick: openExternal }, "See it on GitHub"),
    next
      ? h("div.block", { class: "gap-s rule-top" },
        h("div.label", "Next up"),
        h("div.small", h("span.mono", `${next.pr.owner}/${next.pr.repo} #${next.pr.number}`), next.mine ? " · yours" : ""),
        h("div", { class: "strong" }, next.pr.title),
        h("div.small.text-2", next.why),
        h("a.btn.primary", { href: itemHref(next) }, `${next.action} · ${next.minutes} min →`))
      : h("div.block", { class: "gap-s" }, h("div", { class: "strong" }, "Nothing else to do"), h("a.btn", { href: "#/" }, "Back to today's issue")),
    next && h("div.small.muted", h("span.kbd", "n"), " opens it"),
    h("button.btn.quiet.small", { onclick: () => { S.repost = v.key; refresh(true); } }, "Post another review"),
  ];
}

// nextItem is the first thing in the inbox to do after this review: the
// inbox's own order, so it may be one of the user's pull requests.
export function nextItem(S) {
  return ((S.st && S.st.inbox) || []).find((it) => it.key !== S.route.key && ["quick", "closer", "skim"].includes(it.band)) || null;
}

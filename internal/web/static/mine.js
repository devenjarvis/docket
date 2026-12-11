// One of the user's own pull requests: what blocks it, its checks, its
// conversation and the controls to move it along. The list is the inbox's.

import { h, get, post, toast, ago, openExternal, prose, plural } from "./dom.js";
import { renderConversation, act } from "./conversation.js";
import { refresh } from "./app.js";
import { diffBlock, parsePatch } from "./code.js";

export function mineHref(key) {
  const m = key.match(/^(.+)\/(.+)#(\d+)$/);
  return `#/m/${m[1]}/${m[2]}/${m[3]}`;
}

const LANE_STAMP = { "needs-you": ["Needs you", ".red"], ready: ["Ready to merge", ".solid"], waiting: ["Waiting", ".open"] };

const failed = (c) => c.status === "COMPLETED" && ["FAILURE", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE", "ERROR"].includes(c.conclusion);
const pending = (c) => c.status !== "COMPLETED";

function duration(c) {
  if (!c.startedAt || c.startedAt.startsWith("0001")) return "";
  const end = c.completedAt && !c.completedAt.startsWith("0001") ? new Date(c.completedAt) : new Date();
  const s = Math.max(0, Math.round((end - new Date(c.startedAt)) / 1000));
  return s < 60 ? `${s} s` : `${Math.floor(s / 60)} min ${s % 60} s`;
}

function checkStamp(c) {
  if (pending(c)) return h("span.stamp.open", c.status === "QUEUED" ? "Queued" : "Running");
  if (failed(c)) return h("span.stamp.red", c.conclusion.toLowerCase().replace("_", " "));
  return h("span.stamp" + (c.conclusion === "SUCCESS" ? "" : ".faint"), c.conclusion.toLowerCase());
}

function checks(m) {
  const list = m.checks || [];
  if (!list.length) return h("p.muted", "No checks ran on the head commit.");
  const key = m.pr.owner + "/" + m.pr.repo + "#" + m.pr.number;
  const runs = [...new Set(list.filter((c) => failed(c) && c.runId).map((c) => c.runId))];
  const rows = [];
  for (const c of [...list].sort((a, b) => failed(b) - failed(a) || pending(b) - pending(a))) {
    rows.push(h("tr",
      h("td", h("b", c.name), c.workflow && h("div.small.muted", c.workflow), c.required && h("div.small.muted", "required")),
      h("td", checkStamp(c)),
      h("td.num.small", duration(c)),
      h("td.r", c.url && h("a.small", { href: c.url, target: "_blank", rel: "noreferrer", onclick: openExternal }, "Details"))));
    if (failed(c) && c.jobId) {
      const out = h("pre.code.out", { style: { maxHeight: "360px", overflow: "auto" } }, "Loading the log…");
      let loaded = false;
      const d = h("details", {
        ontoggle: async () => {
          if (!d.open || loaded) return;
          loaded = true;
          try { out.textContent = (await get(`/api/log?key=${encodeURIComponent(key)}&job=${c.jobId}`)).log || "The log is empty."; }
          catch (e) { out.textContent = e.message; loaded = false; }
        },
      }, h("summary.small", "The end of the failed log"), out);
      rows.push(h("tr", h("td", { colspan: 4 }, d)));
    }
  }
  return h("div",
    h("div.scroll-x", h("table.reg", h("tbody", rows))),
    runs.length > 0 && h("div.row", { class: "mt" },
      runs.map((run) => h("button.btn.small", { onclick: async () => { if (await act(key, { kind: "rerun", run })) refresh(true); } }, "Re-run failed jobs"))));
}

// controls is the author's own panel: only what GitHub would let them do now.
function controls(S, m) {
  const key = m.pr.owner + "/" + m.pr.repo + "#" + m.pr.number, st = m.state, p = m.pr;
  const methods = st.methods || [];
  const ready = (m.blockers || []).length === 0;
  const pick = h("select.field", { "aria-label": "Merge method", class: "w-auto" },
    methods.map((x) => h("option", { value: x, selected: x === "SQUASH" || null }, { MERGE: "Merge commit", SQUASH: "Squash and merge", REBASE: "Rebase and merge" }[x] || x)));
  const confirmRow = h("div.row.hidden", { class: "mid gap-u" });
  const mergeBtn = ready && methods.length > 0 && h("button.btn.red", {
    onclick: () => {
      confirmRow.replaceChildren(
        h("span", `Merge ${p.headRef} into ${p.baseRef} with ${pick.selectedOptions[0].textContent.toLowerCase()}?`),
        h("button.btn.red", { onclick: async (ev) => {
          // Off while the merge is in flight, so a second press cannot send a second one.
          const btn = ev.currentTarget; btn.disabled = true;
          if (await act(key, { kind: "merge", method: pick.value, confirm: true })) { toast("Merged."); location.hash = "#/"; } else btn.disabled = false;
        } }, "Confirm merge"),
        h("button.btn.quiet", { onclick: () => confirmRow.classList.add("hidden") }, "Cancel"));
      confirmRow.classList.remove("hidden");
    },
  }, "Merge");
  const reviewers = [...new Set((m.conversation.reviews || []).map((r) => r.author).filter((a) => a !== p.author))];
  const who = h("input.field.mono", { value: reviewers.join(", "), placeholder: "logins, comma separated", "aria-label": "Reviewers to ask" });
  const doit = (action, msg) => async () => { if (await act(key, action)) { if (msg) toast(msg); refresh(true); } };
  // Merge shows only when nothing blocks it; until then the move is Merge
  // when ready, where the repository allows auto-merge.
  const autoBtn = st.autoMergeAllowed && !ready && methods.length > 0 && (st.autoMerge
    ? h("button.btn", { onclick: doit({ kind: "auto-merge", on: false }, "Auto-merge is off.") }, "Turn off auto-merge")
    : h("button.btn", { onclick: () => doit({ kind: "auto-merge", on: true, method: pick.value }, "GitHub will merge it once nothing blocks it.")() }, "Merge when ready"));
  return h("div.yours",
    h("span.label", "Your move"),
    nextMove(S, m, key),
    (mergeBtn || autoBtn) ? h("div.row", { class: "mid gap-u" }, !st.autoMerge && pick, mergeBtn, autoBtn)
      : !ready && h("p.small.muted", "Merge opens once nothing blocks it."),
    st.autoMerge && h("p.small.muted", `Auto-merge is on (${st.autoMerge.toLowerCase()}): GitHub merges it once nothing blocks it.`),
    confirmRow,
    h("div.row", { class: "one-line gap-u mt" }, who,
      h("button.btn", { onclick: () => doit({ kind: "request-review", logins: who.value.split(",").map((s) => s.trim()).filter(Boolean) }, "Review requested.")() }, "Ask for review")));
}

// running says whether the user's agent is working on the pull request.
const running = (m) => !!(m.run && m.run.status === "running");

// toAgent puts the keyboard in the hand-off note, further down the page.
function toAgent() {
  const el = document.getElementById("hand-note");
  if (el) { el.scrollIntoView({ block: "center" }); el.focus({ preventScroll: true }); }
}

// nextMove is the one thing to do next, in the words the inbox row uses,
// with the control that does it.
function nextMove(S, m, key) {
  const it = (S.st.inbox || []).find((x) => x.key === key);
  if (!it) return null;
  const why = h("p", { class: "strong" }, it.why);
  if (it.band !== "needs-you") return [why, h("p.small.muted", "Nothing is on you right now.")];
  // Merge has its own control in this panel.
  if (it.action === "Merge") return why;
  const first = (m.blockers || []).find((b) => b.onYou);
  if (!first) return why;
  return [why, h("div.row", { class: "mid gap-u" },
    blockerMoves(S, m, key, first),
    !running(m) && h("button.btn.small.quiet", { onclick: toAgent }, "Hand it to your agent \u2193"))];
}

// blockerMoves gives a blocker the action that clears it, where there is
// one. Handing the pull request to the agent is offered once, for all of
// it, under Your agent.
function blockerMoves(S, m, key, b) {
  const doit = (action, msg, label) => h("button.btn.small", { onclick: async (ev) => {
    ev.currentTarget.disabled = true;
    if (await act(key, action)) { if (msg) toast(msg); refresh(true); } else ev.currentTarget.disabled = false;
  } }, label);
  const jump = (sels, label) => h("button.btn.small.quiet", { onclick: () => {
    const el = [sels].flat().map((x) => document.querySelector(x)).find(Boolean);
    if (el) { el.scrollIntoView({ block: "center" }); const f = el.querySelector("button, textarea, summary"); if (f) f.focus({ preventScroll: true }); }
  } }, label);
  switch (b.kind) {
  case "draft": return doit({ kind: "ready" }, "Marked ready for review.", "Mark ready");
  case "behind": return doit({ kind: "update-branch" }, "Branch updated from base.", "Update branch");
  case "conflicts": return null;
  case "checks-failing": {
    const runs = [...new Set((m.checks || []).filter((c) => failed(c) && c.runId).map((c) => c.runId))];
    return [runs.length > 0 && h("button.btn.small", { onclick: async (ev) => {
      ev.currentTarget.disabled = true;
      let ok = true;
      for (const run of runs) ok = (await act(key, { kind: "rerun", run })) && ok;
      if (ok) { toast("Re-running the failed jobs."); refresh(true); } else ev.currentTarget.disabled = false;
    } }, "Re-run failed jobs")];
  }
  case "changes-requested":
  case "unresolved-threads": {
    return b.onYou && jump(["[data-on-you]", "div[id^=thread-]"], "Go to the thread");
  }
  case "review-required": return jump("[aria-label='Reviewers to ask']", "Ask for review");
  default: return null;
  }
}

const RUN_STAMP = { running: ["Working", ".open"], done: ["Done", ""], failed: ["Failed", ".red"] };

// noteText keeps what the user is writing for the agent across redraws, by
// pull request.
const noteText = {};

// patchView draws what a run changed the way a review draws code, one file
// at a time.
function patchView(text) {
  if (!text) return null;
  const files = parsePatch(text);
  if (!files.length) return h("pre.code", text);
  return h("div.block.patch-scroll", { class: "gap-u" }, files.map((f) => diffBlock(f)));
}

// handForm is the note box and the button that hands the pull request to
// the user's agent.
function handForm(S, m, key, again) {
  const note = h("textarea.field", { id: "hand-note", rows: 3, "data-kept": "", value: noteText[key] || "",
    "aria-label": "Note for your agent",
    placeholder: "What should it do? Leave it empty and it works on the threads waiting on you and the failing checks.",
    oninput: (e) => { noteText[key] = e.target.value; } });
  const send = async (ev) => {
    const btn = ev.currentTarget;
    btn.disabled = true;
    try {
      await post("/api/hand", { key, note: note.value });
      delete noteText[key];
      toast("Your agent is on it.");
      refresh(true);
    } catch (e) { toast(e.message); btn.disabled = false; }
  };
  const noAgent = !S.st.agent.command;
  return h("div.block", { class: "gap-u" },
    note,
    h("div.row", { class: "mid gap-u" },
      h("button.btn" + (again ? "" : ".red"), { disabled: noAgent || null, title: noAgent ? "Pick an agent in Settings first." : null, onclick: send },
        again ? "Hand it over again" : "Hand to agent"),
      h("span.small.muted", "It commits on your branch in its own checkout. Docket pushes its commits on top when it finishes, never with force.")));
}

// agentBlock is the user's agent on this pull request: the hand-off, the run
// under way, or what the last run did.
function agentBlock(S) {
  const m = S.mine, p = m.pr, key = p.owner + "/" + p.repo + "#" + p.number, r = m.run;
  const head = h("div.row", { class: "spread base" }, h("h2.h2", "Your agent"),
    r && h("span.stamp" + (RUN_STAMP[r.status] || ["", ""])[1], (RUN_STAMP[r.status] || [r.status])[0]));
  if (!r) {
    return h("div.block", head,
      h("p", "Hand it to your agent with a note, and it works on the branch: what you ask, the threads waiting on you, the failing checks. It runs once, and nothing starts it but you."),
      handForm(S, m, key, false));
  }
  const by = `${r.agent || "Your agent"}${r.model && r.model !== r.agent ? ` on ${r.model}` : ""}`;
  const commits = r.commits || [];
  return h("div.block", head,
    h("p.small.muted", `${by}, started ${ago(r.at)}`, r.trigger ? ": " : ".", r.trigger && h("span", r.note ? `\u201c${r.trigger}\u201d` : r.trigger)),
    r.status === "running" && h("div.banner", h("span.live"), h("b", "Working: "), h("span", { "data-activity": key }, r.activity || "Starting")),
    r.status === "failed" && h("div.banner.red", h("b", "The run failed: "), r.error),
    r.status === "done" && r.error && h("div.banner", r.error),
    r.summary && h("p.lede", prose(r.summary)),
    commits.length > 0 && h("div", { class: "mt" },
      h("div.label", r.pushed ? `Pushed ${ago(r.ended)} · ${plural(commits.length, "commit")}` : `Not pushed · ${plural(commits.length, "commit")}`),
      h("ul.small", commits.map((c) => h("li", h("span.mono", c.sha.slice(0, 7)), " ", c.subject)))),
    r.patch && h("details", { class: "mt" }, h("summary.small", "Show what it changed"), patchView(r.patch)),
    r.status === "done" && !commits.length && !r.error && h("p.small", "It committed nothing."),
    r.status !== "running" && h("div", { class: "mt-l" }, handForm(S, m, key, true)));
}

export function renderMine(S) {
  const m = S.mine, p = m.pr, key = p.owner + "/" + p.repo + "#" + p.number;
  const [lane, laneCls] = LANE_STAMP[m.lane] || [m.lane, ""];
  // The same strip that heads a review.
  const top = h("header.pr-top",
    h("a.brand", { href: "#/", title: "Back to your inbox" }, "Docket"),
    h("a.back", { href: "#/" }, "\u2190 Inbox"),
    h("span.ref.narrow-hide", `${p.owner}/${p.repo} #${p.number}`),
    h("span.grow"),
    h("a.top-link", { href: p.url || "#", target: "_blank", rel: "noreferrer", onclick: openExternal }, "On GitHub"));
  const blockers = (m.blockers || []).length
    ? h("div.scroll-x", h("table.reg", h("tbody", m.blockers.map((b) => h("tr",
      h("td", { class: b.onYou ? "text-red" : "text-2" }, b.text),
      h("td.r", h("div.row", { class: "end gap-u" }, blockerMoves(S, m, key, b))))))))
    : h("p", "Nothing blocks it. It can merge now.");
  return [top, h("div.sheet.heavy.own",
    h("div.runheads", { "aria-hidden": "true" }, h("span", `${p.owner}/${p.repo} #${p.number}`), h("span", "Your pull request")),
    h("div.body",
      h("div.cols",
        h("div.main",
          h("div.block", { class: "gap-u" },
            h("div.kick", "Your pull request", h("span.stamp" + laneCls, lane), p.draft && h("span.stamp.faint", "Draft")),
            h("h1.pg-title", p.title),
            h("div.small.mono.muted", `${p.headRef} \u2192 ${p.baseRef} \u00b7 head ${(p.headSha || "").slice(0, 7)} \u00b7 checked ${ago(m.fetchedAt)}`)),
          h("div.block.rule-top", h("h2.h2", "What stands in the way"), blockers),
          h("div.block.rule-top", agentBlock(S)),
          h("div.block.rule-top", h("h2.h2", "Checks"), checks(m)),
          h("div.block.rule-top", renderConversation(key, m.conversation, S.st.queue.viewer, p.author, () => refresh(true)))),
        h("div.side.wide", { class: "sticky" }, controls(S, m)))))];
}

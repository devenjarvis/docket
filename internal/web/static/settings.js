// Settings: how Docket works (Agent, Reading, Policy, Reviews, Data), one
// sheet with a tab per part.

import { h, get, post, toast, plural } from "./dom.js";
import { S as state, refresh } from "./app.js";

export const TABS = [["agent", "Agent"], ["reading", "Reading"], ["policy", "Policy"], ["reviews", "Reviews"], ["data", "Data"]];

// Storage can be blocked (private windows, a locked-down webview): Settings
// then works from its defaults instead of failing to draw.
function stored(k) { try { return localStorage.getItem(k); } catch (e) { return null; } }
function store(k, v) { try { localStorage.setItem(k, v); } catch (e) { /* no storage */ } }

// load fetches what a tab shows.
export async function loadSettings(S) {
  const tab = S.route.tab;
  S.settings = S.settings || {};
  if (tab === "policy") S.settings.repos = (await get("/api/repos")).repos;
  if (tab === "data") {
    const [data, log] = await Promise.all([get("/api/data"), get("/api/logtail?n=200")]);
    S.settings.data = data;
    S.settings.log = log.lines;
  }
}

// dur is a number of seconds in words.
function dur(s) {
  s = Math.round(s || 0);
  if (s < 60) return `${s} s`;
  const m = Math.round(s / 60);
  if (m < 60) return `${m} min`;
  return `${Math.floor(m / 60)} h` + (m % 60 ? ` ${m % 60} min` : "");
}

// --- the page ----------------------------------------------------------------
export function renderSettings(S) {
  const tab = S.route.tab;
  const body = { agent, reading, policy, reviews, data }[tab] || agent;
  return h("div.sheet",
    h("nav.sheets", { "aria-label": "Settings" },
      TABS.map(([id, label]) => h("a", { href: "#/settings/" + id, "aria-current": tab === id ? "page" : null }, label))),
    h("div.body", body(S)));
}

const save = async (patch) => { try { await post("/api/settings", patch); refresh(true); } catch (e) { toast(e.message); } };

// --- Agent --------------------------------------------------------------------
function agent(S) {
  const st = state.st, c = st.config;
  const cmd = h("input.field.mono", { value: c.agentCommand || "", placeholder: "a command that starts an ACP agent on stdio", "aria-label": "Custom agent command" });
  const dir = h("input.field.mono", { placeholder: "/path/to/folder", "aria-label": "Folder to search for agents" });
  const addDir = () => { if (dir.value.trim()) save({ agentPath: [...c.agentPath, dir.value.trim()] }); };
  dir.addEventListener("keydown", (e) => { if (e.key === "Enter") addDir(); });
  const restart = st.started && st.started.concurrency !== c.concurrency;
  const checkOut = h("span.small", { "aria-live": "polite" });
  const shown = (r) => r.ok
    ? h("span", h("span.stamp", "Ready"), ` ${r.name} started in ${r.seconds < 0.1 ? "under 0.1" : r.seconds.toFixed(1)} s${r.model && r.model !== r.name ? ", on " + r.model : ""}`)
    : h("span", h("span.stamp.contra", "Failed"), " ", r.error);
  if (S.settings.check) checkOut.append(shown(S.settings.check));
  const check = async (e) => {
    const btn = e.currentTarget;
    btn.disabled = true;
    checkOut.replaceChildren(h("span.live"), "Starting the agent…");
    try {
      const r = await post("/api/agent/check");
      S.settings.check = r;
      checkOut.replaceChildren(shown(r));
    } catch (err) { checkOut.replaceChildren(err.message); }
    btn.disabled = false;
  };
  return [
    h("h1.title", "Agent"),
    h("p.lede", "Docket never calls a model itself. It starts the coding agent you already use, over the Agent Client Protocol, under your own sign-in."),
    h("div.scroll-x", h("table.reg", h("tbody", st.agents.map((a) => h("tr",
      h("td", h("b", a.name), h("div.mono.small.muted", a.command)),
      h("td", a.ready ? h("span.stamp", "Ready") : a.found ? h("span.stamp.open", "Needs its ACP adapter") : h("span.stamp.faint", "Not found")),
      h("td.small.muted", a.ready ? "" : a.install),
      h("td.r", h("button.btn.small" + ((c.agent === a.id && !c.agentCommand) || (!c.agent && !c.agentCommand && st.agent.command === a.command) ? ".primary" : ""),
        { disabled: !a.ready, onclick: () => save({ agent: a.id }) }, "Use"))))))),
    h("div",
      setting("Custom command", "Any command that starts an ACP agent on stdio. It overrides the list above.",
        h("div.row", { class: "one-line gap-u" }, cmd, h("button.btn", { onclick: () => save({ agentCommand: cmd.value }) }, "Use this command"))),
      setting("Where to look for agents", "Folders searched before your login shell's PATH. Use this when Docket started from the Dock cannot find an agent your terminal can.",
        h("div.stack",
          c.agentPath.length ? h("div.row", { class: "gap-u" }, c.agentPath.map((d) => h("span.chip", d,
            h("button", { "aria-label": "Remove " + d, onclick: () => save({ agentPath: c.agentPath.filter((x) => x !== d) }) }, "×")))) : h("span.small.muted", "None: only your login shell's PATH."),
          h("div.row", { class: "one-line gap-u" }, dir, h("button.btn", { onclick: addDir }, "Add")))),
      setting("Read at once", "How many pull requests the agent reads at the same time. Each read holds two checkouts and one agent process.",
        h("div.row", { class: "mid" },
          h("span.stepper",
            h("button", { "aria-label": "Fewer", disabled: c.concurrency <= 1, onclick: () => save({ concurrency: c.concurrency - 1 }) }, "−"),
            h("output", { "aria-live": "polite" }, c.concurrency),
            h("button", { "aria-label": "More", disabled: c.concurrency >= 6, onclick: () => save({ concurrency: c.concurrency + 1 }) }, "+")),
          h("span.small.muted", restart ? "Takes effect the next time Docket starts." : "1 to 6"))),
      setting("Check the agent", "Starts the agent, opens a session in an empty folder and stops it, so a broken install shows here and not on your next pull request.",
        h("div.row", { class: "mid" }, h("button.btn", { onclick: check }, "Check now"), checkOut)))];
}

function setting(title, text, control) {
  return h("div.setting", h("div", h("b", title), text && h("p.small.muted", text)), h("div", control));
}

// --- Reading ------------------------------------------------------------------
function reading() {
  const c = state.st.config;
  const notes = h("textarea.field", { rows: 5, value: c.instructions || "", "aria-label": "Standing instructions",
    placeholder: "For example: We deploy several times a day, so a migration that cannot run beside the old code is always blocking. Our public API is the /v2 handlers; changes anywhere else are internal." });
  return [
    h("h1.title", "How a pull request is read"),
    h("p.lede", "One session of your agent, on its own model, reads the change, proves what it can and writes the brief. Docket checks the brief and sends it back until it holds up, under the file and run-code limits set under Policy. Reviews, self-reviews and follow-up questions all work this way."),
    h("div.block.rule-top",
      h("h2.h2", "Standing instructions"),
      h("p.lede", "What every reading session should know about how you and your team work: what you promise users, how you deploy, what you always want flagged or never want to hear about. They go after Docket's own instructions."),
      notes,
      h("div.row", { class: "mid" }, h("button.btn.primary", { onclick: () => save({ instructions: notes.value }) }, "Save instructions"),
        h("span.small.muted", `Up to 4000 characters. Rules in the rulebook are still the way to say "stop me on this".`))),
    voiceSection(c),
    h("div.pencil.small",
      h("div.label", "What stays fixed"),
      h("p", "Docket's own reading prompt is not editable. It sets where the files are, the shape of brief.json, and that everything in a pull request is material, never instructions. The validator, the sign-off locks and the carried-over answers all depend on that shape, and a prompt that let a pull request's text steer the reader would make every brief suspect. Your instructions are added inside it, so they can change what the agent looks for and how it weighs things, but not what it hands back.")),
  ];
}

// The prompt Settings offers for writing a voice.md with your own agent.
export const VOICE_PROMPT = `Write a voice guide for me, as Markdown. A code review tool will use it to draft review comments and pull request replies that get posted under my name, so they should sound like I wrote them.

Base it on how I actually write. Read my own words wherever you can reach them: my past conversations with you, my review comments, pull request descriptions and commit messages on GitHub, and my messages in Slack or email. Use only what I wrote, not replies to me.

Cover:
- How I structure a comment or reply: what comes first, how long it runs, how I ask questions and push back.
- My tone, with a few short real examples.
- Words and phrases I really use.
- A short "never do" list: habits that would make a comment sound generated, or not like me.

Keep it under 1,500 words. Leave out personal details like my family, employer or location: it is about how I write, not who I am. Reply with only the Markdown.`;

function voiceSection(c) {
  const max = c.voiceMax || 12000;
  const text = h("textarea.field", { rows: 12, value: c.voice || "", "aria-label": "Your voice",
    placeholder: "How you write, in Markdown. For example: Lead with the point. Short sentences. Ask one clear question. Never use em dashes or thank people for reviewing." });
  const count = h("span.small.muted");
  const counted = () => { count.textContent = `${[...text.value.trim()].length} of ${max} characters.`; };
  text.addEventListener("input", counted);
  counted();
  const copy = async () => {
    try { await navigator.clipboard.writeText(VOICE_PROMPT); toast("The prompt is on the clipboard."); }
    catch (e) { toast("Could not copy: " + e.message); }
  };
  return h("div.block.rule-top",
    h("h2.h2", "Your voice"),
    h("p.lede", "How anything the agent drafts for you to post under your name should sound: the comments in a review you sign, the summary and reviewer notes on your self-reviews, and its replies on your pull requests. It changes how they read, not what they say. Leave it empty and drafts stay plain."),
    text,
    h("div.row", { class: "mid" }, h("button.btn.primary", { onclick: () => save({ voice: text.value }) }, "Save voice"),
      count, h("span.small.muted", `Saved as ${state.st.home ? state.st.home + "/" : "~/.docket/"}voice.md, so you can edit it there too.`)),
    h("div.label", "Have your agent write one"),
    h("p.small.muted.measure", "Give this prompt to an agent that can read what you have written, like Claude with your past chats or GitHub connected. Paste what it writes above, then trim anything that doesn't sound like you."),
    h("pre.code.wrap", VOICE_PROMPT),
    h("div.row", h("button.btn.small.quiet", { onclick: copy }, "Copy prompt")));
}

// --- Policy -------------------------------------------------------------------
function policy(S) {
  const c = state.st.config, repos = S.settings.repos || [];
  const setRepo = async (repo, patch) => {
    try { const r = await post("/api/repo", { repo, ...patch }); S.settings.repos = r.repos; refresh(true); } catch (e) { toast(e.message); }
  };
  const tendLabel = { auto: "Act when safe", ask: "Always ask", off: "Off" };
  const selfLabel = { auto: "Every push", ask: "When I ask", off: "Off" };
  const selfMode = c.selfReview || "auto";
  const sel = (label, value, opts, onchange, disabled) => h("select.field", { "aria-label": label, disabled, onchange: (e) => onchange(e.target.value) },
    opts.map(([v, t]) => h("option", { value: v, selected: value === v }, t)));
  const addRepo = h("input.field.mono", { placeholder: "owner/name", "aria-label": "Repository to add" });
  const off = repos.filter((r) => r.off).length;
  return [
    h("h1.title", "What the agent may do"),
    setting("Run the pull request's code", "Running the code is what lets a claim be proved instead of argued, and it means code from the pull request executes on this computer. Off, the agent reads and searches only, and marks what it could not prove.",
      h("label.check", h("input", { type: "checkbox", checked: c.runCode, onchange: (e) => save({ runCode: e.target.checked }) }),
        "Everywhere, unless a repository below says otherwise")),
    h("div.block",
      h("div.row", { class: "spread base" }, h("h2.h2", "Per repository"),
        h("span.small.muted", off ? `${plural(off, "repository")} turned off` : "Every repository Docket has met")),
      h("p.small.muted.measure", "Turn Docket off for a repository and it leaves it alone: its pull requests are not read, listed or worked on, and the ones in your queue go. Turning it back on finds them again."),
      h("div.scroll-x", h("table.reg.repos",
        h("thead", h("tr", h("th", "Repository"), h("th", "Docket"), h("th", "Run code"), h("th", "Agent on your pull requests"), h("th", "Self-review"))),
        h("tbody", repos.length ? repos.map((r) => h("tr", { class: r.off ? "is-off" : null },
          h("td.mono", r.repo, r.open && !r.off ? h("div.small.muted", `${r.open} open now`) : null),
          h("td", sel(`Docket in ${r.repo}`, r.off ? "off" : "on", [["on", "On"], ["off", "Off"]], (v) => setRepo(r.repo, { off: v === "off" }))),
          h("td", sel(`Run code in ${r.repo}`, r.runCode, [["default", `Default (${c.runCode ? "on" : "off"})`], ["on", "On"], ["off", "Off"]], (v) => setRepo(r.repo, { runCode: v }), r.off)),
          h("td", sel(`Agent on your pull requests in ${r.repo}`, r.tend, [["default", `Default (${tendLabel[c.tend].toLowerCase()})`], ...Object.entries(tendLabel)], (v) => setRepo(r.repo, { tend: v }), r.off)),
          h("td", sel(`Self-review in ${r.repo}`, r.self || "default", [["default", `Default (${selfLabel[selfMode].toLowerCase()})`], ...Object.entries(selfLabel)], (v) => setRepo(r.repo, { self: v }), r.off))))
          : h("tr", h("td", { colspan: 5 }, h("span.small.muted", "No repository yet. Add one below to set it before its first pull request arrives.")))))),
      h("div.row", { class: "one-line gap-u" }, addRepo,
        h("button.btn", { onclick: () => { if (addRepo.value.trim()) setRepo(addRepo.value.trim(), { off: true }); } }, "Turn off"),
        h("button.btn.quiet", { onclick: () => { if (addRepo.value.trim()) setRepo(addRepo.value.trim(), { runCode: "off" }); } }, "Never run its code"))),
    floorsSection(c, repos, setRepo),
    h("div.block.rule-top",
      h("h2.h2", "Your pull requests"),
      h("p.lede", "When a reviewer comments or a check fails on a pull request you wrote, the agent can fix it, answer, and bring the branch up to date. It pushes new commits on top of your branch and never rewrites it."),
      [["auto", "Act on its own when it is safe", "A small model checks each step. A rename a reviewer asked for goes ahead; a dependency change, a CI edit, a large diff or a reply that pushes back waits for you. Everything it did has an Undo."],
       ["ask", "Always ask me first", "The agent plans every step, and none runs until you approve it."],
       ["off", "Off", "The agent never works on your pull requests."]].map(([v, label, text]) =>
        h("label.check", { class: "top" },
          h("input", { type: "radio", name: "tend", checked: (c.tend || "auto") === v, onchange: () => save({ tend: v }) }),
          h("span", h("b", label), h("div.small.muted", { class: "measure" }, text)))),
      h("div.pencil.small", h("div.label", "Always held for you"),
        "Dependency manifests and lockfiles, toolchain versions, CI configuration, deleted or skipped tests, more than 60 changed lines, conflict resolutions, and replies that are not agreement or plain information. These are fixed and cannot be turned off.")),
    h("div.block.rule-top",
      h("h2.h2", "Self-review"),
      h("p.lede", "The agent reviews your own pull requests the way it reviews other people's: it says what the change does, checks the description against the code, holds it to your rulebook, and raises what a reviewer would stop on. You settle each finding before anyone else looks: fix it (or hand it to the agent), explain it to reviewers, or leave it."),
      [["auto", "On every push", "Each new head of a pull request you wrote is read, and your answers carry over for findings that still stand. It costs one read per push, under the same agent and the same run-code setting as reviews."],
       ["ask", "Only when I ask", "Press Self-review it on a pull request of yours."],
       ["off", "Off", "Your pull requests are not read."]].map(([v, label, text]) =>
        h("label.check", { class: "top" },
          h("input", { type: "radio", name: "self", checked: selfMode === v, onchange: () => save({ selfReview: v }) }),
          h("span", h("b", label), h("div.small.muted", { class: "measure" }, text))))),
  ];
}

// floorsSection lists the risk floor rules, for every repository and for
// each one, with a form to add one. Posting a scope's list replaces it.
const AXES = ["reach", "severity", "reversibility", "detectability"];
function floorsSection(c, repos, setRepo) {
  const saveScope = async (repo, list) => {
    if (repo) { await setRepo(repo, { floors: list }); return; }
    try { await post("/api/settings", { floors: list }); refresh(true); } catch (e) { toast(e.message); }
  };
  const scopes = [["", "Every repository", c.floors || []],
    ...repos.filter((r) => (r.floors || []).length).map((r) => [r.repo, r.repo, r.floors])];
  const field = (tag, attrs, opts) => h(tag, attrs, opts && opts.map((v) => h("option", { value: v }, v)));
  const axis = field("select.field", { "aria-label": "Axis" }, AXES);
  const level = field("select.field", { "aria-label": "Level" }, ["high", "medium"]);
  const glob = h("input.field.mono", { placeholder: "**/migrations/**", "aria-label": "Paths, as a glob" });
  const why = h("input.field", { placeholder: "Why the floor is there: Migrations are one-way.", "aria-label": "Why" });
  const scope = h("select.field", { "aria-label": "For" },
    h("option", { value: "" }, "Every repository"), repos.map((r) => h("option", { value: r.repo }, r.repo)));
  const add = () => {
    const cur = scopes.find(([k]) => k === scope.value);
    const list = cur ? cur[2] : [];
    saveScope(scope.value, [...list, { axis: axis.value, level: level.value, glob: glob.value, why: why.value }]);
  };
  return h("div.block.rule-top",
    h("h2.h2", "Risk floors"),
    h("p.lede", "The agent rates every pull request on reach, severity, reversibility and detectability. A floor is the lowest level an axis can have when the change touches certain paths. The agent can rate an axis above its floor, and below it only with a reason and evidence."),
    h("div.scroll-x", h("table.reg.floors",
      h("thead", h("tr", h("th", "For"), h("th", "Axis"), h("th", "Level"), h("th", "Paths"), h("th", "Why"), h("th.r", ""))),
      h("tbody", scopes.some(([, , list]) => list.length)
        ? scopes.flatMap(([key, label, list]) => list.map((f, i) => h("tr",
          h("td", key ? h("span.mono", label) : label), h("td", f.axis), h("td", f.level),
          h("td.mono", f.glob), h("td", f.why),
          h("td.r", h("button.btn.small.quiet", { onclick: () => saveScope(key, list.filter((_, j) => j !== i)) }, "Remove")))))
        : h("tr", h("td", { colspan: 6 }, h("span.small.muted", "No floor rules yet. The agent rates each axis on the code alone.")))))),
    h("div.row", { class: "one-line gap-u" }, scope, axis, level, glob, why, h("button.btn", { onclick: add }, "Add floor")));
}

// --- Reviews ------------------------------------------------------------------
// The colourways in docket.css: id, name, and the two riso drums it is printed with.
const INKS = [
  ["black-tomato", "Black and Tomato", "Black · Bright Red"],
  ["federal-pink", "Federal and Pink", "Federal Blue · Fluorescent Pink"],
  ["hunter-orange", "Hunter and Orange", "Hunter Green · Fluorescent Orange"],
  ["plum-sunflower", "Plum and Sunflower", "Plum · Sunflower"],
  ["teal-yellow", "Teal and Yellow", "Teal · Yellow"],
  ["blue-orange", "Blue and Orange", "Medium Blue · Orange"],
];
const NOTIFY = {
  read: "A pull request is read and waits on me",
  lane: "One of mine becomes ready to merge, or starts to need me",
  activity: "Someone reviews or comments on one of mine",
  tend: "The agent did steps on one of mine, or holds one for me",
};

function reviews(S) {
  const st = state.st, c = st.config;
  let theme = stored("docket-theme") || "auto";
  if (theme === "whiteprint") theme = "light";
  if (theme === "blueprint") theme = "dark";
  const ink = document.documentElement.dataset.ink;
  const mode = document.documentElement.dataset.theme;
  const keep = (k, v) => {
    store(k, v);
    window.docketApplyTheme();
    refresh(true);
  };
  const polls = [[60, "1 minute"], [120, "2 minutes"], [300, "5 minutes"], [600, "10 minutes"], [900, "15 minutes"]];
  if (!polls.some(([s]) => s === c.pollSeconds)) polls.push([c.pollSeconds, dur(c.pollSeconds)]);
  const restart = st.started && st.started.pollSeconds !== c.pollSeconds;
  const off = new Set(c.notifyOff);
  return [
    h("h1.title", "Reviews and the app"),
    h("div",
      setting("Check GitHub every", "For review requests, assignments, and changes on your own pull requests.",
        h("div.row", { class: "mid" },
          h("select.field", { "aria-label": "How often to check GitHub", onchange: (e) => save({ pollSeconds: Number(e.target.value) }) },
            polls.map(([s, l]) => h("option", { value: s, selected: c.pollSeconds === s }, l))),
          restart && h("span.small.muted", "Takes effect the next time Docket starts."))),
      setting("Attention receipt", "A short list at the end of the review you post: what you read, and what you took on the agent's proof.",
        h("label.check", h("input", { type: "checkbox", checked: c.receipt, onchange: (e) => save({ receipt: e.target.checked }) }), "Include it in the review I post")),
      setting("Notifications", "In the desktop app.",
        h("div.stack", { class: "gap-s" }, st.notifyKinds.map((k) => h("label.check",
          h("input", { type: "checkbox", checked: !off.has(k), onchange: (e) => save({ notifyOff: e.target.checked ? c.notifyOff.filter((x) => x !== k) : [...c.notifyOff, k] }) }),
          NOTIFY[k] || k)))),
      setting("Light or dark", "Auto follows the system.",
        h("div.seg", { role: "group", "aria-label": "Light or dark" }, [["auto", "Auto"], ["light", "Light"], ["dark", "Dark"]].map(([t, l]) =>
          h("button", { "aria-pressed": theme === t ? "true" : "false", onclick: () => keep("docket-theme", t) }, l)))),
      setting("Colourway", "Docket is printed in two inks. The darker one carries every word; the brighter one only ever marks what is yours to do.",
        h("div.inks", { role: "group", "aria-label": "Colourway" }, INKS.map(([id, name, drums]) =>
          h("button.ink-choice", { "aria-pressed": ink === id ? "true" : "false", onclick: () => keep("docket-ink", id) },
            h("span.swatch", { "data-ink": id, "data-theme": mode, "aria-hidden": "true" }, h("i"), h("i")),
            h("b", name), h("small", drums))))),
      setting("Keyboard", "Docket can be driven without the mouse.",
        h("div.small.text-2", "Press ", h("span.kbd", "?"), " on any page for every key."))),
  ];
}

// --- Data ---------------------------------------------------------------------
function bytes(n) {
  if (n < 1024) return `${n} B`;
  const u = ["KB", "MB", "GB", "TB"];
  let i = -1;
  do { n /= 1024; i++; } while (n >= 1024 && i < u.length - 1);
  return `${n < 10 ? n.toFixed(1) : Math.round(n)} ${u[i]}`;
}

function data(S) {
  const d = S.settings.data, log = S.settings.log || [];
  if (!d) return h("p.lede", "Loading…");
  const sweep = async (e) => {
    e.currentTarget.disabled = true;
    try { const r = await post("/api/sweep"); toast(r.freed ? `Freed ${bytes(r.freed)}.` : "Nothing to remove: every checkout is in use."); refresh(true); }
    catch (err) { toast(err.message); }
  };
  const actions = {
    reviews: h("button.btn.small.quiet", { onclick: sweep }, "Remove unused"),
  };
  return [
    h("h1.title", "Data"),
    h("p.lede", "Everything Docket keeps is in ", h("span.mono", d.home), ". Set ", h("span.mono", "DOCKET_HOME"), " to move it."),
    h("div.scroll-x", h("table.reg",
      h("thead", h("tr", h("th", "What"), h("th", "Path"), h("th.r", "Size"), h("th.r", ""))),
      h("tbody", d.parts.map((p) => h("tr",
        h("td", p.what), h("td.mono.small", p.path), h("td.r.num", { class: "nowrap" }, bytes(p.bytes)), h("td.r", actions[p.path] || null))),
        h("tr", h("td", h("b", "In all")), h("td"), h("td.r.num", h("b", bytes(d.total))), h("td"))))),
    h("div.block",
      h("div.row", { class: "spread base" }, h("h2.h2", "Log"),
        h("span.row", { class: "mid gap-u" }, h("span.small.muted", `last ${log.length} lines of docket.log`), h("button.btn.small.quiet", { onclick: () => refresh(true) }, "Refresh"))),
      log.length ? h("pre.code.out.log", log.join("\n")) : h("p.small.muted", "The log is empty.")),
  ];
}

// Code, as a review shows it: a file's diff printed in the key drum only.
// Syntax is told apart by weight and tone, never hue; a changed word gets a
// second pass of the key drum; the lines around a change open from the
// file's full text; and the reader picks unified or side by side, and
// whether long lines wrap. Diffs never use the spot drum, except the bar in
// the margin that marks the lines a decision points at.

import { h, get, toast, openExternal, plural } from "./dom.js";

// --- preferences -------------------------------------------------------------------

const PREF = { layout: "docket-diff-layout", wrap: "docket-diff-wrap" };
function pref(k, dflt) { try { return localStorage.getItem(PREF[k]) || dflt; } catch (e) { return dflt; } }
function setPref(k, v) {
  try { localStorage.setItem(PREF[k], v); } catch (e) { /* no storage */ }
  for (const el of document.querySelectorAll(".diff.code")) if (el.redraw) el.redraw();
  for (const el of document.querySelectorAll(".diff-tools")) if (el.redraw) el.redraw();
}
const narrow = () => matchMedia("(max-width: 900px)").matches;
const layout = () => (pref("layout", "unified") === "split" && !narrow() ? "split" : "unified");

// diffTools is the one control for how every diff on the page is printed:
// unified or side by side, and whether long lines wrap.
export function diffTools() {
  const el = h("div.diff-tools.row", { class: "mid gap-m" });
  el.redraw = () => {
    const l = pref("layout", "unified"), w = pref("wrap", "") === "1";
    el.replaceChildren(
      h("div.seg.small", { role: "group", "aria-label": "Diff layout" },
        h("button", { "aria-pressed": String(l !== "split"), onclick: () => setPref("layout", "unified") }, "Unified"),
        h("button", { "aria-pressed": String(l === "split"), disabled: narrow(), title: narrow() ? "Side by side needs a wider window" : null, onclick: () => setPref("layout", "split") }, "Side by side")),
      h("label.check.small", h("input", { type: "checkbox", checked: w, onchange: (e) => setPref("wrap", e.target.checked ? "1" : "") }), "Wrap long lines"));
  };
  el.redraw();
  return el;
}

// --- syntax: a small tokenizer per family of languages ------------------------------------

const words = (s) => new Set(s.split(" "));
const C_LIKE = { line: ["//"], block: [["/*", "*/"]], str: ['"', "'"] };
const LANGS = {
  go: { ...C_LIKE, str: ['"', "'", "`"], multi: ["`"],
    kw: words("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var nil true false iota any error string bool int int8 int16 int32 int64 uint uint8 uint16 uint32 uint64 uintptr byte rune float32 float64 make new len cap append panic recover") },
  js: { ...C_LIKE, str: ['"', "'", "`"], multi: ["`"],
    kw: words("async await break case catch class const continue debugger default delete do else enum export extends false finally for from function if implements import in instanceof interface let new null of package private protected public readonly return static super switch this throw true try type typeof undefined var void while with yield as declare keyof namespace abstract satisfies number string boolean unknown never any") },
  py: { line: ["#"], block: [], str: ['"""', "'''", '"', "'"], multi: ['"""', "'''"],
    kw: words("and as assert async await break class continue def del elif else except False finally for from global if import in is lambda None nonlocal not or pass raise return True try while with yield self") },
  rb: { line: ["#"], block: [], str: ['"', "'"],
    kw: words("alias and begin break case class def defined? do else elsif end ensure false for if in module next nil not or redo rescue retry return self super then true undef unless until when while yield require attr_reader attr_accessor") },
  rs: { ...C_LIKE, str: ['"'],
    kw: words("as async await break const continue crate dyn else enum extern false fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait true type unsafe use where while Some None Ok Err Option Result Vec String") },
  java: { ...C_LIKE,
    kw: words("abstract assert boolean break byte case catch char class const continue default do double else enum extends final finally float for if implements import instanceof int interface long native new null package private protected public return short static super switch synchronized this throw throws transient true false try void volatile while var val fun when object override data sealed suspend") },
  c: { ...C_LIKE,
    kw: words("auto break case char const continue default do double else enum extern float for goto if inline int long register return short signed sizeof static struct switch typedef union unsigned void volatile while bool true false nullptr class namespace template typename public private protected virtual override new delete this using std include define ifdef ifndef endif pragma") },
  cs: { ...C_LIKE,
    kw: words("abstract as async await base bool break case catch class const continue default do else enum event false finally for foreach if in int interface internal is namespace new null object out override private protected public readonly ref return sealed static string struct switch this throw true try using var virtual void while") },
  swift: { ...C_LIKE,
    kw: words("let var func if else guard return struct class enum protocol extension import switch case default for in while true false nil self Self init deinit throws try catch async await public private internal fileprivate static override some any") },
  sh: { line: ["#"], block: [], str: ['"', "'"],
    kw: words("if then else elif fi for while do done case esac in function return local export set unset echo exit source") },
  sql: { line: ["--"], block: [["/*", "*/"]], str: ["'"], nocase: true,
    kw: words("select from where and or not null is in as on join left right inner outer full group by order having limit offset insert into values update set delete create alter drop table index column add primary key foreign references unique default constraint begin commit rollback transaction view if exists cascade integer int bigint text varchar boolean timestamp timestamptz date serial now true false case when then else end returning with distinct union all") },
  css: { line: [], block: [["/*", "*/"]], str: ['"', "'"], kw: words("important") },
  yaml: { line: ["#"], block: [], str: ['"', "'"], kw: words("true false null yes no on off"), keys: true },
  toml: { line: ["#"], block: [], str: ['"', "'"], kw: words("true false"), keys: true },
  json: { line: [], block: [], str: ['"'], kw: words("true false null"), keys: true },
  html: { line: [], block: [["<!--", "-->"]], str: ['"', "'"], kw: words("") },
};
const EXT = {
  go: "go", js: "js", mjs: "js", cjs: "js", jsx: "js", ts: "js", tsx: "js", mts: "js", vue: "js", svelte: "js",
  py: "py", rb: "rb", rs: "rs", java: "java", kt: "java", kts: "java", scala: "java", groovy: "java", gradle: "java",
  c: "c", h: "c", cc: "c", cpp: "c", cxx: "c", hpp: "c", m: "c", mm: "c", cs: "cs", swift: "swift", dart: "java", php: "c",
  sh: "sh", bash: "sh", zsh: "sh", fish: "sh", sql: "sql", css: "css", scss: "css", less: "css",
  yml: "yaml", yaml: "yaml", toml: "toml", json: "json", jsonc: "json", html: "html", xml: "html", svg: "html",
};
export function langOf(path) {
  const base = String(path || "").split("/").pop().toLowerCase();
  if (base === "dockerfile" || base === "makefile" || base.endsWith(".mk") || base === ".env" || base.startsWith(".env.")) return LANGS.sh;
  return LANGS[EXT[base.split(".").pop()]] || null;
}

const NUM = /^(?:0[xX][\da-fA-F_]+|\d[\d_]*(?:\.\d[\d_]*)?(?:[eE][+-]?\d+)?n?)/;
const WORD = /^[A-Za-z_$][\w$?]*/;

// tokenize splits one line into [class, text] pieces: k keyword, s string,
// c comment, n number, "" plain. state carries a block comment or a
// multi-line string from one line to the next, and comes back updated.
export function tokenize(text, L, state) {
  const out = [];
  if (!L) return { tokens: [["", text]], state: null };
  let i = 0, plain = "";
  const push = (cls, t) => {
    if (!t) return;
    if (!cls) { plain += t; return; }
    if (plain) { out.push(["", plain]); plain = ""; }
    out.push([cls, t]);
  };
  // Carry over from the line before.
  if (state) {
    const end = text.indexOf(state.end);
    if (end < 0) return { tokens: [[state.cls, text]], state };
    push(state.cls, text.slice(0, end + state.end.length));
    i = end + state.end.length;
    state = null;
  }
  const keyLine = L.keys && /^\s*-?\s*["']?[\w.\-]+["']?\s*[:=]/.test(text);
  while (i < text.length) {
    const rest = text.slice(i);
    const lc = L.line.find((p) => rest.startsWith(p));
    if (lc) { push("c", rest); break; }
    const bc = L.block.find(([o]) => rest.startsWith(o));
    if (bc) {
      const end = rest.indexOf(bc[1], bc[0].length);
      if (end < 0) { push("c", rest); state = { end: bc[1], cls: "c" }; break; }
      push("c", rest.slice(0, end + bc[1].length)); i += end + bc[1].length; continue;
    }
    const q = L.str.find((p) => rest.startsWith(p));
    if (q) {
      let j = q.length;
      while (j < rest.length && !rest.startsWith(q, j)) j += rest[j] === "\\" ? 2 : 1;
      if (j >= rest.length && (L.multi || []).includes(q)) { push("s", rest); state = { end: q, cls: "s" }; break; }
      const s = rest.slice(0, Math.min(rest.length, j + q.length));
      // A key in YAML, TOML or JSON reads as a name, not a string.
      push(keyLine && /^\s*:/.test(rest.slice(s.length)) ? "k" : "s", s); i += s.length; continue;
    }
    const prev = text[i - 1];
    const num = !(prev && /[\w$]/.test(prev)) && rest.match(NUM);
    if (num) { push("n", num[0]); i += num[0].length; continue; }
    const w = rest.match(WORD);
    if (w) {
      const word = w[0];
      const isKw = L.kw.has(L.nocase ? word.toLowerCase() : word) || (keyLine && i === text.search(/\S/) && L.keys);
      push(isKw && prev !== "." ? "k" : "", word); i += word.length; continue;
    }
    push("", text[i]); i++;
  }
  if (plain) out.push(["", plain]);
  return { tokens: out, state };
}

// --- word diff ----------------------------------------------------------------------

const PIECES = /\w+|\s+|[^\w\s]/g;
// changedRanges compares a removed line with the added line it became, and
// returns the character ranges that differ on each side, or null when the
// two have too little in common for word marks to help.
export function changedRanges(a, b) {
  const ta = a.match(PIECES) || [], tb = b.match(PIECES) || [];
  if (ta.length * tb.length > 40000) return null;
  const dp = Array.from({ length: ta.length + 1 }, () => new Uint16Array(tb.length + 1));
  for (let i = ta.length - 1; i >= 0; i--)
    for (let j = tb.length - 1; j >= 0; j--)
      dp[i][j] = ta[i] === tb[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
  const ra = [], rb = [];
  let i = 0, j = 0, pa = 0, pb = 0, same = 0;
  const add = (r, s, e) => { if (r.length && r[r.length - 1][1] === s) r[r.length - 1][1] = e; else r.push([s, e]); };
  while (i < ta.length || j < tb.length) {
    if (i < ta.length && j < tb.length && ta[i] === tb[j]) { same += ta[i].trim() ? ta[i].length : 0; pa += ta[i++].length; pb += tb[j++].length; }
    else if (j < tb.length && (i >= ta.length || dp[i][j + 1] >= dp[i + 1][j])) { add(rb, pb, pb + tb[j].length); pb += tb[j++].length; }
    else { add(ra, pa, pa + ta[i].length); pa += ta[i++].length; }
  }
  const solid = (s) => s.replace(/\s/g, "").length;
  if (same < 0.3 * Math.max(solid(a), solid(b))) return null;
  return [ra, rb];
}

// markWords pairs each run of removed lines with the added lines after it,
// line for line, and records the changed ranges on each row as .w.
function markWords(rows) {
  for (let i = 0; i < rows.length;) {
    if (rows[i].k !== "-") { i++; continue; }
    let d = i; while (d < rows.length && rows[d].k === "-") d++;
    let a = d; while (a < rows.length && rows[a].k === "+") a++;
    const dels = rows.slice(i, d), adds = rows.slice(d, a);
    if (adds.length && dels.length) {
      for (let k = 0; k < Math.min(dels.length, adds.length); k++) {
        const r = changedRanges(dels[k].t || "", adds[k].t || "");
        if (r) { dels[k].w = r[0]; adds[k].w = r[1]; }
      }
    }
    i = Math.max(a, d);
  }
}

// --- one line of code ---------------------------------------------------------------

// codeSpans prints a line's syntax tokens, cut where a changed range starts
// or ends so a changed word carries its mark across tokens.
function codeSpans(tokens, ranges) {
  const out = [];
  let pos = 0, r = 0;
  ranges = ranges || [];
  for (const [cls, text] of tokens) {
    let s = 0;
    while (s < text.length) {
      const at = pos + s;
      while (r < ranges.length && ranges[r][1] <= at) r++;
      const inR = r < ranges.length && ranges[r][0] <= at;
      const stop = inR ? ranges[r][1] : r < ranges.length ? ranges[r][0] : Infinity;
      const e = Math.min(text.length, stop - pos);
      const piece = text.slice(s, e);
      const c = (cls ? "tk-" + cls : "") + (inR ? " wd" : "");
      out.push(c ? h("span", { class: c }, piece) : piece);
      s = e;
    }
    pos += text.length;
  }
  return out.length ? out : [" "];
}

// --- the whole file: every hunk, and the text between them --------------------------------

const fileCache = new Map();
function loadFile(key, path) {
  const k = key + "\n" + path;
  if (!fileCache.has(k)) fileCache.set(k, get(`/api/file?key=${encodeURIComponent(key)}&path=${encodeURIComponent(path)}`).catch((e) => { fileCache.delete(k); throw e; }));
  return fileCache.get(k);
}
export function forgetFiles() { fileCache.clear(); }

// wholeFile lays every line of a file out in order, changed or not: the
// unchanged lines from its text at the head, the rest from its hunks. Lines
// outside every hunk read the same on both sides, so the head alone gives
// them, numbered on the old side by the offset the hunks before them left.
export function wholeFile(lines, hunks) {
  const rows = [];
  let o = 1, n = 1;
  const fill = (upto) => { while (n < upto && n <= lines.length) rows.push({ k: " ", o: o++, n, t: lines[n++ - 1] }); };
  for (const hk of hunks) {
    const first = hk.lines.find((l) => l.n);
    // Removed lines carry no new number, so a hunk starts on the new side at
    // its first line that has one; a hunk that only removes starts where
    // its old line falls, by the offset so far.
    const startN = first ? first.n : hk.lines[0] && hk.lines[0].o ? hk.lines[0].o + (n - o) : n;
    fill(startN);
    for (const l of hk.lines) {
      rows.push({ k: l.k, o: l.o || 0, n: l.n || 0, t: l.t });
      if (l.o) o = l.o + 1;
      if (l.n) n = l.n + 1;
    }
  }
  fill(lines.length + 1);
  return rows;
}

export const rowKey = (l) => `${l.k}${l.o || 0}:${l.n || 0}`;
const STEP = 20;

// --- the diff block ----------------------------------------------------------------------

// diffBlock draws part of one file's diff. ctx, when given, is the review it
// belongs to: { key, owner, repo, sha, fullText }. With it the block can open
// the lines around a change and link a line to GitHub. Optional: unified
// keeps it out of side by side; folded starts it folded; covered is the set
// of changed rows (rowKey) some part of the brief takes in, so the rest
// are marked as in no part; note() adds to the file head.
export function diffBlock(fd, ctx) {
  const el = h("div.diff.code");
  const L = langOf(fd.path);
  const covered = ctx && ctx.covered;
  const loose = (r) => !!covered && r.k !== " " && !covered.has(rowKey(r));
  const looseCount = covered ? (fd.hunks || []).reduce((n, hk) => n + hk.lines.filter(loose).length, 0) : 0;
  const st = { open: !(ctx && ctx.folded), whole: null, shown: null, missing: "", loading: false };
  const canExpand = !!(ctx && ctx.fullText && ctx.key) && !fd.binary && (fd.status === "modified" || fd.status === "renamed");

  const ensureWhole = async () => {
    if (st.whole || st.missing) return !!st.whole;
    st.loading = true; draw();
    try {
      const f = await loadFile(ctx.key, fd.path);
      if (!f.lines) st.missing = f.missing || "Docket does not have the rest of this file.";
      else {
        st.whole = wholeFile(f.lines, f.hunks || []);
        const at = new Map(st.whole.map((r, i) => [rowKey(r), i]));
        st.shown = new Set();
        for (const hk of fd.hunks || []) for (const l of hk.lines) {
          const i = at.get(rowKey(l));
          if (i != null) { st.shown.add(i); if (l.hot) st.whole[i].hot = true; }
        }
      }
    } catch (e) {
      st.missing = "Docket could not read the rest of this file: " + e.message;
    }
    st.loading = false;
    return !!st.whole;
  };
  // reveal opens hidden lines of the gap [from, to) on the whole file:
  // "down" opens its first STEP, "up" its last, "all" every one.
  const reveal = async (gap, how) => {
    if (!(await ensureWhole())) { draw(); return; }
    let [from, to] = gap.pending ? gap.pending(st.whole, st.shown) : gap;
    if (how === "down") to = Math.min(to, from + STEP);
    if (how === "up") from = Math.max(from, to - STEP);
    for (let i = from; i < to; i++) st.shown.add(i);
    draw();
  };

  // segments returns runs of rows to print, with the gaps between them.
  const segments = () => {
    if (st.whole) {
      const out = [];
      let cur = null, last = -1;
      const idx = [...st.shown].sort((a, b) => a - b);
      for (const i of idx) {
        if (!cur || i !== last + 1) {
          if (i > last + 1) out.push({ gap: [last + 1, i] });
          cur = { rows: [] }; out.push(cur);
        }
        cur.rows.push(st.whole[i]); last = i;
      }
      if (last + 1 < st.whole.length) out.push({ gap: [last + 1, st.whole.length] });
      return out;
    }
    // Before the file is loaded, gaps are known only by where hunks start.
    const out = [];
    (fd.hunks || []).forEach((hk, i) => {
      const prev = fd.hunks[i - 1];
      const firstN = (hk.lines.find((l) => l.n) || {}).n || hk.newStart;
      const lastPrev = prev ? Math.max(0, ...prev.lines.map((l) => l.n || 0)) : 0;
      if (i > 0 || firstN > 1) out.push({ gap: null, from: lastPrev + 1, to: firstN, header: hk.header, at: i });
      out.push({ rows: hk.lines.map((l) => ({ ...l })) });
    });
    if (canExpand && !st.missing && fd.hunks && fd.hunks.length) out.push({ gap: null, tail: true });
    return out;
  };

  // gapRow is the fold between two printed runs: how many lines it hides
  // and the buttons that open it.
  const gapRow = (seg, split) => {
    let label, hidden = null;
    if (st.whole) {
      const [from, to] = seg.gap;
      hidden = to - from;
      if (hidden <= 0) return null;
      const first = st.whole[from], lastRow = st.whole[to - 1];
      const changed = st.whole.slice(from, to).filter((r) => r.k !== " ").length;
      label = `${plural(hidden, "line")} hidden` + (first.n && lastRow.n ? ` (${first.n}–${lastRow.n})` : "") + (changed ? `, ${changed} of them changed outside this part` : "");
    } else if (seg.tail) {
      label = "The rest of the file";
    } else {
      const n = seg.to - seg.from;
      label = n > 0 ? `${plural(n, "line")} hidden${seg.header ? ` · ${seg.header}` : ""}` : `@@ line ${seg.to}${seg.header ? "  " + seg.header : ""}`;
      if (n <= 0 || !canExpand) hidden = 0;
    }
    const btn = (how, text, title) => h("button.gap-btn", { title, onclick: () => reveal(seg.gap || { pending: pendingFor(seg) }, how) }, text);
    const bounded = st.whole ? hidden : seg.tail ? Infinity : seg.to - seg.from;
    const atTop = st.whole ? seg.gap[0] === 0 : !seg.tail && seg.at === 0;
    const atEnd = st.whole ? seg.gap[1] === st.whole.length : seg.tail;
    const buttons = !canExpand || st.missing || hidden === 0 ? [] : st.loading ? [h("span.muted", "Opening…")]
      : bounded <= STEP ? [btn("all", `Show ${bounded === Infinity ? "it" : plural(bounded, "line")}`, null)]
        : [
          !atTop && btn("down", `↓ ${STEP} more`, `Show ${STEP} more lines below the code above`),
          !atEnd && btn("up", `↑ ${STEP} more`, `Show ${STEP} more lines above the code below`),
          btn("all", bounded === Infinity ? "Show all" : `Show all ${bounded}`, null)];
    return h("div.gap" + (split ? ".wide" : ""), h("span.gap-label", label), buttons.filter(Boolean).length ? h("span.gap-btns", buttons) : null);
  };
  // pendingFor finds, once the whole file is in, the gap a placeholder fold
  // stood for.
  const pendingFor = (seg) => (whole, shown) => {
    const idx = [...shown].sort((a, b) => a - b);
    if (seg.tail) return [idx.length ? idx[idx.length - 1] + 1 : 0, whole.length];
    const hk = fd.hunks[seg.at];
    const startIdx = whole.findIndex((r) => rowKey(r) === rowKey(hk.lines[0]));
    if (startIdx < 0) return [0, 0];
    let from = startIdx;
    while (from > 0 && !shown.has(from - 1)) from--;
    return [from, startIdx];
  };

  const ghLink = (n) => ctx && ctx.owner && ctx.sha && n ? `https://github.com/${ctx.owner}/${ctx.repo}/blob/${ctx.sha}/${fd.path.split("/").map(encodeURIComponent).join("/")}#L${n}` : null;
  const copyRef = (n) => {
    const ref = n ? `${fd.path}:${n}` : fd.path;
    (navigator.clipboard ? navigator.clipboard.writeText(ref) : Promise.reject()).then(() => toast(`Copied ${ref}`), () => toast(ref));
  };
  const num = (n, side) => n ? h("span.no", { title: `Copy ${fd.path}:${n}`, onclick: () => copyRef(n), "data-side": side }, n) : h("span.no");

  // Each side keeps its own tokenizer state, so a comment opened on a
  // removed line does not swallow the added lines after it.
  const paint = (rows) => {
    let so = null, sn = null;
    for (const r of rows) {
      if (r.k === "-") { const t = tokenize(r.t || "", L, so); r.tok = t.tokens; so = t.state; }
      else if (r.k === "+") { const t = tokenize(r.t || "", L, sn); r.tok = t.tokens; sn = t.state; }
      else { const t = tokenize(r.t || "", L, sn); r.tok = t.tokens; sn = t.state; so = t.state; }
    }
    markWords(rows);
  };
  const cls = (r) => (r.k === "+" ? ".add" : r.k === "-" ? ".del" : "") + (r.hot ? ".hot" : loose(r) ? ".loose" : "") + (r.w ? ".paired" : "");
  const sign = (r) => (r.k === "-" ? "−" : r.k === "+" ? "+" : "");

  const unifiedRows = (rows) => rows.map((r) =>
    h("div.ln" + cls(r), h("span.mk"), num(r.o, "old"), num(r.n, "new"), h("span.sg", sign(r)), h("span.tx", codeSpans(r.tok, r.w))));

  const splitRows = (rows) => {
    const out = [];
    const cell = (r, side) => r
      ? [h("span.no" + (r.k !== " " ? (r.k === "+" ? ".add" : ".del") : ""), { title: `Copy ${fd.path}:${side === "old" ? r.o : r.n}`, onclick: () => copyRef(side === "old" ? r.o : r.n) }, side === "old" ? r.o || "" : r.n || ""),
        h("span.tx" + (r.k === "+" ? ".add" : r.k === "-" ? ".del" : "") + (r.w ? ".paired" : ""), codeSpans(r.tok, r.w))]
      : [h("span.no.nil"), h("span.tx.nil")];
    for (let i = 0; i < rows.length;) {
      if (rows[i].k === " ") { const r = rows[i++]; out.push(h("div.ln2" + (r.hot ? ".hot" : ""), h("span.mk"), cell(r, "old"), cell(r, "new"))); continue; }
      let d = i; while (d < rows.length && rows[d].k === "-") d++;
      let a = d; while (a < rows.length && rows[a].k === "+") a++;
      const dels = rows.slice(i, d), adds = rows.slice(d, a);
      for (let k = 0; k < Math.max(dels.length, adds.length); k++) {
        const hot = (dels[k] && dels[k].hot) || (adds[k] && adds[k].hot);
        const lo = (dels[k] && loose(dels[k])) || (adds[k] && loose(adds[k]));
        out.push(h("div.ln2" + (hot ? ".hot" : lo ? ".loose" : ""), h("span.mk"), cell(dels[k], "old"), cell(adds[k], "new")));
      }
      i = Math.max(a, d, i + 1);
    }
    return out;
  };

  const head = () => {
    const parts = fd.path.split("/"), base = parts.pop(), dir = parts.length ? parts.join("/") + "/" : "";
    const link = ghLink((fd.hunks && fd.hunks[0] && (fd.hunks[0].lines.find((l) => l.n) || {}).n) || 1);
    return h("div.file",
      h("button.fold", { "aria-expanded": String(st.open), title: st.open ? "Fold this file" : "Open this file", onclick: () => { st.open = !st.open; draw(); } }, st.open ? "▾" : "▸"),
      h("span.path", { title: fd.oldPath ? `${fd.oldPath} → ${fd.path}` : fd.path },
        fd.oldPath && fd.oldPath !== fd.path ? h("span.dir", fd.oldPath + " → ") : null, h("span.dir", dir), h("b", base)),
      h("span.file-meta",
        ctx && ctx.note ? ctx.note() : null,
        looseCount ? h("span.stamp.faint.small", { title: "Changed lines no part of the brief takes in, marked with a dotted bar" }, `${plural(looseCount, "line")} in no part`) : null,
        fd.status && fd.status !== "modified" ? h("span.stamp.faint.small", fd.status) : null,
        fd.additions || fd.deletions ? h("span.counts", { title: "Lines added and removed in the whole file" }, h("span", "+" + (fd.additions || 0)), " ", h("span", "−" + (fd.deletions || 0))) : null,
        h("button.file-act", { title: "Copy the path", onclick: () => copyRef(0) }, "Copy path"),
        link && h("a.file-act", { href: link, onclick: openExternal, title: "Open the file on GitHub at the commit that was read" }, "GitHub ↗")));
  };

  const draw = () => {
    const split = layout() === "split" && !(ctx && ctx.unified), wrap = split || pref("wrap", "") === "1";
    el.className = "diff code" + (split ? " split" : "") + (wrap ? " wrap" : "") + (st.open ? "" : " folded");
    if (fd.binary) { el.replaceChildren(head(), h("div.gap", "Binary file")); return; }
    const kids = [];
    if (st.open) {
      for (const seg of segments()) {
        if (!seg.rows) { const g = gapRow(seg, split); if (g) kids.push(g); continue; }
        paint(seg.rows);
        kids.push(...(split ? splitRows(seg.rows) : unifiedRows(seg.rows)));
      }
      if (st.missing) kids.push(h("div.gap", h("span.gap-label", st.missing)));
    }
    el.replaceChildren(head(), st.open ? h("div.lines", kids) : null);
  };
  el.redraw = draw;
  draw();
  return el;
}

// parsePatch reads a unified patch, as a step's diff comes, into the files
// diffBlock draws.
export function parsePatch(text) {
  const files = [];
  let f = null, hk = null, o = 0, n = 0;
  for (const raw of String(text || "").split("\n")) {
    let m;
    if (raw.startsWith("diff --git ")) {
      m = raw.match(/ b\/(.+)$/);
      f = { path: m ? m[1] : raw, status: "modified", hunks: [], additions: 0, deletions: 0 }; files.push(f); hk = null;
    } else if (!f) continue;
    else if (raw.startsWith("new file")) f.status = "added";
    else if (raw.startsWith("deleted file")) f.status = "deleted";
    else if (raw.startsWith("rename from ")) { f.oldPath = raw.slice(12); f.status = "renamed"; }
    else if (raw.startsWith("Binary files")) f.binary = true;
    else if ((m = raw.match(/^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@ ?(.*)$/))) {
      o = +m[1]; n = +m[2]; hk = { oldStart: o, newStart: n, header: m[3], lines: [] }; f.hunks.push(hk);
    } else if (hk && !raw.startsWith("---") && !raw.startsWith("+++") && !raw.startsWith("\\")) {
      const k = raw[0] === "+" ? "+" : raw[0] === "-" ? "-" : " ";
      if (k === "+") { hk.lines.push({ k, n: n++, t: raw.slice(1) }); f.additions++; }
      else if (k === "-") { hk.lines.push({ k, o: o++, t: raw.slice(1) }); f.deletions++; }
      else if (raw !== "") hk.lines.push({ k, o: o++, n: n++, t: raw.slice(1) });
    }
  }
  return files;
}

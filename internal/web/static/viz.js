// Before/after: the same scenario on the base and on the head.
//
// The drafting convention carries the meaning: the base is drawn in pencil
// (the superseded state), the head in ink. Both share one scale, so a
// difference in extent is seen before it is read.
//
// A measured figure was built by Docket from a recording of one probe run on
// both checkouts; the command that made it is folded away underneath.

import { h, svg, prose } from "./dom.js";

export function beforeAfter(ba, outURL) {
  if (!ba) return null;
  let body;
  if (ba.kind === "timeline") body = timeline(ba);
  else if (ba.kind === "table") body = table(ba);
  else if (ba.kind === "image") body = images(ba, outURL);
  else body = texts(ba);
  const exits = (ba.exits || []).length === 2
    ? h("div.ba-exits", h("span.was", `Base exited ${ba.exits[0]}`), h("span.now", `Head exited ${ba.exits[1]}`)) : null;
  return h("figure.ba", { class: "m0" },
    h("header",
      h("span.label.ink", "Before and after"),
      h("span.stamp" + (ba.measured ? "" : ".open"), ba.measured ? "Measured" : "Reasoned, not run")),
    (ba.title || ba.scenario) && h("div.scenario", ba.title && h("b", prose(ba.title)), ba.scenario && h("div", prose(ba.scenario))),
    body,
    exits,
    ba.command ? h("details.ba-how", h("summary", h("span.label", "Show how it was run")),
      h("div.small.mono", "$ " + ba.command),
      h("div.small.muted", "Docket ran this once in the base checkout and once in the head checkout, and drew the figure from what each printed.")) : null);
}

function niceStep(max, ticks) {
  const raw = max / ticks;
  const pow = Math.pow(10, Math.floor(Math.log10(raw)));
  for (const m of [1, 2, 5, 10]) if (m * pow >= raw) return m * pow;
  return 10 * pow;
}

const trim = (n) => String(Math.round(n * 10) / 10);

// One side of a timeline is its own drawing at the page's width, so nothing
// is scaled down to fit: 1 unit of the viewBox is about 1 px on a decision's
// page. Lane names sit above their lanes, not in a gutter, so the whole
// width is the scale.
function timeline(ba) {
  const W = 520, pad = 14, plot = W - pad * 2;
  const laneH = 54, axisH = 26;
  // The scale runs to the last thing drawn, even when the figure's own
  // maximum stops short of it: nothing may fall off the edge.
  const ends = [ba.before, ba.after].flatMap((tl) => ((tl && tl.lanes) || []).flatMap((l) => [...(l.spans || []).map((s) => s.to), ...(l.marks || []).map((m) => m.at)]));
  const max = Math.max(ba.max || 0, ...ends) || 1;
  const unit = ba.unit || "";
  const x = (t) => pad + (Math.min(Math.max(t, 0), max) / max) * plot;
  const step = niceStep(max, 6);

  const side = (name, tl, isBase, axis) => {
    const stroke = isBase ? "var(--pencil)" : "var(--ink)";
    const lanes = (tl && tl.lanes) || [];
    const H = lanes.length * laneH + 22 + (axis ? axisH : 0);
    const parts = [];
    let end = 0;
    for (let t = 0; t <= max + 1e-9; t += step) {
      const gx = x(t);
      parts.push(svg("line", { x1: gx, x2: gx, y1: 0, y2: lanes.length * laneH + 20, stroke: "var(--hair)", "stroke-width": 1, "stroke-dasharray": t === 0 ? null : "1 5" }));
      if (axis) parts.push(svg("text", { x: gx, y: H - 8, "text-anchor": t === 0 ? "start" : "middle" }, trim(t) + (t === 0 && unit ? " " + unit : "")));
    }
    lanes.forEach((lane, i) => {
      const top = i * laneH, mid = top + 30;
      parts.push(svg("text", { x: pad, y: top + 13, class: "lbl" }, lane.label));
      parts.push(svg("line", { x1: pad, x2: pad + plot, y1: mid, y2: mid, stroke: "var(--hair)", "stroke-width": 1 }));
      for (const s of lane.spans || []) {
        end = Math.max(end, s.to);
        const x1 = x(s.from), x2 = x(s.to);
        const tip = svg("title", {}, `${s.kind === "wait" ? "Waiting" : "In flight"}${s.label ? ": " + s.label : ""}, ${trim(s.from)} to ${trim(s.to)} ${unit}`);
        if (s.kind === "wait") {
          // A wait is a gap, drawn the way a drawing shows a hidden edge.
          parts.push(svg("line", { x1, x2, y1: mid, y2: mid, stroke, "stroke-width": 2, "stroke-dasharray": "2 4" }, tip));
        } else {
          parts.push(svg("rect", { x: x1, y: mid - 9, width: Math.max(x2 - x1, 2), height: 18, fill: isBase ? "var(--sheet)" : "var(--ink)", stroke, "stroke-width": 1.5 }, tip));
          if (s.label && x2 - x1 > s.label.length * 6.6 + 8) {
            parts.push(svg("text", { x: (x1 + x2) / 2, y: mid + 4, "text-anchor": "middle", "pointer-events": "none", style: `font-size:10.5px;fill:${isBase ? "var(--pencil)" : "var(--on-ink)"}` }, s.label));
          }
        }
      }
      // An instant: a diamond, filled on the head, open on the base. Its
      // label is printed when it clears the one before it.
      let clear = -Infinity;
      for (const m of [...(lane.marks || [])].sort((a, b) => a.at - b.at)) {
        end = Math.max(end, m.at);
        const cx = x(m.at);
        parts.push(svg("path", { d: `M${cx} ${mid - 7} L${cx + 6} ${mid} L${cx} ${mid + 7} L${cx - 6} ${mid} Z`, fill: isBase ? "var(--sheet)" : "var(--ink)", stroke, "stroke-width": 1.5 },
          svg("title", {}, `${m.label || "An instant"} at ${trim(m.at)} ${unit}`)));
        const w = (m.label || "").length * 6.2;
        // Under the lane, clear of its name; flipped to end at the diamond
        // when it would run off the page.
        const flip = cx + w / 2 > W - 2, lx = flip ? cx + 6 - w : Math.max(cx - w / 2, 2);
        if (m.label && lx > clear) {
          parts.push(svg("text", { x: lx, y: mid + 19, style: `font-size:10px;fill:${stroke}` }, m.label));
          clear = lx + w + 4;
        }
      }
    });
    // The dimension line: total extent, the way a drawing gives a length.
    const dy = lanes.length * laneH + 10;
    if (end > 0) {
      const xe = x(end);
      parts.push(svg("line", { x1: pad, x2: xe, y1: dy, y2: dy, stroke, "stroke-width": 1 }));
      for (const xx of [pad, xe]) parts.push(svg("line", { x1: xx, x2: xx, y1: dy - 5, y2: dy + 5, stroke, "stroke-width": 1.5 }));
    }
    return h("div.ba-side" + (isBase ? ".was" : ".now"),
      h("div.ba-side-head", h("span.side", name), h("span.sum", prose((tl && tl.summary) || "")), end > 0 ? h("span.len", `${trim(end)} ${unit}`) : null),
      svg("svg", { viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": `${name}: ${(tl && tl.summary) || "timeline"}` }, parts));
  };

  const legend = h("div.row.small", { style: { padding: "8px 12px", borderTop: "1px solid var(--hair)", gap: "8px 20px", color: "var(--text-2)" } },
    key(svg("rect", { x: 1, y: 3, width: 24, height: 12, fill: "var(--ink)" }), "in flight"),
    key(svg("line", { x1: 0, x2: 26, y1: 9, y2: 9, stroke: "var(--ink)", "stroke-width": 2, "stroke-dasharray": "2 4" }), "waiting"),
    key(svg("path", { d: "M13 2 L20 9 L13 16 L6 9 Z", fill: "var(--ink)" }), "an instant"),
    h("span", "Base is drawn faint and open, head solid. One scale for both."));

  return h("div", side("Base", ba.before, true, false), side("Head", ba.after, false, true), legend);
}

function key(shape, label) {
  return h("span", { style: { display: "inline-flex", alignItems: "center", gap: "6px", whiteSpace: "nowrap" } },
    svg("svg", { viewBox: "0 0 26 18", width: 26, height: 18, "aria-hidden": "true" }, shape), label);
}

function table(ba) {
  const cell = (v) => v === "" || v == null ? h("span.none", "not printed") : v;
  return h("div.scroll-x", h("table",
    h("thead", h("tr", h("th", ""), h("th", ""), h("th", "Base"), h("th", "Head"))),
    h("tbody", (ba.rows || []).map((r) =>
      h("tr" + (r.changed ? ".changed" : ""),
        h("td.delta", { title: r.changed ? "changed" : "" }, r.changed ? "Δ" : ""),
        h("td", prose(r.label)),
        h("td.was", cell(r.before)),
        h("td.now", cell(r.after)))))));
}

// keep marks the lines of a and b that are in their longest common
// subsequence, so a line that moved or repeats is not called unchanged just
// because the same text is somewhere on the other side.
function keep(a, b) {
  const n = a.length, m = b.length;
  const inA = new Array(n).fill(false), inB = new Array(m).fill(false);
  if (n * m > 250000) return [inA, inB]; // too long to align: show both whole
  const t = Array.from({ length: n + 1 }, () => new Uint16Array(m + 1));
  for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--)
    t[i][j] = a[i] === b[j] ? t[i + 1][j + 1] + 1 : Math.max(t[i + 1][j], t[i][j + 1]);
  for (let i = 0, j = 0; i < n && j < m;) {
    if (a[i] === b[j]) { inA[i] = inB[j] = true; i++; j++; }
    else if (t[i + 1][j] >= t[i][j + 1]) i++;
    else j++;
  }
  return [inA, inB];
}

function texts(ba) {
  const a = (ba.beforeText || "").split("\n"), b = (ba.afterText || "").split("\n");
  const [inA, inB] = keep(a, b);
  const col = (cls, label, lines, same) =>
    h("div." + cls, h("div.label", label),
      h("pre", lines.map((l, i) => [h("span." + (same[i] ? "same" : "diffline"), l || " "), "\n"])));
  return h("div.pair", col("was", "Base", a, inA), col("now", "Head", b, inB));
}

function images(ba, outURL) {
  const img = (label, file) => h("div", h("div.label", label),
    h("div", { style: { padding: "8px 12px 12px" } }, h("img", { src: outURL(file), alt: label + " screenshot" })));
  return h("div.pair", img("Base", ba.beforeText), img("Head", ba.afterText));
}

// excerpt prints lines Docket copied out of a checkout: the code a step or a
// fact on the context page rests on, numbered as in the file.
export function excerpt(ex) {
  if (!ex || !(ex.lines || []).length) return null;
  const last = ex.start + ex.lines.length - 1;
  return h("div.excerpt",
    h("div.excerpt-head", h("span.mono", ex.path + ":" + (last > ex.start ? `${ex.start}-${last}` : ex.start)),
      ex.side === "base" ? h("span.stamp.sm.faint", "Before this change") : null),
    h("pre", ex.lines.map((l, i) => [h("span.no", String(ex.start + i)), l, "\n"])));
}

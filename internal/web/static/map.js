// The shape of the change: a map of the boxes a pull request touches and how
// they connect, before and after. Docket draws the boxes, lanes, statuses
// and import lines from the code (internal/shape); the agent only names
// groups and adds the dotted lines imports can't see. This file lays the
// map out with ELK (layered, one partition per lane, in the order the server
// sends: by path) and draws it as SVG, so the same map always looks the same.
import { h } from "./dom.js";

const LANES = [["in", "In"], ["logic", "Logic"], ["stores", "Stores and outside"]];
const MODES = [["diff", "Changes"], ["before", "Before"], ["after", "After"]];
const NS = "http://www.w3.org/2000/svg";

function s(tag, attrs, ...kids) {
  const el = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) if (v != null && v !== false) el.setAttribute(k, v);
  for (const k of kids.flat()) if (k != null) el.append(typeof k === "string" ? document.createTextNode(k) : k);
  return el;
}

// ELK is 1.6 MB, so it loads the first time a map is drawn.
let elk;
function loadELK() {
  if (elk) return elk;
  elk = new Promise((resolve, reject) => {
    const tag = document.createElement("script");
    tag.src = "/static/vendor/elk.bundled.js";
    tag.onload = () => resolve(new window.ELK());
    tag.onerror = () => { elk = null; reject(new Error("could not load the map layout")); };
    document.head.append(tag);
  });
  return elk;
}

// label is how a box reads: a leading "src/" says nothing.
const label = (b) => (b.group ? b.name : b.name.replace(/^src\//, ""));
const ROUND = new Set(["table", "queue", "cache"]);

function sub(b, mode) {
  if (mode !== "diff" || !b.status || b.status === "same") return b.kind;
  const how = b.note || b.status;
  return `${b.kind} · ${how}`;
}

// The width a box needs for its two lines, at 13px and 11.5px Inter.
function widthOf(b) {
  const a = label(b).length * 7.6, c = (b.kind.length + (b.note ? b.note.length + 3 : 10)) * 6.6;
  return Math.round(Math.min(320, Math.max(132, a, c) + 30));
}

const shown = (st, mode) => !((mode === "before" && st === "new") || (mode === "after" && st === "removed"));

async function layout(map) {
  const ELK = await loadELK();
  const part = Object.fromEntries(LANES.map(([k], i) => [k, i]));
  const graph = {
    id: "root",
    layoutOptions: {
      "elk.algorithm": "layered",
      "elk.direction": "RIGHT",
      "elk.partitioning.activate": "true",
      "elk.separateConnectedComponents": "false",
      "elk.layered.considerModelOrder.strategy": "NODES_AND_EDGES",
      "elk.layered.crossingMinimization.forceNodeModelOrder": "true",
      "elk.edgeRouting": "SPLINES",
      "elk.spacing.nodeNode": "18",
      "elk.layered.spacing.nodeNodeBetweenLayers": "56",
      "elk.layered.spacing.edgeNodeBetweenLayers": "20",
      "elk.padding": "[top=36,left=8,bottom=8,right=8]",
    },
    children: map.boxes.map((b, i) => ({
      id: "b" + i, width: widthOf(b), height: 52,
      layoutOptions: { "elk.partitioning.partition": String(part[b.lane] ?? 1) },
    })),
    edges: [],
  };
  const idx = Object.fromEntries(map.boxes.map((b, i) => [b.name, "b" + i]));
  map.lines.forEach((l, i) => {
    if (idx[l.from] && idx[l.to]) graph.edges.push({ id: "e" + i, sources: [idx[l.from]], targets: [idx[l.to]] });
  });
  return ELK.layout(graph);
}

function path(sec) {
  const pts = [sec.startPoint, ...(sec.bendPoints || []), sec.endPoint];
  if (pts.length === 2) return `M${pts[0].x},${pts[0].y} L${pts[1].x},${pts[1].y}`;
  // ELK's spline sections give control points in threes after the start.
  let d = `M${pts[0].x},${pts[0].y}`;
  const rest = pts.slice(1);
  if ((rest.length - 1) % 3 === 0) {
    for (let i = 0; i + 2 < rest.length; i += 3) d += ` C${rest[i].x},${rest[i].y} ${rest[i + 1].x},${rest[i + 1].y} ${rest[i + 2].x},${rest[i + 2].y}`;
    return d;
  }
  return d + rest.map((p) => ` L${p.x},${p.y}`).join("");
}

function draw(map, laid, mode) {
  const W = Math.ceil(laid.width), H = Math.ceil(laid.height);
  const svg = s("svg", { viewBox: `0 0 ${W} ${H}`, class: "map-svg", style: `max-width:${W}px`, role: "img",
    "aria-label": `Map of ${map.boxes.length} parts of the code and ${map.lines.length} lines between them` });
  svg.append(s("defs", {},
    ...["same", "ink", "gone"].map((k) => s("marker", { id: "mk-" + k, viewBox: "0 0 10 10", refX: 9, refY: 5,
      markerWidth: 7, markerHeight: 7, orient: "auto-start-reverse" }, s("path", { d: "M0,0 L10,5 L0,10 z", class: "mk " + k })))));

  // Lane headings sit over the first box of each lane.
  const nodes = laid.children;
  for (const [k, name] of LANES) {
    const xs = map.boxes.map((b, i) => (b.lane === k ? nodes[i].x : null)).filter((x) => x != null);
    if (xs.length) svg.append(s("text", { x: Math.min(...xs), y: 18, class: "map-lane" }, name.toUpperCase()));
  }

  for (const e of laid.edges || []) {
    const l = map.lines[+e.id.slice(1)];
    if (!e.sections || !shown(l.status, mode)) continue;
    const loud = mode === "diff" && (l.status === "new" || l.status === "changed");
    const gone = mode === "diff" && l.status === "removed";
    const cls = ["map-line", loud ? "loud" : "", gone ? "gone" : "", l.inferred ? "inferred" : ""].join(" ");
    const g = s("g", { class: cls });
    for (const sec of e.sections) g.append(s("path", { d: path(sec), "marker-end": `url(#mk-${loud ? "ink" : gone ? "gone" : "same"})` }));
    const what = l.inferred ? `${l.from} ${l.kind} ${l.to}, inferred from ${l.at}` : `${l.from} imports ${l.to}`;
    g.append(s("title", {}, `${what} (${l.status})`));
    if (l.inferred && l.kind && e.sections[0]) {
      const sec = e.sections[0], a = sec.startPoint, b = sec.endPoint;
      g.append(s("text", { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 - 6, class: "map-kind", "text-anchor": "middle" }, l.kind));
    }
    svg.append(g);
  }

  map.boxes.forEach((b, i) => {
    const n = nodes[i];
    const hidden = !shown(b.status, mode);
    const loud = mode === "diff" && (b.status === "new" || b.status === "changed");
    const gone = mode === "diff" && b.status === "removed";
    const cls = ["map-box", loud ? "loud" : "", gone ? "gone" : "", b.kind === "outside" ? "outside" : "", hidden ? "hidden" : ""].join(" ");
    const r = ROUND.has(b.kind) ? n.height / 2 : 6;
    const g = s("g", { class: cls, transform: `translate(${n.x},${n.y})` },
      s("rect", { width: n.width, height: n.height, rx: r, ry: r }),
      s("text", { x: 14, y: 22, class: "map-name" }, label(b)),
      s("text", { x: 14, y: 39, class: "map-sub" }, sub(b, mode)),
      s("title", {}, (b.files && b.files.length ? b.files.join("\n") : b.name) + (b.status ? `\n(${b.status})` : "")));
    svg.append(g);
  });
  return svg;
}

// mode is the view the reader picked, by review, so a redraw keeps it.
const modes = {};
const cache = new WeakMap();

// mapCard is the review's map, or nothing when Docket drew none.
export function mapCard(key, map) {
  if (!map || !map.boxes || !map.boxes.length) return null;
  const mode = modes[key] || "diff";
  const stage = h("div.map-stage", h("p.map-wait", "Drawing the map…"));
  const paint = (laid) => stage.replaceChildren(draw(map, laid, modes[key] || "diff"));
  let laid = cache.get(map);
  if (laid) queueMicrotask(() => paint(laid));
  else layout(map).then((l) => { cache.set(map, l); paint(l); })
    .catch((err) => stage.replaceChildren(h("p.map-wait", err.message)));

  const seg = h("div.seg", { role: "group", "aria-label": "Which map" }, MODES.map(([id, name]) =>
    h("button", { type: "button", "aria-pressed": String(id === mode), onclick: (ev) => {
      modes[key] = id;
      for (const b of ev.currentTarget.parentNode.children) b.setAttribute("aria-pressed", String(b === ev.currentTarget));
      const l = cache.get(map);
      if (l) paint(l);
    } }, name)));

  const inferred = map.lines.filter((l) => l.inferred);
  return h("section.card.map-card", { "aria-label": "The shape of the change" },
    h("div.map-head",
      h("div",
        h("h2.map-title", "The shape of the change"),
        h("p.map-dek", "Docket drew it from the imports at base and head. ",
          inferred.length ? "The agent named the boxes, and added the dotted lines imports can’t see, each tied to the code that makes it."
            : "The agent added no lines of its own.")),
      seg),
    stage,
    h("div.map-legend",
      h("span.lg.same", "Same as before"),
      h("span.lg.loud", "New or changed"),
      h("span.lg.gone", "Removed"),
      inferred.length ? h("span.lg.inferred", "Inferred by the agent, not an import") : null),
    inferred.length ? h("ul.map-cites", inferred.map((l) =>
      h("li", h("span", `${label({ name: l.from })} ${l.kind} ${label({ name: l.to })}`), " · ", h("span.mono", l.at)))) : null);
}

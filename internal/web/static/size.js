// The size bar: how much of a change is logic you would read, tests, config
// and docs, or generated files and lockfiles. Docket sorts the files by rule
// (internal/diff/size.go); the bar only draws what the server sends.
import { h } from "./dom.js";

// PARTS is the four kinds in the order the bar shows them: the key in the
// size, the kind's name in the files map, what the legend calls it.
const PARTS = [
  ["logic", "logic", "Logic"],
  ["tests", "tests", "Tests"],
  ["config", "config and docs", "Config & docs"],
  ["generated", "generated", "Generated & lockfiles"],
];

const fmt = (n) => (n >= 1000 ? `${(n / 1000).toFixed(1).replace(/\.0$/, "")}k` : String(n));

// segments draws the parts that have lines, each as wide as its share.
function segments(size, hover) {
  const live = PARTS.filter(([k]) => size[k] > 0);
  return live.map(([k]) => h("span.sz-seg.sz-" + k, {
    style: { flex: `${size[k]} 1 0` },
    "data-part": k,
    class: hover && hover !== k ? "dim" : null,
  }));
}

const describe = (size) => PARTS.map(([k, , name]) => `${name} ${size[k]}`).join(", ");

// miniSize is the inbox's mark: a small bar and how much of it is logic.
export function miniSize(size) {
  if (!size || !size.total) return null;
  return h("div.sz-mini", { title: describe(size) },
    h("div.sz-bar", { "aria-hidden": "true" }, segments(size)),
    h("span", h("span.mono", fmt(size.logic)), ` of ${fmt(size.total)} logic`));
}

// hovered is the part the reader points at, by review, so a redraw keeps it.
const hovered = {};

// sizeCard is the review's bar: the sentence, the bar, and a legend that
// names the files of the part you point at.
export function sizeCard(key, size) {
  if (!size) return null;
  const hv = hovered[key] || null;
  const card = h("section.card.sz-card", { "aria-label": "How much code" });
  const draw = () => {
    const hv2 = hovered[key] || null;
    const files = hv2 ? (size.files || {})[PARTS.find(([k]) => k === hv2)[1]] || [] : [];
    const name = hv2 ? PARTS.find(([k]) => k === hv2)[2] : "";
    card.replaceChildren(
      h("div.sz-head",
        h("span", h("b", `${size.total} ${size.total === 1 ? "line" : "lines"} changed,`), " ",
          h("span.text-2", `${size.logic} of them logic you’d actually read.`)),
        h("span.sz-hint", hv2 ? `${name}: ${files.length ? files.map((p) => p.split("/").pop()).join(", ") : "no files"}` : "Point at a part to see its files")),
      h("div.sz-bar.big", { role: "img", "aria-label": describe(size) }, segments(size, hv2)),
      h("div.sz-legend", PARTS.map(([k, kind, label]) => h("span.sz-key" + (size[k] ? "" : ".none"), {
        tabindex: 0, "data-part": k,
        title: ((size.files || {})[kind] || []).join("\n") || null,
      }, h("i.sz-sw.sz-" + k, { "aria-hidden": "true" }), h("span", label), h("span.mono", size[k])))));
  };
  const point = (e) => {
    const el = e.target.closest && e.target.closest("[data-part]");
    const next = el ? el.dataset.part : null;
    if (next === (hovered[key] || null)) return;
    hovered[key] = next;
    draw();
  };
  card.addEventListener("mouseover", point);
  card.addEventListener("focusin", point);
  card.addEventListener("mouseleave", () => { hovered[key] = null; draw(); });
  card.addEventListener("focusout", () => { hovered[key] = null; draw(); });
  hovered[key] = hv;
  draw();
  return card;
}

// kindOf is the kind of one file, from the size's lists.
export function kindOf(size, path) {
  if (!size || !size.files) return "";
  for (const [, kind] of PARTS) if ((size.files[kind] || []).includes(path)) return kind;
  return "";
}

// The risk: four axes, each low, medium or high, where high always means
// riskier. The overall risk is the highest of the four. This draws it in the
// inbox (four squares and a stamp), on the cover (a box beside the fact
// check) and on its own spread (each axis with its evidence, and the ways the
// author could lower it).
import { h, prose } from "./dom.js";

export const AXES = [
  ["reach", "Reach"],
  ["severity", "Severity"],
  ["reversibility", "Reversibility"],
  ["detectability", "Detectability"],
];

const LEVEL = { high: ["High", ".contra"], medium: ["Medium", ".open"], low: ["Low", ".faint"] };
const stamp = (level, extra = "") => {
  const [word, cls] = LEVEL[level] || ["Not scored", ".faint"];
  return h("span.stamp" + cls + extra, word);
};

// overallOf is the highest level of the four axes, or "" when the brief
// gives no risk. Docket sets risk.overall itself; this only covers a risk it
// has not checked yet.
export function overallOf(risk) {
  if (!risk) return "";
  if (risk.overall) return risk.overall;
  const ls = AXES.map(([k]) => (risk[k] || {}).level);
  return ls.includes("high") ? "high" : ls.includes("medium") ? "medium" : ls.some(Boolean) ? "low" : "";
}

// riskMeter is the inbox's mark: one square per axis (filled for high,
// dotted for medium, empty for low) and a stamp with the overall level.
export function riskMeter(overall, levels) {
  if (!overall || overall === "not scored") return null;
  const sq = (levels || []).length === 4
    ? h("span.rk", { title: AXES.map(([, name], k) => `${name}: ${levels[k]}`).join(", "), "aria-hidden": "true" },
      levels.map((l) => h("i." + (l === "high" ? "h" : l === "medium" ? "m" : "l"))))
    : null;
  const [word, cls] = LEVEL[overall] || [overall, ""];
  return [sq, h("span.stamp.sm" + cls, { "aria-label": `${word} risk` }, `${word} risk`)];
}

// riskBox is the cover's box: the overall level and one column per axis.
export function riskBox(risk, page) {
  const overall = overallOf(risk);
  if (!overall) return null;
  return h("div.risk-block",
    h("div.risk-head", h("div.label.ink", `The risk, p. ${page} · the highest of the four`), stamp(overall)),
    h("div.risk-cells", AXES.map(([k, name]) => {
      const a = risk[k] || {};
      return h("div", h("small", name), h("b" + (a.level === "high" ? ".h" : ""), a.word || "—"), stamp(a.level));
    })),
    lead(risk) && h("p.risk-note", prose(lead(risk).why)));
}

// lead is the axis that sets the overall level, taken first from severity,
// then reversibility, then detectability, then reach: the one the inbox's
// why line names.
const ORDER = ["severity", "reversibility", "detectability", "reach"];
export function lead(risk) {
  const overall = overallOf(risk);
  for (const k of ORDER) if (risk[k] && risk[k].level === overall) return { axis: k, ...risk[k] };
  return null;
}

// riskLine is the cover's line for a medium or high risk, beside the
// decisions.
export function riskLine(risk, page, href) {
  const overall = overallOf(risk);
  if (overall !== "high" && overall !== "medium") return null;
  const l = lead(risk);
  return h("a.cv-line", { href }, stamp(overall),
    h("span.cvt", h("b", "The risk"), h("small", `p. ${page}${l ? " · " + l.word : ""}`)));
}

// riskSpread is the risk's own spread: the overall level, how to lower it
// and how it is scored on the left; each axis with its evidence on the right.
export function riskSpread(v) {
  const risk = v.brief.risk, overall = overallOf(risk), l = lead(risk);
  const ways = risk.ways || [];
  const levels = AXES.map(([k]) => (risk[k] || {}).level);
  const left = [
    h("div.kick", "The risk"),
    h("h1.pg-title.risk-title", (LEVEL[overall] || [overall])[0]),
    l && h("p.lede", `The risk is the highest of the four. Here that's ${AXES.find(([k]) => k === l.axis)[1].toLowerCase()}. `, prose(l.why)),
    h("div.risk-max", { "aria-hidden": "true" },
      levels.map((x) => h("i." + (x === "high" ? "h" : x === "medium" ? "m" : "l"))), h("span", "→"), h("i." + (overall === "high" ? "h" : overall === "medium" ? "m" : "l")), h("span", "overall")),
    h("div.small.mono.muted", AXES.map(([, n]) => n).join(" · ")),
    ways.length > 0 && h("div.block", { class: "gap-u" },
      h("div.label.ink", ways.length > 1 ? "Ways to bring it down" : "What would bring it down"),
      ways.map((w) => h("div.risk-way",
        h("p", prose(w.change)),
        h("div.small.mono", `${w.axis} → ${w.level}`, w.after ? ` · the risk goes to ${w.after}` : "")))),
    h("div.block", { class: "gap-u" },
      h("div.label.ink", "How it's scored"),
      h("p.small.muted", "Your floor rules in Settings set the lowest level an axis can have when the change touches certain paths. The agent can rate an axis above its floor, and below it only with a reason and evidence. Each axis is low, medium or high, and high always means riskier.")),
  ];
  const right = AXES.map(([k, name]) => {
    const a = risk[k] || {};
    return h("div.risk-axis",
      h("div.risk-lv", h("small", name), h("b" + (a.level === "high" ? ".h" : ""), a.word || "—"), stamp(a.level)),
      h("div",
        h("p", prose(a.why || "")),
        a.floor && h("div.small.mono.risk-floor", stamp(a.floor.level, ".sm"), ` floor from ${a.floor.glob}: ${a.floor.why}`),
        a.below && h("p.small", h("b", "Below its floor: "), prose(a.below)),
        (a.evidence || []).map((e) => h("div.risk-ev",
          h("div.small", h("b", prose(e.title)), e.passed === false ? " · fails" : e.passed === true ? " · passes" : ""),
          e.command && h("div.mono.small", "$ " + e.command),
          e.output && h("pre.code.out", e.output))),
        (a.files || []).length > 0 && h("div.small.mono.muted", a.files.join(", "))));
  });
  return { left, right };
}

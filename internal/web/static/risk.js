// The risk: one level, low, medium or high, with one sentence on what it
// rests on, or "not scored" when the brief gives none. This draws it in the
// inbox (a stamp) and on a review's page (the level and its why).
import { h, prose } from "./dom.js";

const LEVEL = { high: ["High", ".contra"], medium: ["Medium", ".open"], low: ["Low", ".faint"] };

// levelOf is a risk's level, or "" when it is not scored.
export function levelOf(risk) {
  return risk && LEVEL[risk.level] ? risk.level : "";
}

// riskMeter is the inbox's mark: a stamp with the level, nothing when the
// risk is not scored.
export function riskMeter(level) {
  if (!LEVEL[level]) return null;
  const [word, cls] = LEVEL[level];
  return h("span.stamp.sm" + cls, { "aria-label": `${word} risk` }, `${word} risk`);
}

// riskLine is the review page's risk: the level in large type and its why,
// or "Not scored".
export function riskLine(risk) {
  const level = levelOf(risk);
  if (!level) return h("div.risk-line", h("b.risk-lv", "Not scored"), h("p.small.muted", "The agent gave no risk for this change."));
  const [word, cls] = LEVEL[level];
  return h("div.risk-line",
    h("b.risk-lv" + (level === "high" ? ".h" : ""), word),
    h("span.stamp" + cls, `${word} risk`),
    h("p", prose(risk.why)));
}

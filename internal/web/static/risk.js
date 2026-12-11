// The risk: one level, low, medium or high, with one sentence on what it
// rests on, or "not scored" when the brief gives none. This draws its stamp,
// in the inbox and on a review's page.
import { h } from "./dom.js";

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

// The code a claim on the context page rests on.

import { h } from "./dom.js";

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

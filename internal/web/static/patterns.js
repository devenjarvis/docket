// Pattern flags: does the change do things the way the repo already does?
// Each flag names its evidence (the files it was compared against, or where
// the agent looked), and Docket has already checked that evidence
// (internal/shape/patterns.go). A divergence that touches the risk links the
// call it became.
import { h } from "./dom.js";

const STAMP = { diverges: ["Diverges", ".red"], new: ["New", ""], follows: ["Follows", ".faint"] };

function summary(flags) {
  const n = (v) => flags.filter((f) => f.verdict === v).length;
  const parts = [];
  if (n("diverges")) parts.push(`${n("diverges")} diverges`);
  if (n("new")) parts.push(`${n("new")} ${n("new") === 1 ? "is" : "are"} new`);
  if (n("follows")) parts.push(`${n("follows")} follow${n("follows") === 1 ? "s" : ""} the repo`);
  return parts.join(", ") + ".";
}

const files = (list) => {
  const [first, ...rest] = list;
  return [h("span.mono", first), rest.length ? ` and ${rest.length} more` : null];
};

function evidence(f, decisions) {
  const bits = [];
  if (f.verdict === "new") bits.push("Looked in ", f.looked.map((p, i) => [i ? ", " : null, h("span.mono", p)]));
  else bits.push("Compared with ", files(f.precedent || []));
  const i = f.decision ? decisions.findIndex((d) => d.id === f.decision) : -1;
  if (i >= 0) bits.push(" · ", h("a", { href: "#d-" + f.decision, onclick: (ev) => {
    const el = document.getElementById("d-" + f.decision);
    if (el) { ev.preventDefault(); el.scrollIntoView({ block: "start" }); }
  } }, `Call ${i + 1} of ${decisions.length}`));
  return h("p.pat-ev", { title: (f.precedent || f.looked || []).join("\n") }, bits);
}

// patternsCard lists the flags, or nothing when the brief has none.
export function patternsCard(brief) {
  const flags = brief && brief.shape && brief.shape.patterns;
  if (!flags || !flags.length) return null;
  const decisions = brief.decisions || [];
  return h("section.card.pat-card", { "aria-label": "Patterns" },
    h("div.pat-head", h("h2.map-title", "Patterns"), h("p.map-dek", summary(flags))),
    flags.map((f) => {
      const [word, tone] = STAMP[f.verdict] || [f.verdict, ""];
      return h("div.pat",
        h("div.pat-top", h("span.stamp.sm" + tone, word), h("strong.pat-title", f.title)),
        f.detail ? h("p.pat-detail", f.detail) : null,
        evidence(f, decisions));
    }));
}

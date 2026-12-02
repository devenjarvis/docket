package brief

import (
	"fmt"
	"path"
	"strings"

	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
)

// Floors returns the floor rules that apply to a change: those whose glob
// matches a changed file's new or old path, in the order given.
func Floors(files []diff.File, rules []model.FloorRule) []model.FloorRule {
	var out []model.FloorRule
	for _, r := range rules {
		for _, f := range files {
			if MatchGlob(r.Glob, f.Path) || (f.OldPath != "" && MatchGlob(r.Glob, f.OldPath)) {
				out = append(out, r)
				break
			}
		}
	}
	return out
}

// MatchGlob reports whether a floor rule's glob matches the whole of p. A
// "*" matches within one path segment and a "**" segment matches any number
// of segments, none included.
func MatchGlob(glob, p string) bool {
	glob = strings.Trim(strings.TrimSpace(glob), "/")
	p = strings.Trim(p, "/")
	if glob == "" || p == "" {
		return false
	}
	return matchSegs(strings.Split(glob, "/"), strings.Split(p, "/"))
}

func matchSegs(glob, segs []string) bool {
	for len(glob) > 0 {
		if glob[0] == "**" {
			for len(glob) > 1 && glob[1] == "**" {
				glob = glob[1:]
			}
			for i := 0; i <= len(segs); i++ {
				if matchSegs(glob[1:], segs[i:]) {
					return true
				}
			}
			return false
		}
		if len(segs) == 0 {
			return false
		}
		if ok, err := path.Match(glob[0], segs[0]); err != nil || !ok {
			return false
		}
		glob, segs = glob[1:], segs[1:]
	}
	return len(segs) == 0
}

// FloorOf returns an axis's floor among the rules that apply: the highest
// level, with the first rule that set it. With no rule for the axis, the
// level is low and ok is false.
func FloorOf(floors []model.FloorRule, axis string) (level string, rule model.FloorRule, ok bool) {
	level = model.RiskLow
	for _, f := range floors {
		if f.Axis != axis || model.RiskRank(f.Level) < 0 {
			continue
		}
		if !ok || model.RiskRank(f.Level) > model.RiskRank(level) {
			level, rule, ok = f.Level, f, true
		}
	}
	return level, rule, ok
}

// CheckRisk returns every problem with a brief's risk, each starting with
// "risk: ", checked against the diff and the floor rules that apply. It
// fills in what Docket works out itself: the overall risk, each way's risk
// after, and each axis's floor. A brief with no risk has no problems.
func CheckRisk(b *model.Brief, files []diff.File, floors []model.FloorRule) []string {
	if b == nil || b.Risk == nil {
		return nil
	}
	r := b.Risk
	var errs []string
	bad := func(format string, a ...any) { errs = append(errs, "risk: "+fmt.Sprintf(format, a...)) }

	levels := map[string]string{}
	for _, name := range model.Axes {
		a := r.AxisOf(name)
		if a == nil {
			bad("%s is not rated", name)
			continue
		}
		a.Floor = nil
		valid := model.RiskRank(a.Level) >= 0
		if valid {
			levels[name] = a.Level
		} else {
			bad("%s level must be low, medium or high, not %q", name, a.Level)
		}
		if strings.TrimSpace(a.Word) == "" {
			bad("%s needs a word or two that names it", name)
		}
		if strings.TrimSpace(a.Why) == "" {
			bad("%s needs a why: one sentence", name)
		}
		if len(a.Evidence) == 0 && len(a.Files) == 0 {
			bad("%s cites no evidence and no files", name)
		}
		for _, f := range a.Files {
			if _, ok := diff.Find(files, f); !ok {
				bad("%s names %q, which is not in the diff", name, f)
			}
		}
		floor, rule, ok := FloorOf(floors, name)
		if !ok {
			continue
		}
		fr := rule
		a.Floor = &fr
		if valid && model.RiskRank(a.Level) < model.RiskRank(floor) &&
			(strings.TrimSpace(a.Below) == "" || len(a.Evidence) == 0) {
			bad("%s is %s, below its floor of %s from %q (%s): say why it is lower, with evidence, or raise it",
				name, a.Level, floor, rule.Glob, strings.TrimSpace(rule.Why))
		}
	}

	overall := overallOf(levels, "", "")
	r.Overall = overall
	if model.RiskRank(overall) >= model.RiskRank(model.RiskMedium) && len(r.Ways) == 0 {
		bad("the overall risk is %s, so give at least one way to lower it", overall)
	}
	for i := range r.Ways {
		w := &r.Ways[i]
		w.After = ""
		n := i + 1
		if strings.TrimSpace(w.Change) == "" {
			bad("way %d does not say what to change", n)
		}
		axisOK := false
		for _, a := range model.Axes {
			if w.Axis == a {
				axisOK = true
			}
		}
		if !axisOK {
			bad("way %d names %q, which is not an axis", n, w.Axis)
		}
		cur, rated := levels[w.Axis]
		switch {
		case model.RiskRank(w.Level) < 0 || (w.Level == model.RiskHigh && (!axisOK || !rated)):
			bad("way %d level must be low or medium, not %q", n, w.Level)
		case !axisOK:
		case rated && model.RiskRank(w.Level) >= model.RiskRank(cur):
			bad("way %d must bring %s below %s", n, w.Axis, cur)
		default:
			w.After = overallOf(levels, w.Axis, w.Level)
		}
	}
	return errs
}

// overallOf is the highest of the levels, with axis set to level when axis
// is not empty.
func overallOf(levels map[string]string, axis, level string) string {
	var all []string
	for a, l := range levels {
		if a == axis {
			l = level
		}
		all = append(all, l)
	}
	if axis != "" {
		if _, ok := levels[axis]; !ok {
			all = append(all, level)
		}
	}
	return model.HighestRisk(all...)
}

// RiskPrefix starts the id of every finding RiskFindings adds. The agent's
// own decisions may not use it.
const RiskPrefix = "risk-"

// RiskQuestion is the question every risk finding asks.
const RiskQuestion = "Make this change before anyone reviews it?"

// RiskFindings returns one self-review finding for each way to lower a
// brief's risk, when its overall risk is medium or high: none for a lower
// risk, one not scored, or a way whose axis is not rated. Call it on a
// brief CheckRisk has passed. A finding's id is RiskPrefix, the axis, "-"
// and the way's place among that axis's ways, from 1; it offers Fix first
// (the way's change), Note for reviewers (the finding's title) and Fine as
// is.
func RiskFindings(b *model.Brief) []model.Decision {
	if b == nil || b.Risk == nil || model.RiskRank(model.Overall(b.Risk)) < model.RiskRank(model.RiskMedium) {
		return nil
	}
	var out []model.Decision
	seen := map[string]int{}
	for _, w := range b.Risk.Ways {
		a := b.Risk.AxisOf(w.Axis)
		if a == nil {
			continue
		}
		seen[w.Axis]++
		change := strings.TrimSpace(w.Change)
		sentence := change
		if !strings.HasSuffix(sentence, ".") && !strings.HasSuffix(sentence, "!") && !strings.HasSuffix(sentence, "?") {
			sentence += "."
		}
		title := capital(w.Axis) + " is " + a.Level + ". " + strings.TrimSpace(a.Why)
		detail := fmt.Sprintf("One way to lower the risk: %s It brings %s to %s", sentence, w.Axis, w.Level)
		if w.After != "" {
			detail += fmt.Sprintf(", and the change's overall risk to %s", w.After)
		}
		detail += "."
		out = append(out, model.Decision{
			ID:       fmt.Sprintf("%s%s-%d", RiskPrefix, w.Axis, seen[w.Axis]),
			Title:    title,
			Headline: strings.TrimSpace(a.Word),
			Detail:   detail,
			Question: RiskQuestion,
			Options: []model.Option{
				{ID: "fix", Label: "Make the change", Effect: model.Blocking, Comment: change},
				{ID: "note", Label: "Keep it, and tell reviewers", Effect: model.Ask, Comment: title},
				{ID: "fine", Label: "Leave it as it is", Effect: model.Accept},
			},
			Evidence: append([]model.Evidence(nil), a.Evidence...),
			Risk:     w.Axis,
		})
	}
	return out
}

// capital returns s with its first letter in upper case.
func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

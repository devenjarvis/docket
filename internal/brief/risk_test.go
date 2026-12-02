package brief_test

import (
	"testing"

	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/model"
)

func TestMatchGlob(t *testing.T) {
	for _, c := range []struct {
		glob, path string
		want       bool
	}{
		{"**", "a/b/c.go", true},
		{"**/*.go", "main.go", true},
		{"a/**/b", "a/b", true},
		{"a/**/b", "a/x/y/b", true},
		{"a/**/b", "a/x/y/c", false},
		{"a/*", "a/b/c", false},
		{"a/**/**/c", "a/c", true},
		{" src/** ", "src/x.ts", true},
		{"", "src/x.ts", false},
		{"[", "[", false},
	} {
		if got := brief.MatchGlob(c.glob, c.path); got != c.want {
			t.Errorf("MatchGlob(%q, %q) = %v, want %v", c.glob, c.path, got, c.want)
		}
	}
}

func TestFloorOfKeepsTheFirstRuleAtTheTop(t *testing.T) {
	floors := []model.FloorRule{
		{Axis: model.Severity, Level: model.RiskMedium, Glob: "a/**", Why: "one"},
		{Axis: model.Severity, Level: model.RiskHigh, Glob: "b/**", Why: "two"},
		{Axis: model.Severity, Level: model.RiskHigh, Glob: "c/**", Why: "three"},
	}
	level, rule, ok := brief.FloorOf(floors, model.Severity)
	if level != model.RiskHigh || rule.Why != "two" || !ok {
		t.Fatalf("FloorOf = %q %+v %v", level, rule, ok)
	}
	if level, _, ok := brief.FloorOf(floors, model.Reach); level != model.RiskLow || ok {
		t.Fatalf("FloorOf(reach) = %q %v, want low false", level, ok)
	}
}

func TestCheckRiskFillsTheFloor(t *testing.T) {
	b := &model.Brief{Risk: &model.Risk{}}
	for _, a := range model.Axes {
		x := &model.Axis{Level: model.RiskHigh, Word: "Big", Why: "It is.", Files: []string{"db/migrations/0042.sql"}}
		switch a {
		case model.Reach:
			b.Risk.Reach = x
		case model.Severity:
			b.Risk.Severity = x
		case model.Reversibility:
			b.Risk.Reversibility = x
		case model.Detectability:
			b.Risk.Detectability = x
		}
	}
	b.Risk.Ways = []model.Way{{Change: "Split it.", Axis: model.Reach, Level: model.RiskLow}}
	floors := []model.FloorRule{{Axis: model.Reversibility, Level: model.RiskHigh, Glob: "**", Why: "One-way."}}
	if p := brief.CheckRisk(b, nil, floors); len(p) != 4 {
		// every axis names a file that is not in an empty diff
		t.Fatalf("problems = %q", p)
	}
	if b.Risk.Reversibility.Floor == nil || b.Risk.Reversibility.Floor.Why != "One-way." {
		t.Fatalf("floor = %+v", b.Risk.Reversibility.Floor)
	}
	if b.Risk.Reach.Floor != nil {
		t.Fatalf("reach floor = %+v, want none", b.Risk.Reach.Floor)
	}
	if b.Risk.Overall != model.RiskHigh || b.Risk.Ways[0].After != model.RiskHigh {
		t.Fatalf("overall %q, after %q", b.Risk.Overall, b.Risk.Ways[0].After)
	}
}

func riskAt(level string, ways ...model.Way) *model.Risk {
	r := &model.Risk{Ways: ways}
	for _, a := range model.Axes {
		x := &model.Axis{Level: model.RiskLow, Word: "Small", Why: "It is small."}
		switch a {
		case model.Reach:
			r.Reach = x
		case model.Severity:
			r.Severity = x
		case model.Reversibility:
			x.Level, x.Word, x.Why = level, "One-way", "It drops a column."
			x.Evidence = []model.Evidence{{Kind: "read", Title: "The migration"}}
			r.Reversibility = x
		case model.Detectability:
			r.Detectability = x
		}
	}
	return r
}

func TestRiskFindingsComeFromTheWays(t *testing.T) {
	b := &model.Brief{Risk: riskAt(model.RiskHigh,
		model.Way{Change: "Keep the column for a release", Axis: model.Reversibility, Level: model.RiskLow, After: model.RiskLow},
		model.Way{Change: "Back it up first.", Axis: model.Reversibility, Level: model.RiskMedium, After: model.RiskMedium})}
	got := brief.RiskFindings(b)
	if len(got) != 2 || got[0].ID != "risk-reversibility-1" || got[1].ID != "risk-reversibility-2" {
		t.Fatalf("RiskFindings = %+v", got)
	}
	d := got[0]
	if d.Headline != "One-way" || d.Title != "Reversibility is high. It drops a column." || d.Question != brief.RiskQuestion || d.Risk != model.Reversibility {
		t.Errorf("finding = %+v", d)
	}
	if d.Detail != "One way to lower the risk: Keep the column for a release. It brings reversibility to low, and the change's overall risk to low." {
		t.Errorf("detail = %q", d.Detail)
	}
	if len(d.Options) != 3 || d.Options[0].Effect != model.Blocking || d.Options[0].Comment != "Keep the column for a release" ||
		d.Options[1].Effect != model.Ask || d.Options[1].Comment != d.Title || d.Options[2].Effect != model.Accept || d.Options[2].Comment != "" {
		t.Errorf("options = %+v", d.Options)
	}
	if len(d.Evidence) != 1 || d.Section != "" || len(d.Hot) != 0 {
		t.Errorf("evidence, section or hot lines = %+v", d)
	}
}

func TestNoRiskFindingsBelowMedium(t *testing.T) {
	for name, b := range map[string]*model.Brief{
		"no brief":   nil,
		"not scored": {},
		"low":        {Risk: riskAt(model.RiskLow, model.Way{Change: "x", Axis: model.Reach, Level: model.RiskLow})},
	} {
		if got := brief.RiskFindings(b); len(got) != 0 {
			t.Errorf("%s: RiskFindings = %+v, want none", name, got)
		}
	}
}

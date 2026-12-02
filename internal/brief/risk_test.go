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

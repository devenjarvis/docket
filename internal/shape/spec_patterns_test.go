package shape_test

import (
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/shape"
	"github.com/devenjarvis/docket/specs"
)

// retryRepo is the retry repo's base checkout.
func retryRepo() files {
	return files{
		"src/lib/retry.ts":        "export function retry() { return 1; }\n",
		"src/delivery/deliver.ts": tsImports("src/delivery/deliver.ts", "src/lib/retry.ts"),
	}
}

// retryChanged are the paths the retry repo's diff changes or adds.
var retryChanged = []string{"src/delivery/deliver.ts", "src/delivery/backoff.ts"}

// goodFlags is a brief whose one decision is "d1", with the good flags.
func goodFlags() *model.Brief {
	return &model.Brief{
		Decisions: []model.Decision{{ID: "d1", Title: "Backoff by hand"}},
		Shape: &model.Shape{Patterns: []model.Pattern{
			{
				Verdict:   model.Diverges,
				Title:     "Backoff written by hand",
				Where:     []string{"src/delivery/backoff.ts"},
				Precedent: []string{"src/lib/retry.ts"},
				Decision:  "d1",
			},
			{
				Verdict: model.NewWay,
				Title:   "Retry state in the database",
				Where:   []string{"src/delivery/deliver.ts"},
				Looked:  []string{"src/", "db/migrations/"},
			},
			{
				Verdict:   model.Follows,
				Title:     "Same delivery entry point",
				Where:     []string{"src/delivery/deliver.ts"},
				Precedent: []string{"src/lib/retry.ts"},
			},
		}},
	}
}

// changes are the spec's changes to the good flags, by their words.
var changes = map[string]func(p []model.Pattern){
	"the first flag's verdict set to 'maybe'":    func(p []model.Pattern) { p[0].Verdict = "maybe" },
	"the first flag's title set to empty":        func(p []model.Pattern) { p[0].Title = "" },
	"the first flag's where emptied":             func(p []model.Pattern) { p[0].Where = nil },
	"the first flag's where set to 'src/zzz.ts'": func(p []model.Pattern) { p[0].Where = []string{"src/zzz.ts"} },
	"the first flag's precedent emptied":         func(p []model.Pattern) { p[0].Precedent = nil },
	"the third flag's precedent emptied":         func(p []model.Pattern) { p[2].Precedent = nil },
	"the first flag's precedent set to 'src/payouts/retry.ts'": func(p []model.Pattern) {
		p[0].Precedent = []string{"src/payouts/retry.ts"}
	},
	"the first flag's precedent set to 'src/delivery/backoff.ts'": func(p []model.Pattern) {
		p[0].Precedent = []string{"src/delivery/backoff.ts"}
	},
	"the second flag's looked emptied": func(p []model.Pattern) { p[1].Looked = nil },
}

// patternWorld is the retry repo, a brief of flags, and the problems found.
type patternWorld struct {
	base     shape.Graph
	brief    *model.Brief
	problems []string
}

// newPatternWorld reads the retry repo's base checkout and holds the good
// flags, with the named change applied (none for "").
func newPatternWorld(t *testing.T, s *brine.Step, change string) *patternWorld {
	g, err := read(t, s, retryRepo())
	s.NoError(err)
	w := &patternWorld{base: g, brief: goodFlags()}
	if change != "" {
		apply, ok := changes[change]
		s.Assert(ok, "the test knows the change "+change)
		if ok {
			apply(w.brief.Shape.Patterns)
		}
	}
	return w
}

func (w *patternWorld) check() {
	w.problems = shape.CheckPatterns(w.brief, append([]string(nil), retryChanged...), w.base)
}

func (w *patternWorld) include(s *brine.Step, want string) {
	s.Assert(has(w.problems, want), "the problems include "+want+"; they are ["+strings.Join(w.problems, " | ")+"]")
}

// PATTERN-001: Good flags pass
func TestPATTERN_001(t *testing.T) {
	var w *patternWorld
	brine.Scenario(t, specs.PATTERN_001, "a528", brine.NewSteps().
		Given("the retry repo and the good flags", func(s *brine.Step) { w = newPatternWorld(t, s, "") }).
		When("the flags are checked", func(s *brine.Step) { w.check() }).
		Then("the number of problems is {n}", func(s *brine.Step) {
			s.Assert(len(w.problems) == s.Int("n"), "the problems are ["+strings.Join(w.problems, " | ")+"]")
		}))
}

// PATTERN-002: Flag problems
func TestPATTERN_002(t *testing.T) {
	brine.ScenarioRows(t, specs.PATTERN_002, "a22e", func(row *brine.RowSpec) *brine.Steps {
		var w *patternWorld
		return brine.NewSteps().
			Given("the retry repo and the good flags, with {change}", func(s *brine.Step) { w = newPatternWorld(t, s, s.Str("change")) }).
			When("the flags are checked", func(s *brine.Step) { w.check() }).
			Then("the problems include {problem}", func(s *brine.Step) { w.include(s, s.Str("problem")) })
	})
}

// PATTERN-003: Precedent problems
func TestPATTERN_003(t *testing.T) {
	brine.ScenarioRows(t, specs.PATTERN_003, "e3ec", func(row *brine.RowSpec) *brine.Steps {
		var w *patternWorld
		return brine.NewSteps().
			Given("the retry repo and the good flags, with {change}", func(s *brine.Step) { w = newPatternWorld(t, s, s.Str("change")) }).
			When("the flags are checked", func(s *brine.Step) { w.check() }).
			Then("the problems include {problem}", func(s *brine.Step) { w.include(s, s.Str("problem")) })
	})
}

// PATTERN-004: A new flag that looked nowhere
func TestPATTERN_004(t *testing.T) {
	var w *patternWorld
	brine.Scenario(t, specs.PATTERN_004, "7273", brine.NewSteps().
		Given("the retry repo and the good flags, with the second flag's looked emptied", func(s *brine.Step) {
			w = newPatternWorld(t, s, "the second flag's looked emptied")
		}).
		When("the flags are checked", func(s *brine.Step) { w.check() }).
		Then("the problems include {include}", func(s *brine.Step) { w.include(s, s.Str("include")) }))
}

// PATTERN-005: A link to a call that is not there
func TestPATTERN_005(t *testing.T) {
	var w *patternWorld
	brine.Scenario(t, specs.PATTERN_005, "0ca5", brine.NewSteps().
		Given("the retry repo and the good flags, with the first flag's decision set to {text}", func(s *brine.Step) {
			w = newPatternWorld(t, s, "")
			w.brief.Shape.Patterns[0].Decision = s.Str("text")
		}).
		When("the flags are checked", func(s *brine.Step) { w.check() }).
		Then("the problems include {include}", func(s *brine.Step) { w.include(s, s.Str("include")) }))
}

package model_test

import (
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

type parsedRef struct {
	owner, repo string
	number      int
	ok          bool
}

// PLAT-001: References that name a pull request
func TestPLAT_001(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_001, "e32a", func(row *brine.RowSpec) *brine.Steps {
		var text string
		var got parsedRef
		return brine.NewSteps().
			Given("the reference {text}", func(s *brine.Step) { text = s.Str("text") }).
			When("it is parsed", func(s *brine.Step) {
				got.owner, got.repo, got.number, got.ok = model.ParseRef(text)
			}).
			Then("it names owner {owner}, repository {repo} and number {number}", func(s *brine.Step) {
				s.Assert(got.ok, "the reference names a pull request")
				s.Equal(got.owner, s.Str("owner"))
				s.Equal(got.repo, s.Str("repo"))
				s.Equal(got.number, s.Int("number"))
			})
	})
}

// PLAT-002: References that are refused
func TestPLAT_002(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_002, "d41f", func(row *brine.RowSpec) *brine.Steps {
		var text string
		var got parsedRef
		return brine.NewSteps().
			Given("the reference {text}", func(s *brine.Step) { text = s.Str("text") }).
			When("it is parsed", func(s *brine.Step) {
				got.owner, got.repo, got.number, got.ok = model.ParseRef(text)
			}).
			Then("it is {text}", func(s *brine.Step) {
				s.Equal(s.Str("text"), "not a pull request")
				s.Assert(!got.ok, "the reference is not read as a pull request")
			})
	})
}

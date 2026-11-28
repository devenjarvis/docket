package config_test

import (
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/specs"
)

// READ-001: Picking the strategy for a repository
func TestREAD_001(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_001, "d748", func(row *brine.RowSpec) *brine.Steps {
		var c config.Config
		var got string
		return brine.NewSteps().
			Given("the global strategy is {global}", func(s *brine.Step) {
				c.Strategy = s.Str("global")
			}).
			And("repository {repository} has the strategy {own}", func(s *brine.Step) {
				c.Repos = map[string]config.Repo{s.Str("repository"): {Strategy: s.Str("own")}}
			}).
			When("the strategy for {repo} is looked up", func(s *brine.Step) {
				got = c.StrategyIn(s.Str("repo"))
			}).
			Then("it is {result}", func(s *brine.Step) {
				s.Equal(got, s.Str("result"))
			})
	})
}

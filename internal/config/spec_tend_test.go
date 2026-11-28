package config_test

import (
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/specs"
)

// TEND-025: Global mode and per-repository override
func TestTEND_025(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_025, "85ce", func(row *brine.RowSpec) *brine.Steps {
		var (
			c    config.Config
			mode string
		)
		return brine.NewSteps().
			Given("the global mode is {global}", func(s *brine.Step) { c.Tend = s.Str("global") }).
			And("repository {repository} has mode {repo}", func(s *brine.Step) {
				c.Repos = map[string]config.Repo{s.Str("repository"): {Tend: s.Str("repo")}}
			}).
			When("the mode for {repository} is read", func(s *brine.Step) { mode = c.TendIn(s.Str("repository")) }).
			Then("it is {mode}", func(s *brine.Step) { s.Equal(mode, s.Str("mode")) })
	})
}

package config_test

import (
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/specs"
)

// MINE-023: Settings resolve the mode for a repository
func TestMINE_023(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_023, "2a6b", func(row *brine.RowSpec) *brine.Steps {
		var c config.Config
		var mode string
		return brine.NewSteps().
			Given("the default self-review mode is {default} and {text} has its own mode {own}", func(s *brine.Step) {
				c = config.Config{SelfReview: s.Str("default")}
				if own := s.Str("own"); own != "" {
					c.Repos = map[string]config.Repo{s.Str("text"): {SelfReview: own}}
				}
			}).
			When("the mode for {repo} is worked out", func(s *brine.Step) {
				mode = c.SelfIn(s.Str("repo"))
			}).
			Then("the mode is {mode}", func(s *brine.Step) {
				s.Equal(mode, s.Str("mode"))
			})
	})
}

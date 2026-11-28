package acp_test

import (
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/acp"
	"github.com/devenjarvis/docket/specs"
)

// READ-007: Choosing the smallest model
func TestREAD_007(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_007, "8d07", func(row *brine.RowSpec) *brine.Steps {
		var models []acp.ModelInfo
		var chosen string
		return brine.NewSteps().
			Given("the agent offers the models {models}", func(s *brine.Step) {
				for _, m := range strings.Split(s.Str("models"), ", ") {
					models = append(models, acp.ModelInfo{ID: m, Name: m})
				}
			}).
			When("the smallest model is chosen", func(s *brine.Step) {
				id, ok := acp.Smallest(models)
				chosen = id
				if !ok {
					chosen = "none"
				}
			}).
			Then("it is {chosen}", func(s *brine.Step) {
				s.Equal(chosen, s.Str("chosen"))
			})
	})
}

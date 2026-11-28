package model_test

import (
	"strconv"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// READ-034: Fading
func TestREAD_034(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_034, "3564", func(row *brine.RowSpec) *brine.Steps {
		var r model.Rule
		var fading bool
		return brine.NewSteps().
			Given("a rule agreed {agreed} times and overridden {overrode} times", func(s *brine.Step) {
				a, o := s.Int("agreed"), s.Int("overrode")
				r = model.Rule{ID: "R01", Text: "x", Stats: model.RuleStats{Fired: a + o, Agreed: a, Overrode: o}}
			}).
			When("it is checked for fading", func(s *brine.Step) {
				fading = r.Fading()
			}).
			Then("fading is {fading}", func(s *brine.Step) {
				s.Equal(strconv.FormatBool(fading), s.Str("fading"))
			})
	})
}

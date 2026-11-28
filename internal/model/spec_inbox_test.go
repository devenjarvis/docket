package model_test

import (
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// INBOX-050: Reading a reference
func TestINBOX_050(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_050, "d170", func(row *brine.RowSpec) *brine.Steps {
		var ref, key string
		var ok bool
		return brine.NewSteps().
			Given("the reference {ref}", func(s *brine.Step) { ref = s.Str("ref") }).
			When("it is read", func(s *brine.Step) {
				owner, repo, n, good := model.ParseRef(ref)
				ok = good
				if good {
					key = model.Key(owner, repo, n)
				}
			}).
			Then("it is understood {ok}", func(s *brine.Step) {
				s.Equal(yesno(ok), s.Str("ok"))
			}).
			And("it names {key}", func(s *brine.Step) { s.Equal(key, s.Str("key")) })
	})
}

func yesno(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

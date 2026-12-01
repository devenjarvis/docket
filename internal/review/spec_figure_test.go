package review_test

import (
	"path/filepath"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// The FIG engine examples use the scripted agent of spec_brief_test.go: it
// writes the same brief on every try. The brief is the demo's for the pull
// request with every hand-drawn before and after and the context page taken
// out, so the only thing wrong with it is what the example puts in.

func plainDemoBrief(t *testing.T) *model.Brief {
	b := demoBrief(t)
	for i := range b.Decisions {
		b.Decisions[i].BeforeAfter = nil
	}
	b.Context = nil
	return b
}

func TestFIG_023(t *testing.T) {
	r := newScriptedRead(t)
	brine.Scenario(t, specs.FIG_023, "310a", brine.NewSteps().
		Given("an agent named {name} that writes, on every try, a brief whose decision {decision} has a before and after naming the recording {run}", func(s *brine.Step) {
			r.name, r.mode = s.Str("name"), "same"
			b := plainDemoBrief(t)
			found := false
			for i := range b.Decisions {
				if b.Decisions[i].ID == s.Str("decision") {
					b.Decisions[i].BeforeAfter = &model.BeforeAfter{Run: s.Str("run"), Title: "A case", Scenario: "A case."}
					found = true
				}
			}
			s.Assert(found, "the demo brief has decision "+s.Str("decision"))
			writeBrief(t, filepath.Join(r.dir, "rest.json"), b)
		}).
		When("the pull request is read", func(s *brine.Step) { r.run() }).
		Then("the agent is prompted {n} times", func(s *brine.Step) { s.Equal(len(r.prompts()), s.Int("n")) }).
		And("the review's status is {status}", func(s *brine.Step) { s.Equal(r.status(), s.Str("status")) }).
		And("its error contains {text}", func(s *brine.Step) { s.Contains(r.errText(), dqs(s.Str("text"))) }))
}

func TestFIG_024(t *testing.T) {
	r := newScriptedRead(t)
	brine.Scenario(t, specs.FIG_024, "a6e6", brine.NewSteps().
		Given("an agent named {name} that writes, on every try, a brief whose context has one fact with at {at}", func(s *brine.Step) {
			r.name, r.mode = s.Str("name"), "same"
			b := plainDemoBrief(t)
			b.Context = &model.Context{
				Title: "How webhook delivery works",
				Lede:  "What the change leans on.",
				Facts: []model.Fact{{Text: "A worker handles one event at a time.", At: s.Str("at")}},
			}
			writeBrief(t, filepath.Join(r.dir, "rest.json"), b)
		}).
		When("the pull request is read", func(s *brine.Step) { r.run() }).
		Then("the agent is prompted {n} times", func(s *brine.Step) { s.Equal(len(r.prompts()), s.Int("n")) }).
		And("the review's status is {status}", func(s *brine.Step) { s.Equal(r.status(), s.Str("status")) }).
		And("its error contains {text}", func(s *brine.Step) { s.Contains(r.errText(), dqs(s.Str("text"))) }))
}

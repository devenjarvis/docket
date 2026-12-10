package review_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// The FIG engine examples use the scripted agent of spec_brief_test.go: it
// writes the same brief on every try. The brief is the demo's for the pull
// request with the context page taken out (and any hand-drawn before and after
// the fixture still carries, dropped at the JSON level), so the only thing
// wrong with it is what the example puts in.

func plainDemoBrief(t *testing.T) *model.Brief {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "demo", "fixtures", "4127.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if ds, ok := m["decisions"].([]any); ok {
		for _, d := range ds {
			if dm, ok := d.(map[string]any); ok {
				delete(dm, "beforeAfter")
			}
		}
	}
	delete(m, "context")
	raw, err = json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var b model.Brief
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	return &b
}

func TestFIG_024(t *testing.T) {
	r := newScriptedRead(t)
	brine.Scenario(t, specs.FIG_024, "d825", brine.NewSteps().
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

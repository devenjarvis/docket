package review_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/specs"
)

// The RISK engine examples use the BRIEF spec's scripted read; the inbox
// examples use the INBOX spec's world around review.BuildInbox. A risk is
// written as brief.json writes it, "risk": {"level": ..., "why": ...}, and
// read back the same way, so these hold whatever Go types carry it.

// riskLevel reads a risk out of JSON: its level, or "not scored" when there
// is none that is low, medium or high.
func riskLevel(raw []byte) string {
	var doc struct {
		Risk *struct {
			Level string `json:"level"`
		} `json:"risk"`
	}
	_ = json.Unmarshal(raw, &doc)
	if doc.Risk != nil {
		switch doc.Risk.Level {
		case "low", "medium", "high":
			return doc.Risk.Level
		}
	}
	return "not scored"
}

// risk is the read review's risk.
func (r *scriptedRead) risk() string {
	if r.view == nil || r.view.Brief == nil {
		return ""
	}
	raw, _ := json.Marshal(r.view.Brief)
	return riskLevel(raw)
}

// setRisk gives a queue row a risk of level with why; "not scored" leaves it
// without one.
func setRisk(t *testing.T, r *review.Summary, level, why string) {
	t.Helper()
	if level == "not scored" {
		return
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["risk"] = map[string]any{"level": level, "why": why}
	raw, _ = json.Marshal(doc)
	var out review.Summary
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("setup: a row with risk %s: %v", level, err)
	}
	*r = out
}

// RISK-014: A brief sent back for its risk
func TestRISK_014(t *testing.T) {
	r := newScriptedRead(t)
	brine.Scenario(t, specs.RISK_014, "2d60", brine.NewSteps().
		Given("an agent that writes a brief whose risk has level {level}, then a brief with risk {risk}, why {why}", func(s *brine.Step) {
			r.mode = "fix"
			first := briefDoc(t, demoBrief(t))
			first["risk"] = map[string]any{"level": s.Str("level"), "why": "It drops a column."}
			writeDoc(t, filepath.Join(r.dir, "first.json"), first)
			rest := briefDoc(t, demoBrief(t))
			rest["risk"] = map[string]any{"level": s.Str("risk"), "why": s.Str("why")}
			writeDoc(t, filepath.Join(r.dir, "rest.json"), rest)
		}).
		When("the pull request is read", func(s *brine.Step) { r.run() }).
		Then("the agent is prompted {times} times", func(s *brine.Step) { s.Equal(len(r.prompts()), s.Int("times")) }).
		And("the second prompt contains {contains}", func(s *brine.Step) {
			p := r.prompts()
			s.Assert(len(p) >= 2, "a second prompt")
			if len(p) >= 2 {
				s.Contains(p[1], dqs(s.Str("contains")))
			}
		}).
		And("the review's status is {status}", func(s *brine.Step) { s.Equal(r.status(), s.Str("status")) }).
		And("its risk is {risk}", func(s *brine.Step) { s.Equal(r.risk(), s.Str("risk")) }))
}

// RISK-015: A brief with no risk is not sent back
func TestRISK_015(t *testing.T) {
	r := newScriptedRead(t)
	brine.Scenario(t, specs.RISK_015, "91dd", brine.NewSteps().
		Given("an agent that writes a brief with no risk", func(s *brine.Step) {
			r.mode = "same"
			doc := briefDoc(t, demoBrief(t))
			delete(doc, "risk")
			writeDoc(t, filepath.Join(r.dir, "rest.json"), doc)
		}).
		When("the pull request is read", func(s *brine.Step) { r.run() }).
		Then("the agent is prompted {times} times", func(s *brine.Step) { s.Equal(len(r.prompts()), s.Int("times")) }).
		And("the review's status is {status}", func(s *brine.Step) { s.Equal(r.status(), s.Str("status")) }).
		And("its risk is {risk}", func(s *brine.Step) { s.Equal(r.risk(), s.Str("risk")) }))
}

func thenRisk(b *inbox) func(s *brine.Step) {
	return func(s *brine.Step) { s.Equal(b.focus.Risk, s.Str("risk")) }
}

// RISK-018: Nothing to decide, but high risk
func TestRISK_018(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_018, "4380", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review by {author} in lane {lane} with no questions, an estimate of {minutes} minutes, the call {call}, the call why {callwhy} and risk {risk}, why {riskwhy}", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("author"), s.Str("lane"))
				r.Minutes = s.Int("minutes")
				withCall(r, s.Str("call"), s.Str("callwhy"))
				setRisk(t, r, s.Str("risk"), s.Str("riskwhy"))
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {group}", thenBand(b)).
			And("its button is {action}", thenButton(b)).
			And("its why line is {why}", thenWhy(b)).
			And("its row shows risk {risk}", thenRisk(b))
	})
}

// RISK-019: Contradicted claims still lead
func TestRISK_019(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.RISK_019, "9f64", brine.NewSteps().
		Given("a review by {author} in lane {lane} with no questions, an estimate of {minutes} minutes, the call why {callwhy} and risk {risk}, why {riskwhy}", func(s *brine.Step) {
			r := b.review("o/r#1", s.Str("author"), s.Str("lane"))
			r.Minutes = s.Int("minutes")
			withCall(r, "", s.Str("callwhy"))
			setRisk(t, r, s.Str("risk"), s.Str("riskwhy"))
		}).
		And("{contradicted} contradicted claims", func(s *brine.Step) { b.reviews[0].Contra = s.Int("contradicted") }).
		When("the inbox is built", built(b)).
		Then("its why line is {why}", thenWhy(b)))
}

// RISK-020: High risk on a review with questions
func TestRISK_020(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_020, "c375", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review by {author} in lane {lane} with {questions} questions, {answered} of them answered, the call why {callwhy} and risk {risk}, why {riskwhy}", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("author"), s.Str("lane"))
				r.Decisions, r.Answered = s.Int("questions"), s.Int("answered")
				withCall(r, "", s.Str("callwhy"))
				setRisk(t, r, s.Str("risk"), s.Str("riskwhy"))
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {group}", thenBand(b)).
			And("its why line is {why}", thenWhy(b))
	})
}

// RISK-021: Medium, low or not scored stays put
func TestRISK_021(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_021, "776e", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review by {author} in lane {lane} with no questions, an estimate of {minutes} minutes, the call {call}, the call why {callwhy} and risk {risk}", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("author"), s.Str("lane"))
				r.Minutes = s.Int("minutes")
				withCall(r, s.Str("call"), s.Str("callwhy"))
				setRisk(t, r, s.Str("risk"), "Some reason.")
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {group}", thenBand(b)).
			And("its button is {action}", thenButton(b)).
			And("its why line is {why}", thenWhy(b)).
			And("its row shows risk {risk}", thenRisk(b))
	})
}

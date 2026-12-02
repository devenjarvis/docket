package review_test

import (
	"path/filepath"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// The RISK engine examples use the BRIEF spec's scripted read; the inbox
// examples use the INBOX spec's world around review.BuildInbox.

// riskAxis is one axis of "the full risk": low, with a word, a why and one
// probe as evidence.
func riskAxis(axis string) *model.Axis {
	passed := true
	return &model.Axis{
		Level: model.RiskLow, Word: "Contained", Why: "The " + axis + " of this change is small.",
		Evidence: []model.Evidence{{Kind: "probe", Title: "Probe for " + axis, Command: "npm test", Output: "ok", Passed: &passed}},
	}
}

func riskFull() *model.Risk {
	return &model.Risk{
		Reach: riskAxis(model.Reach), Severity: riskAxis(model.Severity),
		Reversibility: riskAxis(model.Reversibility), Detectability: riskAxis(model.Detectability),
	}
}

// riskOf is a review's risk with the given overall level: every axis low but
// one at that level, or nil for "not scored". highs are filled in later.
func riskOf(overall string) *model.Risk {
	if overall == model.NotScored {
		return nil
	}
	r := riskFull()
	r.Reach.Level = overall
	r.Overall = overall
	return r
}

// riskHigh makes one axis of r high, with its why.
func riskHigh(r *model.Risk, axis, why string) {
	a := map[string]*model.Axis{
		model.Reach: r.Reach, model.Severity: r.Severity,
		model.Reversibility: r.Reversibility, model.Detectability: r.Detectability,
	}[axis]
	if a == nil {
		panic("no axis " + axis)
	}
	a.Level, a.Why = model.RiskHigh, why
}

// riskWithHighs is a high overall risk whose high axes are exactly those
// given (axis, why, axis, why...).
func riskWithHighs(pairs ...string) *model.Risk {
	r := riskFull()
	for i := 0; i+1 < len(pairs); i += 2 {
		riskHigh(r, pairs[i], pairs[i+1])
	}
	r.Overall = model.RiskHigh
	return r
}

func (r *scriptedRead) overall() string {
	if r.view == nil || r.view.Brief == nil {
		return ""
	}
	return model.Overall(r.view.Brief.Risk)
}

// RISK-014: A brief sent back for its risk
func TestRISK_014(t *testing.T) {
	r := newScriptedRead(t)
	brine.Scenario(t, specs.RISK_014, "0851", brine.NewSteps().
		Given("an agent that writes a brief whose risk leaves out detectability, then a brief with the full risk", func(s *brine.Step) {
			r.mode = "fix"
			first := demoBrief(t)
			first.Risk = riskFull()
			first.Risk.Detectability = nil
			writeBrief(t, filepath.Join(r.dir, "first.json"), first)
			rest := demoBrief(t)
			rest.Risk = riskFull()
			writeBrief(t, filepath.Join(r.dir, "rest.json"), rest)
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
		And("the review's status is {text}", func(s *brine.Step) { s.Equal(r.status(), s.Str("text")) }).
		And("its overall risk is {text}", func(s *brine.Step) { s.Equal(r.overall(), s.Str("text")) }))
}

// RISK-015: A brief with no risk is not sent back
func TestRISK_015(t *testing.T) {
	r := newScriptedRead(t)
	brine.Scenario(t, specs.RISK_015, "8508", brine.NewSteps().
		Given("an agent that writes a brief with no risk", func(s *brine.Step) {
			r.mode = "same"
			b := demoBrief(t)
			b.Risk = nil
			writeBrief(t, filepath.Join(r.dir, "rest.json"), b)
		}).
		When("the pull request is read", func(s *brine.Step) { r.run() }).
		Then("the agent is prompted {times} times", func(s *brine.Step) { s.Equal(len(r.prompts()), s.Int("times")) }).
		And("the review's status is {text}", func(s *brine.Step) { s.Equal(r.status(), s.Str("text")) }).
		And("its overall risk is {text}", func(s *brine.Step) { s.Equal(r.overall(), s.Str("text")) }))
}

func thenRisk(b *inbox) func(s *brine.Step) {
	return func(s *brine.Step) { s.Equal(b.focus.Risk, s.Str("risk")) }
}

// RISK-018: Nothing to decide, but high risk
func TestRISK_018(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_018, "7fb1", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		var overall string
		return brine.NewSteps().
			Given("a review by {text} in lane {lane} with no questions, an estimate of {minutes} minutes and overall risk {risk}", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("text"), s.Str("lane"))
				r.Minutes = s.Int("minutes")
				overall = s.Str("risk")
				r.Risk = riskOf(overall)
			}).
			And("its high axes are reversibility, why {why} and reach, why {why2}", func(s *brine.Step) {
				b.reviews[0].Risk = riskWithHighs(model.Reversibility, s.Str("why"), model.Reach, s.Str("why2"))
				b.reviews[0].Risk.Overall = overall
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {text}", func(s *brine.Step) { s.Equal(b.focus.Band, s.Str("text")) }).
			And("its button is {text}", func(s *brine.Step) { s.Equal(b.focus.Action, s.Str("text")) }).
			And("its why line is {text}", func(s *brine.Step) { s.Equal(b.focus.Why, s.Str("text")) }).
			And("its row shows risk {risk}", thenRisk(b))
	})
}

// RISK-019: Contradicted claims still lead
func TestRISK_019(t *testing.T) {
	b := newInbox()
	var overall string
	brine.Scenario(t, specs.RISK_019, "20ae", brine.NewSteps().
		Given("a review by {text} in lane {lane} with no questions, an estimate of {minutes} minutes and overall risk {risk}", func(s *brine.Step) {
			r := b.review("o/r#1", s.Str("text"), s.Str("lane"))
			r.Minutes = s.Int("minutes")
			overall = s.Str("risk")
			r.Risk = riskOf(overall)
		}).
		And("{contradicted} contradicted claims", func(s *brine.Step) { b.reviews[0].Contra = s.Int("contradicted") }).
		And("its high axes are severity, why {why}", func(s *brine.Step) {
			b.reviews[0].Risk = riskWithHighs(model.Severity, s.Str("why"))
			b.reviews[0].Risk.Overall = overall
		}).
		When("the inbox is built", built(b)).
		Then("its why line is {text}", func(s *brine.Step) { s.Equal(b.focus.Why, s.Str("text")) }))
}

// RISK-020: High risk on a review that already has a place
func TestRISK_020(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_020, "0f60", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		var overall string
		return brine.NewSteps().
			Given("a review by {text} in lane {lane} with {questions} questions, {answered} of them answered, and overall risk {risk}", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("text"), s.Str("lane"))
				r.Decisions, r.Answered = s.Int("questions"), s.Int("answered")
				overall = s.Str("risk")
				r.Risk = riskOf(overall)
			}).
			And("its high axes are detectability, why {why} and severity, why {why2}", func(s *brine.Step) {
				b.reviews[0].Risk = riskWithHighs(model.Detectability, s.Str("why"), model.Severity, s.Str("why2"))
				b.reviews[0].Risk.Overall = overall
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {group}", thenBand(b)).
			And("its why line is {why}", thenWhy(b))
	})
}

// RISK-021: Medium, low or not scored stays put
func TestRISK_021(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_021, "37f5", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review by {text} in lane {lane} with no questions, an estimate of {minutes} minutes and overall risk {risk}", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("text"), s.Str("lane"))
				r.Minutes = s.Int("minutes")
				r.Risk = riskOf(s.Str("risk"))
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {text}", func(s *brine.Step) { s.Equal(b.focus.Band, s.Str("text")) }).
			And("its button is {text}", func(s *brine.Step) { s.Equal(b.focus.Action, s.Str("text")) }).
			And("its why line is {text}", func(s *brine.Step) { s.Equal(b.focus.Why, s.Str("text")) }).
			And("its row shows risk {risk}", thenRisk(b))
	})
}

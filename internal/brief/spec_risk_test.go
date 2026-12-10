package brief_test

import (
	"encoding/json"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// The RISK spec's words, mapped onto brief.CheckRisk over the BRIEF spec's
// good brief, written as brief.json (see spec_brief_test.go). A risk is
// "risk": {"level": ..., "why": ...}.

// riskCheck is "the risk is checked".
type riskCheck struct {
	doc      obj
	b        *model.Brief
	problems []string
}

func (c *riskCheck) check(t *testing.T) {
	c.b = parsed(t, c.doc)
	c.problems = call(brief.CheckRisk, c.b, twoFileDiff())
}

// risk is the brief's risk once checked: its level, or "not scored" when it
// has none that is low, medium or high.
func (c *riskCheck) risk(s *brine.Step) string {
	raw, err := json.Marshal(c.b)
	s.NoError(err)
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

// RISK-001: No risk at all
func TestRISK_001(t *testing.T) {
	c := &riskCheck{}
	brine.Scenario(t, specs.RISK_001, "8ad5", brine.NewSteps().
		Given("a brief with no risk", func(s *brine.Step) {
			c.doc = goodBrief()
			delete(c.doc, "risk")
		}).
		When("the risk is checked", func(s *brine.Step) { c.check(t) }).
		Then("the number of problems is {n}", func(s *brine.Step) { s.Equal(len(c.problems), s.Int("n")) }).
		And("the risk is {risk}", func(s *brine.Step) { s.Equal(c.risk(s), s.Str("risk")) }))
}

// RISK-003: Rating problems
func TestRISK_003(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_003, "878e", func(row *brine.RowSpec) *brine.Steps {
		c := &riskCheck{}
		return brine.NewSteps().
			Given("a risk of level {level} with why {why}", func(s *brine.Step) {
				c.doc = goodBrief()
				c.doc["risk"] = obj{"level": s.Str("level"), "why": s.Str("why")}
			}).
			When("the risk is checked", func(s *brine.Step) { c.check(t) }).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, c.problems) }).
			And("the risk is {risk}", func(s *brine.Step) { s.Equal(c.risk(s), s.Str("risk")) })
	})
}

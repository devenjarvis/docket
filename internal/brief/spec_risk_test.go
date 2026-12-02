package brief_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// The RISK spec's words, mapped onto brief.CheckRisk, brief.Floors,
// brief.FloorOf, config.Config.FloorRules and the prompts.

// riskOneFile is "the one-file diff": a diff of db/migrations/0042.sql only.
func riskOneFile() []diff.File {
	return []diff.File{{Path: "db/migrations/0042.sql", Status: "modified", Additions: 1, Hunks: []diff.Hunk{{
		OldStart: 1, NewStart: 1,
		Lines: []diff.Line{{Kind: "+", New: 1, Text: "ALTER TABLE t DROP COLUMN last_status;"}},
	}}}}
}

// riskRename is a diff that renames old to path.
func riskRename(old, path string) []diff.File {
	return []diff.File{{Path: path, OldPath: old, Status: "renamed"}}
}

// riskChange is a diff that changes path.
func riskChange(path string) []diff.File {
	return []diff.File{{Path: path, Status: "modified", Additions: 1, Hunks: []diff.Hunk{{
		OldStart: 1, NewStart: 1,
		Lines: []diff.Line{{Kind: "+", New: 1, Text: "changed"}},
	}}}}
}

func riskProbe(axis string) model.Evidence {
	passed := true
	return model.Evidence{Kind: "probe", Title: "Probe for " + axis, Command: "go test ./probe", Output: "ok", Passed: &passed}
}

// riskAxis is one axis of "the full risk": low, with a word, a why and one
// probe as evidence.
func riskAxis(axis string) *model.Axis {
	return &model.Axis{
		Level:    model.RiskLow,
		Word:     "Contained",
		Why:      "The " + axis + " of this change is small.",
		Evidence: []model.Evidence{riskProbe(axis)},
	}
}

// riskFull is "the full risk".
func riskFull() *model.Risk {
	return &model.Risk{
		Reach:         riskAxis(model.Reach),
		Severity:      riskAxis(model.Severity),
		Reversibility: riskAxis(model.Reversibility),
		Detectability: riskAxis(model.Detectability),
	}
}

// riskBrief is a brief that holds the given risk (nil for "no risk").
func riskBrief(r *model.Risk) *model.Brief {
	b := goodBrief()
	b.Risk = r
	return b
}

// riskWithout drops one axis from a risk.
func riskWithout(r *model.Risk, axis string) {
	switch axis {
	case model.Reach:
		r.Reach = nil
	case model.Severity:
		r.Severity = nil
	case model.Reversibility:
		r.Reversibility = nil
	case model.Detectability:
		r.Detectability = nil
	default:
		panic("unknown axis " + axis)
	}
}

// riskWay is a valid way to lower reversibility.
func riskWay(level string) model.Way {
	return model.Way{Change: "Keep last_status for one release and drop it in a follow-up.", Axis: model.Reversibility, Level: level}
}

// riskCheck is "the risk is checked".
type riskCheck struct {
	b        *model.Brief
	floors   []model.FloorRule
	problems []string
}

func (c *riskCheck) check(files []diff.File) {
	c.problems = brief.CheckRisk(c.b, files, c.floors)
}

func (c *riskCheck) overall() string {
	if c.b == nil {
		return ""
	}
	return model.Overall(c.b.Risk)
}

// riskFloorWorld is "the floors are computed for a repository and a diff".
type riskFloorWorld struct {
	cfg    config.Config
	floors []model.FloorRule
}

func (w *riskFloorWorld) everyRepo(r model.FloorRule) { w.cfg.Floors = append(w.cfg.Floors, r) }

func (w *riskFloorWorld) forRepo(repo string, r model.FloorRule) {
	if w.cfg.Repos == nil {
		w.cfg.Repos = map[string]config.Repo{}
	}
	rp := w.cfg.Repos[repo]
	rp.Floors = append(rp.Floors, r)
	w.cfg.Repos[repo] = rp
}

func (w *riskFloorWorld) compute(repo string, files []diff.File) {
	w.floors = brief.Floors(files, w.cfg.FloorRules(repo))
}

func (w *riskFloorWorld) floorOf(axis string) string {
	level, _, _ := brief.FloorOf(w.floors, axis)
	return level
}

// RISK-001: No risk at all
func TestRISK_001(t *testing.T) {
	c := &riskCheck{}
	brine.Scenario(t, specs.RISK_001, "7098", brine.NewSteps().
		Given("a brief with no risk", func(s *brine.Step) { c.b = riskBrief(nil) }).
		When("the risk is checked against the one-file diff with no floors", func(s *brine.Step) { c.check(riskOneFile()) }).
		Then("the number of problems is {n}", func(s *brine.Step) {
			s.Equal(len(c.problems), s.Int("n"))
		}).
		And("the overall risk is {text}", func(s *brine.Step) { s.Equal(c.overall(), s.Str("text")) }))
}

// RISK-002: An axis left out
func TestRISK_002(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_002, "19a4", func(row *brine.RowSpec) *brine.Steps {
		c := &riskCheck{}
		return brine.NewSteps().
			Given("the full risk without {axis}", func(s *brine.Step) {
				r := riskFull()
				riskWithout(r, s.Str("axis"))
				c.b = riskBrief(r)
			}).
			When("the risk is checked against the one-file diff with no floors", func(s *brine.Step) { c.check(riskOneFile()) }).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, c.problems) })
	})
}

// RISK-003: Rating problems
func TestRISK_003(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_003, "8e6a", func(row *brine.RowSpec) *brine.Steps {
		c := &riskCheck{}
		return brine.NewSteps().
			Given("the full risk with reversibility's {change}", func(s *brine.Step) {
				r := riskFull()
				a := r.Reversibility
				switch s.Str("change") {
				case "level set to extreme":
					a.Level = "extreme"
				case "word set to blank spaces":
					a.Word = "   "
				case "why set to empty":
					a.Why = ""
				case "evidence removed":
					a.Evidence = nil
				default:
					panic("unknown change " + s.Str("change"))
				}
				c.b = riskBrief(r)
			}).
			When("the risk is checked against the one-file diff with no floors", func(s *brine.Step) { c.check(riskOneFile()) }).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, c.problems) })
	})
}

// RISK-004: Files alone are enough
func TestRISK_004(t *testing.T) {
	c := &riskCheck{}
	brine.Scenario(t, specs.RISK_004, "ea76", brine.NewSteps().
		Given("the full risk with reversibility's evidence removed and its files set to {text}", func(s *brine.Step) {
			r := riskFull()
			r.Reversibility.Evidence = nil
			r.Reversibility.Files = []string{s.Str("text")}
			c.b = riskBrief(r)
		}).
		When("the risk is checked against the one-file diff with no floors", func(s *brine.Step) { c.check(riskOneFile()) }).
		Then("the number of problems is {n}", func(s *brine.Step) {
			s.Equal(len(c.problems), s.Int("n"))
		}))
}

// RISK-005: Files an axis names
func TestRISK_005(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_005, "a195", func(row *brine.RowSpec) *brine.Steps {
		c := &riskCheck{}
		return brine.NewSteps().
			Given("the full risk with reach's files set to {path}", func(s *brine.Step) {
				r := riskFull()
				r.Reach.Files = []string{s.Str("path")}
				c.b = riskBrief(r)
			}).
			When("the risk is checked against a diff that renames {old} to {text}", func(s *brine.Step) {
				c.check(riskRename(s.Str("old"), s.Str("text")))
			}).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, c.problems) })
	})
}

// RISK-006: Overall risk
func TestRISK_006(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_006, "6f6f", func(row *brine.RowSpec) *brine.Steps {
		c := &riskCheck{}
		return brine.NewSteps().
			Given("the full risk with reach {reach}, severity {severity}, reversibility {reversibility} and detectability {detectability}", func(s *brine.Step) {
				r := riskFull()
				r.Reach.Level = s.Str("reach")
				r.Severity.Level = s.Str("severity")
				r.Reversibility.Level = s.Str("reversibility")
				r.Detectability.Level = s.Str("detectability")
				c.b = riskBrief(r)
			}).
			When("the risk is checked against the one-file diff with no floors", func(s *brine.Step) { c.check(riskOneFile()) }).
			Then("the overall risk is {overall}", func(s *brine.Step) { s.Equal(c.overall(), s.Str("overall")) })
	})
}

// RISK-007: Matching a glob
func TestRISK_007(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_007, "968f", func(row *brine.RowSpec) *brine.Steps {
		w := &riskFloorWorld{}
		return brine.NewSteps().
			Given("a floor rule for every repository: reversibility {reversibility} on {glob}, why {why}", func(s *brine.Step) {
				w.everyRepo(model.FloorRule{Axis: model.Reversibility, Level: s.Str("reversibility"), Glob: s.Str("glob"), Why: s.Str("why")})
			}).
			When("the floors are computed for {text} and a diff that changes {path}", func(s *brine.Step) {
				w.compute(s.Str("text"), riskChange(s.Str("path")))
			}).
			Then("the floor of reversibility is {floor}", func(s *brine.Step) {
				s.Equal(w.floorOf(model.Reversibility), s.Str("floor"))
			})
	})
}

// RISK-008: A renamed file matches by its old path
func TestRISK_008(t *testing.T) {
	w := &riskFloorWorld{}
	brine.Scenario(t, specs.RISK_008, "422c", brine.NewSteps().
		Given("a floor rule for every repository: reversibility {reversibility} on {text}, why {why}", func(s *brine.Step) {
			w.everyRepo(model.FloorRule{Axis: model.Reversibility, Level: s.Str("reversibility"), Glob: s.Str("text"), Why: s.Str("why")})
		}).
		When("the floors are computed for {text} and a diff that renames {renames} to {text2}", func(s *brine.Step) {
			w.compute(s.Str("text"), riskRename(s.Str("renames"), s.Str("text2")))
		}).
		Then("the floor of reversibility is {text}", func(s *brine.Step) {
			s.Equal(w.floorOf(model.Reversibility), s.Str("text"))
		}))
}

// RISK-009: Rules for every repository and for one
func TestRISK_009(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_009, "b794", func(row *brine.RowSpec) *brine.Steps {
		w := &riskFloorWorld{}
		return brine.NewSteps().
			Given("a floor rule for every repository: reversibility {reversibility} on {text}, why {why}", func(s *brine.Step) {
				w.everyRepo(model.FloorRule{Axis: model.Reversibility, Level: s.Str("reversibility"), Glob: s.Str("text"), Why: s.Str("why")})
			}).
			And("a floor rule for {text}: reversibility {reversibility} on {text2}, why {why}", func(s *brine.Step) {
				w.forRepo(s.Str("text"), model.FloorRule{Axis: model.Reversibility, Level: s.Str("reversibility"), Glob: s.Str("text2"), Why: s.Str("why")})
			}).
			And("a floor rule for {text}: severity {severity} on {text2}, why {why}", func(s *brine.Step) {
				w.forRepo(s.Str("text"), model.FloorRule{Axis: model.Severity, Level: s.Str("severity"), Glob: s.Str("text2"), Why: s.Str("why")})
			}).
			When("the floors are computed for {repo} and a diff that changes {changes}", func(s *brine.Step) {
				w.compute(s.Str("repo"), riskChange(s.Str("changes")))
			}).
			Then("the floor of reversibility is {reversibility}", func(s *brine.Step) {
				s.Equal(w.floorOf(model.Reversibility), s.Str("reversibility"))
			}).
			And("the floor of severity is {severity}", func(s *brine.Step) {
				s.Equal(w.floorOf(model.Severity), s.Str("severity"))
			})
	})
}

// RISK-010: Below the floor
//
// The full risk's reversibility also names the one changed file, so a row
// with no evidence is still rated on something (R2) and only the floor is in
// question (R6: files alone are not enough to go below a floor).
func TestRISK_010(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_010, "2927", func(row *brine.RowSpec) *brine.Steps {
		c := &riskCheck{}
		return brine.NewSteps().
			Given("the floor of reversibility is {text} from {text2}, why {why}", func(s *brine.Step) {
				c.floors = []model.FloorRule{{Axis: model.Reversibility, Level: s.Str("text"), Glob: s.Str("text2"), Why: s.Str("why")}}
			}).
			And("the full risk with reversibility {level}, the reason it is lower {reason}, and {evidence} pieces of evidence", func(s *brine.Step) {
				r := riskFull()
				a := r.Reversibility
				a.Level = s.Str("level")
				a.Below = s.Str("reason")
				a.Files = []string{"db/migrations/0042.sql"}
				a.Evidence = nil
				for i := 0; i < s.Int("evidence"); i++ {
					a.Evidence = append(a.Evidence, riskProbe(model.Reversibility))
				}
				if a.Level != model.RiskLow {
					// A medium or high overall risk needs a way to lower it
					// (R7); give one so only the floor is in question.
					r.Ways = []model.Way{riskWay(model.RiskLow)}
				}
				c.b = riskBrief(r)
			}).
			When("the risk is checked against the one-file diff with those floors", func(s *brine.Step) { c.check(riskOneFile()) }).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, c.problems) })
	})
}

// RISK-011: Ways to lower it, or none
func TestRISK_011(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_011, "a95c", func(row *brine.RowSpec) *brine.Steps {
		c := &riskCheck{}
		return brine.NewSteps().
			Given("the full risk with reversibility {level} and {ways} ways to lower it", func(s *brine.Step) {
				r := riskFull()
				r.Reversibility.Level = s.Str("level")
				for i := 0; i < s.Int("ways"); i++ {
					r.Ways = append(r.Ways, riskWay(model.RiskLow))
				}
				c.b = riskBrief(r)
			}).
			When("the risk is checked against the one-file diff with no floors", func(s *brine.Step) { c.check(riskOneFile()) }).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, c.problems) })
	})
}

// RISK-012: Problems with a way to lower it
func TestRISK_012(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_012, "efc4", func(row *brine.RowSpec) *brine.Steps {
		c := &riskCheck{}
		return brine.NewSteps().
			Given("the full risk with reversibility {reversibility} and one way to lower it with {change}", func(s *brine.Step) {
				r := riskFull()
				r.Reversibility.Level = s.Str("reversibility")
				w := riskWay(model.RiskLow)
				switch s.Str("change") {
				case "axis set to speed":
					w.Axis = "speed"
				case "level set to high":
					w.Level = model.RiskHigh
				case "level set to extreme":
					w.Level = "extreme"
				case "change set to blank spaces":
					w.Change = "   "
				default:
					panic("unknown change " + s.Str("change"))
				}
				r.Ways = []model.Way{w}
				c.b = riskBrief(r)
			}).
			When("the risk is checked against the one-file diff with no floors", func(s *brine.Step) { c.check(riskOneFile()) }).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, c.problems) })
	})
}

// RISK-013: Risk after
func TestRISK_013(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_013, "6b25", func(row *brine.RowSpec) *brine.Steps {
		c := &riskCheck{}
		var r *model.Risk
		return brine.NewSteps().
			Given("the full risk with reach {reach}, severity {severity}, reversibility {reversibility} and detectability {detectability}", func(s *brine.Step) {
				r = riskFull()
				r.Reach.Level = s.Str("reach")
				r.Severity.Level = s.Str("severity")
				r.Reversibility.Level = s.Str("reversibility")
				r.Detectability.Level = s.Str("detectability")
				c.b = riskBrief(r)
			}).
			And("a way to lower it that brings reversibility to {to}", func(s *brine.Step) {
				r.Ways = []model.Way{riskWay(s.Str("to"))}
			}).
			When("the risk is checked against the one-file diff with no floors", func(s *brine.Step) { c.check(riskOneFile()) }).
			Then("the way's risk after is {after}", func(s *brine.Step) {
				s.Assert(c.b.Risk != nil && len(c.b.Risk.Ways) == 1, "the risk keeps its one way")
				after := ""
				if c.b.Risk != nil && len(c.b.Risk.Ways) == 1 {
					after = c.b.Risk.Ways[0].After
				}
				s.Equal(after, s.Str("after"))
			})
	})
}

// riskPrompt writes the named prompt ("reading", "self", "critic" or
// "merge") with the given floors.
func riskPrompt(kind string, floors []model.FloorRule) string {
	switch kind {
	case "reading":
		return brief.Prompt(brief.PromptData{Workspace: readWS, RunCode: true, Floors: floors})
	case "self":
		return brief.Prompt(brief.PromptData{Workspace: readWS, RunCode: true, Self: true, Floors: floors})
	case "critic":
		return brief.CriticPrompt(brief.CriticData{Workspace: readWS, RunCode: true, Floors: floors})
	case "merge":
		return brief.MergePrompt(brief.MergeData{Workspace: readWS, Blind: "/w/blind/out/brief.json", Sighted: "/w/sighted/out/brief.json", RunCode: true, Floors: floors})
	}
	panic("unknown prompt " + kind)
}

func riskContains(s *brine.Step, prompt string) {
	want := s.Str("contains")
	s.Assert(strings.Contains(prompt, want), fmt.Sprintf("the prompt contains %q", want))
}

// RISK-016: Floors in the prompt
func TestRISK_016(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_016, "b3a0", func(row *brine.RowSpec) *brine.Steps {
		var floors []model.FloorRule
		var prompt string
		return brine.NewSteps().
			Given("the floor of reversibility is {text} from {text2}, why {why}", func(s *brine.Step) {
				floors = []model.FloorRule{{Axis: model.Reversibility, Level: s.Str("text"), Glob: s.Str("text2"), Why: s.Str("why")}}
			}).
			When("the {prompt} prompt is written with those floors", func(s *brine.Step) {
				prompt = riskPrompt(s.Str("prompt"), floors)
			}).
			Then("it contains {contains}", func(s *brine.Step) { riskContains(s, prompt) }).
			And("it contains {contains}", func(s *brine.Step) { riskContains(s, prompt) })
	})
}

// RISK-017: No floors apply
func TestRISK_017(t *testing.T) {
	var prompt string
	brine.Scenario(t, specs.RISK_017, "f0b5", brine.NewSteps().
		When("the {text} prompt is written with no floors", func(s *brine.Step) {
			prompt = riskPrompt(s.Str("text"), nil)
		}).
		Then("it contains {contains}", func(s *brine.Step) { riskContains(s, prompt) }).
		And("it contains {contains}", func(s *brine.Step) { riskContains(s, prompt) }))
}

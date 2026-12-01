package brief_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/specs"
)

var readWS = repo.Workspace{Dir: "/w", Head: "/w/head", Base: "/w/base", Scratch: "/w/scratch", Out: "/w/out"}

type finding struct {
	Title    string `json:"title"`
	Severity string `json:"severity,omitempty"`
}

// findingsFile is a lens's findings.json holding fs.
func findingsFile(fs []finding) []byte {
	b, _ := json.Marshal(map[string]any{"findings": fs})
	return b
}

// READ-008: A fenced findings file with an untitled and an odd finding
func TestREAD_008(t *testing.T) {
	var file []byte
	var leads []brief.Lead
	var err error
	brine.Scenario(t, specs.READ_008, "8c66", brine.NewSteps().
		Given("a findings file in a json code fence with findings titled {a} severity {asev}, {untitled} and {b} severity {bsev}", func(s *brine.Step) {
			body := findingsFile([]finding{
				{Title: s.Str("a"), Severity: s.Str("asev")},
				{Title: s.Str("untitled")},
				{Title: s.Str("b"), Severity: s.Str("bsev")},
			})
			file = []byte("```json\n" + string(body) + "\n```\n")
		}).
		When("the leads are parsed", func(s *brine.Step) {
			leads, err = brief.ParseLeads(file)
		}).
		Then("there are {leads} leads", func(s *brine.Step) {
			s.NoError(err)
			s.Equal(len(leads), s.Int("leads"))
		}).
		And("the second lead's severity is {severity}", func(s *brine.Step) {
			s.Assert(len(leads) >= 2, "a second lead")
			if len(leads) >= 2 {
				s.Equal(leads[1].Severity, s.Str("severity"))
			}
		}))
}

// READ-009: At most 8 leads from one lens
func TestREAD_009(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_009, "e15f", func(row *brine.RowSpec) *brine.Steps {
		var file []byte
		var leads []brief.Lead
		var err error
		return brine.NewSteps().
			Given("a findings file with {given} titled findings", func(s *brine.Step) {
				var fs []finding
				for i := 0; i < s.Int("given"); i++ {
					fs = append(fs, finding{Title: fmt.Sprintf("Finding %d", i+1), Severity: "high"})
				}
				file = findingsFile(fs)
			}).
			When("the leads are parsed", func(s *brine.Step) {
				leads, err = brief.ParseLeads(file)
			}).
			Then("there are {kept} leads", func(s *brine.Step) {
				s.NoError(err)
				s.Equal(len(leads), s.Int("kept"))
			})
	})
}

// READ-010: A findings file that is not JSON
func TestREAD_010(t *testing.T) {
	var file []byte
	var err error
	brine.Scenario(t, specs.READ_010, "1301", brine.NewSteps().
		Given("a findings file containing {containing}", func(s *brine.Step) {
			file = []byte(s.Str("containing"))
		}).
		When("the leads are parsed", func(s *brine.Step) {
			_, err = brief.ParseLeads(file)
		}).
		Then("the error starts with {prefix}", func(s *brine.Step) {
			s.Assert(err != nil, "an error")
			if err != nil {
				s.Assert(strings.HasPrefix(err.Error(), s.Str("prefix")), fmt.Sprintf("%q starts with %q", err.Error(), s.Str("prefix")))
			}
		}))
}

// READ-011: A decision naming a lens that did not run
func TestREAD_011(t *testing.T) {
	ran := map[string]bool{}
	var b model.Brief
	var problems []string
	brine.Scenario(t, specs.READ_011, "7e0a", brine.NewSteps().
		Given("the lenses {a} and {b} ran", func(s *brine.Step) {
			ran[s.Str("a")] = true
			ran[s.Str("b")] = true
		}).
		And("a brief with decision {d1} from lens {l1}, {d2} from lens {l2} and {d3} from no lens", func(s *brine.Step) {
			b.Decisions = []model.Decision{
				{ID: s.Str("d1"), Lens: s.Str("l1")},
				{ID: s.Str("d2"), Lens: s.Str("l2")},
				{ID: s.Str("d3")},
			}
		}).
		When("the brief's lenses are checked", func(s *brine.Step) {
			problems = brief.ValidateLenses(&b, ran)
		}).
		Then("there is {n} problem", func(s *brine.Step) {
			s.Equal(len(problems), s.Int("n"))
		}).
		And("it names the decision {decision} and the lens {lens}", func(s *brine.Step) {
			p := strings.Join(problems, "\n")
			s.Contains(p, s.Str("decision"))
			s.Contains(p, s.Str("lens"))
		}).
		And("it ends {ends}", func(s *brine.Step) {
			p := strings.Join(problems, "\n")
			s.Assert(strings.HasSuffix(p, s.Str("ends")), fmt.Sprintf("%q ends %q", p, s.Str("ends")))
		}))
}

// READ-012: A decision naming a lens when no lens ran
func TestREAD_012(t *testing.T) {
	ran := map[string]bool{}
	var b model.Brief
	var problems []string
	brine.Scenario(t, specs.READ_012, "181e", brine.NewSteps().
		Given("no lens ran", func(s *brine.Step) {}).
		And("a brief with decision {d} from lens {l}", func(s *brine.Step) {
			b.Decisions = []model.Decision{{ID: s.Str("d"), Lens: s.Str("l")}}
		}).
		When("the brief's lenses are checked", func(s *brine.Step) {
			problems = brief.ValidateLenses(&b, ran)
		}).
		Then("there is {n} problem", func(s *brine.Step) {
			s.Equal(len(problems), s.Int("n"))
		}).
		And("it names the decision {decision} and the lens {lens}", func(s *brine.Step) {
			p := strings.Join(problems, "\n")
			s.Contains(p, s.Str("decision"))
			s.Contains(p, s.Str("lens"))
		}).
		And("it ends {ends}", func(s *brine.Step) {
			p := strings.Join(problems, "\n")
			s.Assert(strings.HasSuffix(p, s.Str("ends")), fmt.Sprintf("%q ends %q", p, s.Str("ends")))
		}))
}

// writePrompt writes the named prompt ("reader", "lens", "critic" or "merge")
// with the standing instructions.
func writePrompt(kind, instructions string) string {
	switch kind {
	case "reader":
		return brief.Prompt(brief.PromptData{Workspace: readWS, RunCode: true, Instructions: instructions})
	case "lens":
		return brief.LensPrompt(brief.LensData{Workspace: readWS, Name: "Security", Text: "Look for injection.", File: "/w/lenses/security/findings.json", Instructions: instructions})
	case "critic":
		return brief.CriticPrompt(brief.CriticData{Workspace: readWS, RunCode: true, Instructions: instructions})
	case "merge":
		return brief.MergePrompt(brief.MergeData{Workspace: readWS, Blind: "/w/blind/out/brief.json", Sighted: "/w/sighted/out/brief.json", RunCode: true, Instructions: instructions})
	}
	panic("unknown prompt " + kind)
}

// READ-015: Instructions in each prompt
func TestREAD_015(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_015, "871b", func(row *brine.RowSpec) *brine.Steps {
		var instructions, prompt string
		return brine.NewSteps().
			Given("the standing instructions {instructions}", func(s *brine.Step) {
				instructions = s.Str("instructions")
			}).
			When("the {prompt} prompt is written", func(s *brine.Step) {
				prompt = writePrompt(s.Str("prompt"), instructions)
			}).
			Then("it contains {contains}", func(s *brine.Step) {
				s.Contains(prompt, s.Str("contains"))
			}).
			And("it contains {contains}", func(s *brine.Step) {
				s.Contains(prompt, s.Str("contains"))
			})
	})
}

// READ-016: No instructions, no section
func TestREAD_016(t *testing.T) {
	var prompt string
	brine.Scenario(t, specs.READ_016, "7ddf", brine.NewSteps().
		Given("no standing instructions", func(s *brine.Step) {}).
		When("the {prompt} prompt is written for a single read", func(s *brine.Step) {
			prompt = writePrompt(s.Str("prompt"), "")
		}).
		Then("it does not contain {text}", func(s *brine.Step) {
			s.Assert(!strings.Contains(prompt, s.Str("text")), "no "+s.Str("text"))
		}).
		And("it does not contain {text}", func(s *brine.Step) {
			s.Assert(!strings.Contains(prompt, s.Str("text")), "no "+s.Str("text"))
		}))
}

// READ-057: A decision naming a reader that does not exist
func TestREAD_057(t *testing.T) {
	var b model.Brief
	var problems []string
	brine.Scenario(t, specs.READ_057, "63cd", brine.NewSteps().
		Given("a merged brief with decision {d1} from {r1} and {d2} from {r2}", func(s *brine.Step) {
			b.Decisions = []model.Decision{
				{ID: s.Str("d1"), Readers: []string{s.Str("r1")}},
				{ID: s.Str("d2"), Readers: []string{s.Str("r2")}},
			}
		}).
		When("the brief's readers are checked", func(s *brine.Step) {
			problems = brief.ValidateReaders(&b)
		}).
		Then("there is {n} problem", func(s *brine.Step) {
			s.Equal(len(problems), s.Int("n"))
		}).
		And("it names the decision {decision} and the reader {reader}", func(s *brine.Step) {
			p := strings.Join(problems, "\n")
			s.Contains(p, s.Str("decision"))
			s.Contains(p, s.Str("reader"))
		}).
		And("it ends {ends}", func(s *brine.Step) {
			p := strings.Join(problems, "\n")
			s.Assert(strings.HasSuffix(p, s.Str("ends")), fmt.Sprintf("%q ends %q", p, s.Str("ends")))
		}))
}

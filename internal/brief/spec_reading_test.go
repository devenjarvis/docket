package brief_test

import (
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/specs"
)

var readWS = repo.Workspace{Dir: "/w", Head: "/w/head", Base: "/w/base", Scratch: "/w/scratch", Out: "/w/out"}

// writePrompt writes the named prompt (only "reader": the reading session's)
// with the standing instructions.
func writePrompt(s *brine.Step, kind, instructions string) string {
	s.Assert(kind == "reader", "a known prompt: "+kind)
	return brief.Prompt(brief.PromptData{Workspace: readWS, RunCode: true, Instructions: instructions})
}

// READ-015: Instructions in each prompt
func TestREAD_015(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_015, "d0fb", func(row *brine.RowSpec) *brine.Steps {
		var instructions, prompt string
		return brine.NewSteps().
			Given("the standing instructions {instructions}", func(s *brine.Step) {
				instructions = s.Str("instructions")
			}).
			When("the {prompt} prompt is written", func(s *brine.Step) {
				prompt = writePrompt(s, s.Str("prompt"), instructions)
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
	brine.Scenario(t, specs.READ_016, "0677", brine.NewSteps().
		Given("no standing instructions", func(s *brine.Step) {}).
		When("the {prompt} prompt is written", func(s *brine.Step) {
			prompt = writePrompt(s, s.Str("prompt"), "")
		}).
		Then("it does not contain {text}", func(s *brine.Step) {
			s.Assert(!strings.Contains(prompt, s.Str("text")), "no "+s.Str("text"))
		}))
}

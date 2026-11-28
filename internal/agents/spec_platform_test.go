package agents_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/agents"
	"github.com/devenjarvis/docket/specs"
)

func joined(as []agents.Agent, field func(agents.Agent) string) string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = field(a)
	}
	return strings.Join(out, "; ")
}

// PLAT-032: The known agents
func TestPLAT_032(t *testing.T) {
	var reg, listed []agents.Agent
	brine.Scenario(t, specs.PLAT_032, "20c2", brine.NewSteps().
		Given("Docket's agent registry", func(s *brine.Step) {
			reg = agents.Registry
		}).
		When("it is listed", func(s *brine.Step) {
			listed = append([]agents.Agent(nil), reg...)
		}).
		Then("the agent ids are {are}", func(s *brine.Step) {
			s.Equal(joined(listed, func(a agents.Agent) string { return a.ID }), s.Str("are"))
		}).
		And("the names are {are}", func(s *brine.Step) {
			s.Equal(joined(listed, func(a agents.Agent) string { return a.Name }), s.Str("are"))
		}).
		And("the commands are {are}", func(s *brine.Step) {
			s.Equal(joined(listed, func(a agents.Agent) string { return a.Command }), s.Str("are"))
		}))
}

// PLAT-033: Naming an agent command
func TestPLAT_033(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_033, "2b35", func(row *brine.RowSpec) *brine.Steps {
		var command, name string
		return brine.NewSteps().
			Given("the agent command {command}", func(s *brine.Step) { command = s.Str("command") }).
			When("it is named", func(s *brine.Step) { name = agents.DisplayName(command) }).
			Then("its display name is {name}", func(s *brine.Step) {
				s.Equal(name, s.Str("name"))
			})
	})
}

// PLAT-034: Detecting an agent
func TestPLAT_034(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_034, "e418", func(row *brine.RowSpec) *brine.Steps {
		on := map[string]bool{}
		var found []agents.Detected
		return brine.NewSteps().
			Given("a PATH that has {programs}", func(s *brine.Step) {
				for _, p := range strings.Split(s.Str("programs"), ";") {
					on[strings.TrimSpace(p)] = true
				}
			}).
			When("the agents are detected", func(s *brine.Step) {
				look := func(file string) (string, error) {
					if on[file] {
						return "/fake/bin/" + file, nil
					}
					return "", errors.New("not found: " + file)
				}
				found = agents.Detect(look, t.TempDir())
			}).
			Then("{text} is found {found} and ready {ready}", func(s *brine.Step) {
				var d agents.Detected
				ok := false
				for _, x := range found {
					if x.Name == s.Str("text") {
						d, ok = x, true
					}
				}
				s.Assert(ok, "an agent named "+s.Str("text"))
				s.Equal(fmt.Sprint(d.Found), s.Str("found"))
				s.Equal(fmt.Sprint(d.Ready), s.Str("ready"))
			})
	})
}

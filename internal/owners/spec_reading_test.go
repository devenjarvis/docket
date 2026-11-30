package owners_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/owners"
	"github.com/devenjarvis/docket/specs"
)

// codeowners builds a CODEOWNERS file from the spec's lines joined by sep.
func codeowners(lines, sep string) *owners.File {
	return owners.Parse(strings.Join(strings.Split(lines, sep), "\n") + "\n")
}

// READ-035: Owners of a path
func TestREAD_035(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_035, "80d4", func(row *brine.RowSpec) *brine.Steps {
		var f *owners.File
		var got []string
		return brine.NewSteps().
			Given("a CODEOWNERS file whose lines are {codeowners}, split at {sep}", func(s *brine.Step) {
				f = codeowners(s.Str("codeowners"), s.Str("sep"))
			}).
			When("the owners of {path} are looked up", func(s *brine.Step) {
				got = f.Owners(s.Str("path"))
			}).
			Then("they are {owners}", func(s *brine.Step) {
				s.Equal(strings.Join(got, " "), s.Str("owners"))
			})
	})
}

// READ-036: The reviewer's slice
func TestREAD_036(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_036, "5e68", func(row *brine.RowSpec) *brine.Steps {
		var f *owners.File
		var paths, mine []string
		var ok bool
		return brine.NewSteps().
			Given("a CODEOWNERS file whose lines are {lines}, split at {sep}", func(s *brine.Step) {
				f = codeowners(s.Str("lines"), s.Str("sep"))
			}).
			And("a pull request changing {a} and {b}", func(s *brine.Step) {
				paths = []string{s.Str("a"), s.Str("b")}
			}).
			When("the slice for {login} is taken", func(s *brine.Step) {
				mine, ok = f.Slice(paths, s.Str("login"), nil)
			}).
			Then("the slice is {slice}", func(s *brine.Step) {
				s.Equal(strings.Join(mine, ", "), s.Str("slice"))
			}).
			And("narrowing is {narrowed}", func(s *brine.Step) {
				s.Equal(strconv.FormatBool(ok), s.Str("narrowed"))
			})
	})
}

package diff_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/specs"
)

// changed is a modified file at path whose one hunk adds adds lines and
// removes removes, with Additions and Deletions to match.
func changed(path string, adds, removes int) diff.File {
	var lines []diff.Line
	for i := 1; i <= removes; i++ {
		lines = append(lines, diff.Line{Kind: "-", Old: i, Text: fmt.Sprintf("old line %d", i)})
	}
	for i := 1; i <= adds; i++ {
		lines = append(lines, diff.Line{Kind: "+", New: i, Text: fmt.Sprintf("new line %d", i)})
	}
	return diff.File{
		Path:      path,
		Status:    "modified",
		Hunks:     []diff.Hunk{{OldStart: 1, NewStart: 1, Lines: lines}},
		Additions: adds,
		Deletions: removes,
	}
}

// newWithHeader is a new file at path whose diff adds header as line n,
// with plain code on every other line up to n+3.
func newWithHeader(path, header string, n int) diff.File {
	var lines []diff.Line
	for i := 1; i <= n+3; i++ {
		text := fmt.Sprintf("var budget%d = %d", i, i)
		switch {
		case i == n:
			text = header
		case i == 1:
			text = "package api"
		}
		lines = append(lines, diff.Line{Kind: "+", New: i, Text: text})
	}
	return diff.File{
		Path:      path,
		Status:    "added",
		Hunks:     []diff.Hunk{{OldStart: 0, NewStart: 1, Lines: lines}},
		Additions: len(lines),
	}
}

// kindByPath is the shared outline for "a changed file <path>".
func kindByPath(row *brine.RowSpec) *brine.Steps {
	var f diff.File
	var kind string
	return brine.NewSteps().
		Given("a changed file {path}", func(s *brine.Step) { f = changed(s.Str("path"), 1, 1) }).
		When("its kind is worked out", func(s *brine.Step) { kind = diff.KindOf(f) }).
		Then("its kind is {kind}", func(s *brine.Step) { s.Equal(kind, s.Str("kind")) })
}

// sizeIs checks "the size is logic ..., tests ..., config and docs ...,
// generated ..., in all ...".
func sizeIs(s *brine.Step, sz diff.Size) {
	s.Equal(sz.Logic, s.Int("logic"))
	s.Equal(sz.Tests, s.Int("tests"))
	s.Equal(sz.Config, s.Int("config"))
	s.Equal(sz.Generated, s.Int("generated"))
	s.Equal(sz.Total, s.Int("total"))
}

// filesOfKind checks "the files of kind K are "a, b"": the paths of that
// kind, in diff order.
func filesOfKind(s *brine.Step, sz diff.Size) {
	s.Equal(strings.Join(sz.Files[s.Str("kind")], ", "), s.Str("paths"))
}

const sizeStep = "the size is logic {logic}, tests {tests}, config and docs {config}, generated {generated}, in all {total}"

// SIZE-001: Generated files and lockfiles by path
func TestSIZE_001(t *testing.T) {
	brine.ScenarioRows(t, specs.SIZE_001, "79d4", kindByPath)
}

// SIZE-002: A generated-code header near the top
func TestSIZE_002(t *testing.T) {
	brine.ScenarioRows(t, specs.SIZE_002, "3d92", func(row *brine.RowSpec) *brine.Steps {
		var f diff.File
		var kind string
		return brine.NewSteps().
			Given("a new file {file} whose diff adds {header} as line {line}", func(s *brine.Step) {
				f = newWithHeader(s.Str("file"), s.Str("header"), s.Int("line"))
			}).
			When("its kind is worked out", func(s *brine.Step) { kind = diff.KindOf(f) }).
			Then("its kind is {kind}", func(s *brine.Step) { s.Equal(kind, s.Str("kind")) })
	})
}

// SIZE-003: Tests by name and folder
func TestSIZE_003(t *testing.T) {
	brine.ScenarioRows(t, specs.SIZE_003, "9d35", kindByPath)
}

// SIZE-004: Config and docs
func TestSIZE_004(t *testing.T) {
	brine.ScenarioRows(t, specs.SIZE_004, "7583", kindByPath)
}

// SIZE-005: Logic
func TestSIZE_005(t *testing.T) {
	brine.ScenarioRows(t, specs.SIZE_005, "355b", kindByPath)
}

// SIZE-006: Lines and files of each kind
func TestSIZE_006(t *testing.T) {
	var files []diff.File
	var sz diff.Size
	brine.Scenario(t, specs.SIZE_006, "59c3", brine.NewSteps().
		Given("a diff where {a} adds {aAdds} lines and removes {aRemoves}, {b} adds {bAdds}, {c} adds {cAdds} and removes {cRemoves}, and {d} adds {dAdds} and removes {dRemoves}", func(s *brine.Step) {
			files = []diff.File{
				changed(s.Str("a"), s.Int("aAdds"), s.Int("aRemoves")),
				changed(s.Str("b"), s.Int("bAdds"), 0),
				changed(s.Str("c"), s.Int("cAdds"), s.Int("cRemoves")),
				changed(s.Str("d"), s.Int("dAdds"), s.Int("dRemoves")),
			}
		}).
		When("its size is worked out", func(s *brine.Step) { sz = diff.SizeOf(files) }).
		Then(sizeStep, func(s *brine.Step) { sizeIs(s, sz) }).
		And("the files of kind {kind} are {paths}", func(s *brine.Step) { filesOfKind(s, sz) }))
}

// SIZE-007: A binary file
func TestSIZE_007(t *testing.T) {
	var files []diff.File
	var sz diff.Size
	brine.Scenario(t, specs.SIZE_007, "d045", brine.NewSteps().
		Given("a diff where {binary} is a binary change and {text} adds {adds} line", func(s *brine.Step) {
			files = []diff.File{
				{Path: s.Str("binary"), Status: "modified", Binary: true},
				changed(s.Str("text"), s.Int("adds"), 0),
			}
		}).
		When("its size is worked out", func(s *brine.Step) { sz = diff.SizeOf(files) }).
		Then(sizeStep, func(s *brine.Step) { sizeIs(s, sz) }).
		And("the files of kind {kind} are {paths}", func(s *brine.Step) { filesOfKind(s, sz) }))
}

// SIZE-008: A renamed file goes by its new path
func TestSIZE_008(t *testing.T) {
	var files []diff.File
	var sz diff.Size
	brine.Scenario(t, specs.SIZE_008, "90a0", brine.NewSteps().
		Given("a diff that renames {from} to {to}, adding {adds} line and removing {removes}", func(s *brine.Step) {
			f := changed(s.Str("to"), s.Int("adds"), s.Int("removes"))
			f.OldPath = s.Str("from")
			f.Status = "renamed"
			files = []diff.File{f}
		}).
		When("its size is worked out", func(s *brine.Step) { sz = diff.SizeOf(files) }).
		Then(sizeStep, func(s *brine.Step) { sizeIs(s, sz) }))
}

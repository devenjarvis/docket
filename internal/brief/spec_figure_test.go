package brief_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// How the spec's words map to package brief:
//
//   - "the context is grounded" is brief.Ground with the diff of the term
//     "head files" and a read over the files that term lists.
//   - an excerpt is written as its lines joined by " / ".

// grounding is a brief, the two checkouts of the term "head files", and what
// brief.Ground said.
type grounding struct {
	b        *model.Brief
	files    map[string][]string // "side/path" → lines
	diff     []diff.File
	problems []string
}

func numbered(prefix string, n int) []string {
	var out []string
	for i := 1; i <= n; i++ {
		out = append(out, prefix+strconv.Itoa(i))
	}
	return out
}

func newGrounding() *grounding { return &grounding{b: goodBrief()} }

// headFiles is the spec's term: the head holds "a.go" (a1 to a20) and "b.go"
// (b1 to b3), the base holds "a.go" (old1, old2), and the diff changes "a.go"
// only.
func (g *grounding) headFiles() {
	g.files = map[string][]string{
		"head/a.go": numbered("a", 20),
		"head/b.go": numbered("b", 3),
		"base/a.go": numbered("old", 2),
	}
	hunk := diff.Hunk{OldStart: 1, NewStart: 1}
	for i, l := range numbered("old", 2) {
		hunk.Lines = append(hunk.Lines, diff.Line{Kind: "-", Old: i + 1, Text: l})
	}
	for i, l := range numbered("a", 20) {
		hunk.Lines = append(hunk.Lines, diff.Line{Kind: "+", New: i + 1, Text: l})
	}
	g.diff = []diff.File{{Path: "a.go", Status: "modified", Additions: 20, Deletions: 2, Hunks: []diff.Hunk{hunk}}}
}

// goodContext is the spec's term "good context".
func goodContext() *model.Context {
	return &model.Context{
		Title: "How it works",
		Path: []model.PathStep{
			{Label: "Queue"},
			{Label: "deliver()", Changed: true, At: "a.go:2"},
		},
		Facts: []model.Fact{{Text: "It retries.", At: "a.go:3-4"}},
	}
}

func (g *grounding) ground() {
	g.problems = brief.Ground(g.b, g.diff, func(side, path string) ([]string, bool) {
		lines, ok := g.files[side+"/"+path]
		return append([]string(nil), lines...), ok
	})
}

func step(c *model.Context, label string) *model.PathStep {
	for i := range c.Path {
		if c.Path[i].Label == label {
			return &c.Path[i]
		}
	}
	panic("no step " + label)
}

func excerptIs(s *brine.Step, e *model.Excerpt, path, side string, start int, lines string) {
	s.Assert(e != nil, "an excerpt")
	if e == nil {
		return
	}
	s.Equal(e.Path, path)
	s.Equal(e.Side, side)
	s.Equal(e.Start, start)
	s.Equal(strings.Join(e.Lines, " / "), lines)
}

func TestFIG_017(t *testing.T) {
	g := newGrounding()
	factQuotes := func(s *brine.Step) {
		n, path, side, start, lines := s.Int("fact"), s.Str("path"), s.Str("side"), s.Int("start"), s.Str("lines")
		ok := g.b.Context != nil && n >= 1 && n <= len(g.b.Context.Facts)
		s.Assert(ok, fmt.Sprintf("the context has a fact %d", n))
		if ok {
			excerptIs(s, g.b.Context.Facts[n-1].Excerpt, path, side, start, lines)
		}
	}
	brine.Scenario(t, specs.FIG_017, "7fa9", brine.NewSteps().
		Given("the head files", func(s *brine.Step) { g.headFiles() }).
		And("the good context with a second fact {text} with at {at}", func(s *brine.Step) {
			g.b.Context = goodContext()
			g.b.Context.Facts = append(g.b.Context.Facts, model.Fact{Text: s.Str("text"), At: s.Str("at")})
		}).
		When("the context is grounded", func(s *brine.Step) { g.ground() }).
		Then("the number of problems is {count}", func(s *brine.Step) { countIs(s, g.problems) }).
		And("step {step} quotes {path} on {side} from line {start}: {lines}", func(s *brine.Step) {
			label, path, side, start, lines := s.Str("step"), s.Str("path"), s.Str("side"), s.Int("start"), s.Str("lines")
			excerptIs(s, step(g.b.Context, label).Excerpt, path, side, start, lines)
		}).
		And("fact {fact} quotes {path} on {side} from line {start}: {lines}", factQuotes).
		And("fact {fact} quotes {path} on {side} from line {start}: {lines}", factQuotes))
}

func TestFIG_018(t *testing.T) {
	brine.ScenarioRows(t, specs.FIG_018, "1ced", func(row *brine.RowSpec) *brine.Steps {
		g := newGrounding()
		return brine.NewSteps().
			Given("the head files", func(s *brine.Step) { g.headFiles() }).
			And("the good context with fact {fact}'s at set to {at}", func(s *brine.Step) {
				g.b.Context = goodContext()
				g.b.Context.Facts[s.Int("fact")-1].At = s.Str("at")
			}).
			When("the context is grounded", func(s *brine.Step) { g.ground() }).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, g.problems) })
	})
}

// contextChanges maps each <change> of FIG-019 and FIG-020 to what it does to
// the good context.
var contextChanges = map[string]func(c *model.Context){
	// FIG-019
	"no path":                   func(c *model.Context) { c.Path = nil },
	"only the step 'deliver()'": func(c *model.Context) { c.Path = c.Path[1:] },
	"8 steps, the last one 'deliver()'": func(c *model.Context) {
		c.Path = stepsEndingInDeliver(c, 8)
	},
	"7 steps, the last one 'deliver()'": func(c *model.Context) {
		c.Path = stepsEndingInDeliver(c, 7)
	},
	"step 'deliver()' not changed":      func(c *model.Context) { step(c, "deliver()").Changed = false },
	"step 'deliver()' with no at":       func(c *model.Context) { step(c, "deliver()").At = "" },
	"step 'deliver()' with at 'b.go:1'": func(c *model.Context) { step(c, "deliver()").At = "b.go:1" },
	"step 'Queue' also changed, with at 'a.go:9'": func(c *model.Context) {
		q := step(c, "Queue")
		q.Changed, q.At = true, "a.go:9"
	},
	// FIG-020
	"fact 1 with no at and the source 'docs/runbook.md'": func(c *model.Context) {
		c.Facts[0].At, c.Facts[0].Source = "", "docs/runbook.md"
	},
	"a second fact 'Docs are silent.' with source 'PR #12'": func(c *model.Context) {
		c.Facts = append(c.Facts, model.Fact{Text: "Docs are silent.", Source: "PR #12"})
	},
	"a second fact 'Docs are silent.' with no at and no source": func(c *model.Context) {
		c.Facts = append(c.Facts, model.Fact{Text: "Docs are silent."})
	},
	"no facts": func(c *model.Context) { c.Facts = nil },
}

// stepsEndingInDeliver is a path of n steps: n-1 that are not changed and
// have no at, then the good context's "deliver()".
func stepsEndingInDeliver(c *model.Context, n int) []model.PathStep {
	deliver := *step(c, "deliver()")
	var out []model.PathStep
	for i := 1; i < n; i++ {
		out = append(out, model.PathStep{Label: "Step " + strconv.Itoa(i)})
	}
	return append(out, deliver)
}

func contextTable(t *testing.T, ex *brine.ExampleSpec, pin string) {
	brine.ScenarioRows(t, ex, pin, func(row *brine.RowSpec) *brine.Steps {
		g := newGrounding()
		return brine.NewSteps().
			Given("the head files", func(s *brine.Step) { g.headFiles() }).
			And("the good context with {change}", func(s *brine.Step) {
				g.b.Context = goodContext()
				f, ok := contextChanges[s.Str("change")]
				s.Assert(ok, "a known change: "+s.Str("change"))
				if ok {
					f(g.b.Context)
				}
			}).
			When("the context is grounded", func(s *brine.Step) { g.ground() }).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, g.problems) })
	})
}

func TestFIG_019(t *testing.T) { contextTable(t, specs.FIG_019, "9c46") }

func TestFIG_020(t *testing.T) { contextTable(t, specs.FIG_020, "314d") }

func TestFIG_021(t *testing.T) {
	g := newGrounding()
	brine.Scenario(t, specs.FIG_021, "55ba", brine.NewSteps().
		Given("the head files", func(s *brine.Step) { g.headFiles() }).
		And("a brief with no context", func(s *brine.Step) { g.b.Context = nil }).
		When("the context is grounded", func(s *brine.Step) { g.ground() }).
		Then("the number of problems is {count}", func(s *brine.Step) { countIs(s, g.problems) }))
}

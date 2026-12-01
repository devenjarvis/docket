package brief_test

import (
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/sides"
	"github.com/devenjarvis/docket/specs"
)

// How the spec's words map to package brief:
//
//   - "the brief's figures are filled in" is brief.Figures on the good brief
//     (spec_brief_test.go), with a load that knows the recordings the example
//     gives and answers fs.ErrNotExist for any other name, and a has that
//     knows the files the example puts in the out directory.
//   - a before and after "naming the recording NAME" sets BeforeAfter.Run; the
//     summaries the agent writes for each side are Before.Summary and
//     After.Summary; an image names its two screenshots in BeforeText and
//     AfterText.
//   - "the context is grounded" is brief.Ground with the diff of the term
//     "head files" and a read over the files that term lists.
//   - an output or an excerpt is written as its lines joined by " / "; a text
//     is compared line by line, so one trailing newline does not matter.

func figPrinted(text string) string { return strings.ReplaceAll(text, " / ", "\n") + "\n" }

func figShown(out string) string {
	return strings.Join(strings.Split(strings.TrimSuffix(out, "\n"), "\n"), " / ")
}

func figYesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func figRows(rs []model.TableRow) string {
	var out []string
	for _, r := range rs {
		mark := "same"
		if r.Changed {
			mark = "changed"
		}
		out = append(out, fmt.Sprintf("%s | %s | %s | %s", r.Label, r.Before, r.After, mark))
	}
	return strings.Join(out, "; ")
}

// figures is a brief, the recordings and out files beside it, and what
// brief.Figures said.
type figures struct {
	b          *model.Brief
	recordings map[string]*sides.Recording
	files      map[string]bool
	problems   []string
}

func newFigures() *figures {
	return &figures{b: goodBrief(), recordings: map[string]*sides.Recording{}, files: map[string]bool{}}
}

func (f *figures) decision(s *brine.Step, id string) *model.Decision {
	for i := range f.b.Decisions {
		if f.b.Decisions[i].ID == id {
			return &f.b.Decisions[i]
		}
	}
	s.Assert(false, "the good brief has decision "+id)
	return &model.Decision{}
}

// figure is a decision's before and after, or an empty one after saying it
// has none.
func (f *figures) figure(s *brine.Step, id string) *model.BeforeAfter {
	d := f.decision(s, id)
	s.Assert(d.BeforeAfter != nil, "decision "+id+" has a before and after")
	if d.BeforeAfter == nil {
		return &model.BeforeAfter{}
	}
	return d.BeforeAfter
}

func (f *figures) record(form, name, command, base string, baseExit int, head string, headExit int) {
	f.recordings[name] = &sides.Recording{
		Name: name, Form: form, Command: strings.Fields(command),
		Base: sides.Side{Output: figPrinted(base), Exit: baseExit},
		Head: sides.Side{Output: figPrinted(head), Exit: headExit},
	}
}

func (f *figures) fill() {
	f.problems = brief.Figures(f.b,
		func(name string) (*sides.Recording, error) {
			if r, ok := f.recordings[name]; ok {
				return r, nil
			}
			return nil, fmt.Errorf("recording %q: %w", name, fs.ErrNotExist)
		},
		func(file string) bool { return f.files[file] })
}

const figRecordingStep = "a {form} recording {name} where base printed {base} with exit {baseExit} and head printed {head} with exit {headExit}"

func (f *figures) givenRecording(s *brine.Step) {
	f.record(s.Str("form"), s.Str("name"), "probe", s.Str("base"), s.Int("baseExit"), s.Str("head"), s.Int("headExit"))
}

func TestFIG_011(t *testing.T) {
	f := newFigures()
	brine.Scenario(t, specs.FIG_011, "91b4", brine.NewSteps().
		Given("a brief whose decision {decision} has a before and after naming the recording {run}, titled {title} with scenario {scenario}", func(s *brine.Step) {
			f.decision(s, s.Str("decision")).BeforeAfter = &model.BeforeAfter{Run: s.Str("run"), Title: s.Str("title"), Scenario: s.Str("scenario")}
		}).
		And("a {form} recording {name} of the command {command} where base printed {base} with exit {baseExit} and head printed {head} with exit {headExit}", func(s *brine.Step) {
			f.record(s.Str("form"), s.Str("name"), s.Str("command"), s.Str("base"), s.Int("baseExit"), s.Str("head"), s.Int("headExit"))
		}).
		When("the brief's figures are filled in", func(s *brine.Step) { f.fill() }).
		Then("the number of problems is {count}", func(s *brine.Step) { countIs(s, f.problems) }).
		And("decision {decision}'s figure has kind {kind}, before text {before} and after text {after}", func(s *brine.Step) {
			kind, before, after := s.Str("kind"), s.Str("before"), s.Str("after")
			ba := f.figure(s, s.Str("decision"))
			s.Equal(ba.Kind, kind)
			s.Equal(figShown(ba.BeforeText), before)
			s.Equal(figShown(ba.AfterText), after)
		}).
		And("decision {decision}'s figure is measured {measured}", func(s *brine.Step) {
			want := s.Str("measured")
			s.Equal(figYesNo(f.figure(s, s.Str("decision")).Measured), want)
		}).
		And("decision {decision}'s figure has title {title} and scenario {scenario}", func(s *brine.Step) {
			title, scenario := s.Str("title"), s.Str("scenario")
			ba := f.figure(s, s.Str("decision"))
			s.Equal(ba.Title, title)
			s.Equal(ba.Scenario, scenario)
		}).
		And("decision {decision}'s figure has command {command}", func(s *brine.Step) {
			want := s.Str("command")
			s.Equal(f.figure(s, s.Str("decision")).Command, want)
		}))
}

func TestFIG_012(t *testing.T) {
	f := newFigures()
	contextFigure := func(s *brine.Step) *model.BeforeAfter {
		ok := f.b.Context != nil && f.b.Context.BeforeAfter != nil
		s.Assert(ok, "the context has a before and after")
		if !ok {
			return &model.BeforeAfter{}
		}
		return f.b.Context.BeforeAfter
	}
	summary := func(tl *model.Timeline) string {
		if tl == nil {
			return "(no timeline)"
		}
		return tl.Summary
	}
	brine.Scenario(t, specs.FIG_012, "d583", brine.NewSteps().
		Given("a brief whose context has a before and after naming the recording {run}, with scenario {scenario}, before summary {before} and after summary {after}", func(s *brine.Step) {
			f.b.Context = &model.Context{Title: "How it works", BeforeAfter: &model.BeforeAfter{
				Run: s.Str("run"), Scenario: s.Str("scenario"),
				Before: &model.Timeline{Summary: s.Str("before")},
				After:  &model.Timeline{Summary: s.Str("after")},
			}}
		}).
		And(figRecordingStep, f.givenRecording).
		When("the brief's figures are filled in", func(s *brine.Step) { f.fill() }).
		Then("the number of problems is {count}", func(s *brine.Step) { countIs(s, f.problems) }).
		And("the context's figure has before summary {before} and after summary {after}", func(s *brine.Step) {
			before, after := s.Str("before"), s.Str("after")
			ba := contextFigure(s)
			s.Equal(summary(ba.Before), before)
			s.Equal(summary(ba.After), after)
		}).
		And("the context's figure has max {max}", func(s *brine.Step) {
			want := float64(s.Int("max"))
			s.Equal(contextFigure(s).Max, want)
		}))
}

func TestFIG_013(t *testing.T) {
	brine.ScenarioRows(t, specs.FIG_013, "a217", func(row *brine.RowSpec) *brine.Steps {
		f := newFigures()
		return brine.NewSteps().
			Given("a brief whose decision {decision} has a before and after naming the recording {run} with scenario {scenario}", func(s *brine.Step) {
				f.decision(s, s.Str("decision")).BeforeAfter = &model.BeforeAfter{Run: s.Str("run"), Scenario: s.Str("scenario")}
			}).
			And(figRecordingStep, f.givenRecording).
			And(figRecordingStep, f.givenRecording).
			When("the brief's figures are filled in", func(s *brine.Step) { f.fill() }).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, f.problems) })
	})
}

func TestFIG_014(t *testing.T) {
	f := newFigures()
	brine.Scenario(t, specs.FIG_014, "974f", brine.NewSteps().
		Given("a brief whose decision {decision} has a table before and after with scenario {scenario}, marked measured, with rows {rows}", func(s *brine.Step) {
			ba := &model.BeforeAfter{Kind: "table", Scenario: s.Str("scenario"), Measured: true}
			for _, line := range strings.Split(s.Str("rows"), "; ") {
				cells := strings.Split(line, " | ")
				s.Assert(len(cells) == 4, "a row of label, before, after and a mark: "+line)
				if len(cells) == 4 {
					ba.Rows = append(ba.Rows, model.TableRow{Label: cells[0], Before: cells[1], After: cells[2], Changed: cells[3] == "marked changed"})
				}
			}
			f.decision(s, s.Str("decision")).BeforeAfter = ba
		}).
		When("the brief's figures are filled in", func(s *brine.Step) { f.fill() }).
		Then("the number of problems is {count}", func(s *brine.Step) { countIs(s, f.problems) }).
		And("decision {decision}'s figure is measured {measured}", func(s *brine.Step) {
			want := s.Str("measured")
			s.Equal(figYesNo(f.figure(s, s.Str("decision")).Measured), want)
		}).
		And("decision {decision}'s rows are {rows}", func(s *brine.Step) {
			want := s.Str("rows")
			s.Equal(figRows(f.figure(s, s.Str("decision")).Rows), want)
		}))
}

// handWritten maps each <figure> of FIG-015 to the before and after the
// agent wrote.
var handWritten = map[string]func() *model.BeforeAfter{
	"a table with scenario 'A case.' and the one row 'x, 1, 1'": func() *model.BeforeAfter {
		return &model.BeforeAfter{Kind: "table", Scenario: "A case.", Rows: []model.TableRow{{Label: "x", Before: "1", After: "1"}}}
	},
	"a text with scenario 'A case.', before 'same' and after 'same'": func() *model.BeforeAfter {
		return &model.BeforeAfter{Kind: "text", Scenario: "A case.", BeforeText: "same", AfterText: "same"}
	},
	"a timeline with scenario 'A case.' and one lane on each side": func() *model.BeforeAfter {
		return &model.BeforeAfter{
			Kind: "timeline", Scenario: "A case.", Unit: "s", Max: 5,
			Before: &model.Timeline{Summary: "Fast.", Lanes: []model.Lane{{Label: "w", Spans: []model.Span{{From: 0, To: 2, Label: "POST", Kind: "work"}}}}},
			After:  &model.Timeline{Summary: "Slow.", Lanes: []model.Lane{{Label: "w", Spans: []model.Span{{From: 0, To: 5, Label: "POST", Kind: "work"}}}}},
		}
	},
	"a text with no scenario, before 'a' and after 'b'": func() *model.BeforeAfter {
		return &model.BeforeAfter{Kind: "text", BeforeText: "a", AfterText: "b"}
	},
	"a text with scenario 'A case.', before 'a' and after 'b'": func() *model.BeforeAfter {
		return &model.BeforeAfter{Kind: "text", Scenario: "A case.", BeforeText: "a", AfterText: "b"}
	},
}

func TestFIG_015(t *testing.T) {
	brine.ScenarioRows(t, specs.FIG_015, "088d", func(row *brine.RowSpec) *brine.Steps {
		f := newFigures()
		return brine.NewSteps().
			Given("a brief whose decision {decision} has a hand-written before and after: {figure}", func(s *brine.Step) {
				make, ok := handWritten[s.Str("figure")]
				s.Assert(ok, "a known figure: "+s.Str("figure"))
				if ok {
					f.decision(s, s.Str("decision")).BeforeAfter = make()
				}
			}).
			When("the brief's figures are filled in", func(s *brine.Step) { f.fill() }).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, f.problems) })
	})
}

func TestFIG_016(t *testing.T) {
	brine.ScenarioRows(t, specs.FIG_016, "54ba", func(row *brine.RowSpec) *brine.Steps {
		f := newFigures()
		return brine.NewSteps().
			Given("the out directory holds the file {file}", func(s *brine.Step) { f.files[s.Str("file")] = true }).
			And("a brief whose decision {decision} has an image before and after with scenario {scenario} naming {before} and {after}", func(s *brine.Step) {
				f.decision(s, s.Str("decision")).BeforeAfter = &model.BeforeAfter{
					Kind: "image", Scenario: s.Str("scenario"), BeforeText: s.Str("before"), AfterText: s.Str("after"),
				}
			}).
			When("the brief's figures are filled in", func(s *brine.Step) { f.fill() }).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, f.problems) }).
			And("decision {decision}'s figure is measured {measured}", func(s *brine.Step) {
				want := s.Str("measured")
				s.Equal(figYesNo(f.figure(s, s.Str("decision")).Measured), want)
			})
	})
}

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

func TestFIG_022(t *testing.T) {
	brine.ScenarioRows(t, specs.FIG_022, "bab7", func(row *brine.RowSpec) *brine.Steps {
		var d brief.PromptData
		var prompt string
		return brine.NewSteps().
			Given("a review whose base is {base}, head {head} and out directory {out}, with Docket installed at {tool}", func(s *brine.Step) {
				d = brief.PromptData{
					Workspace: repo.Workspace{Dir: "/r", Base: s.Str("base"), Head: s.Str("head"), Scratch: "/r/scratch", Out: s.Str("out")},
					Tool:      s.Str("tool"),
				}
			}).
			When("the reading prompt is written with running code {code}", func(s *brine.Step) {
				d.RunCode = s.Str("code") == "on"
				prompt = brief.Prompt(d)
			}).
			Then("the prompt mentions {command} {mentioned}", func(s *brine.Step) {
				command, mentioned := s.Str("command"), s.Str("mentioned")
				s.Assert(mentioned == "yes" || mentioned == "no", "mentioned is yes or no: "+mentioned)
				s.Equal(figYesNo(strings.Contains(prompt, command)), mentioned)
			})
	})
}

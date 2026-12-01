package sides_test

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/sides"
	"github.com/devenjarvis/docket/specs"
)

// How the spec's words map to package sides:
//
//   - "the command C is recorded as NAME in the form FORM" is sides.Run with
//     C split into words the way a shell would (single quotes group).
//   - "a FORM recording NAME where base printed ... and head printed ..." is
//     a sides.Recording built by hand; "its figure is built" is sides.Figure.
//   - an output is written as its lines joined by " / " (the spec's term
//     "lines"): a side that printed "a / b" has the output "a\nb\n", and a
//     text is compared line by line, so one trailing newline does not matter.
//   - a name in single quotes stands for the name in double quotes.

func dq(s string) string { return strings.ReplaceAll(s, "'", `"`) }

func joined(problems []string) string { return strings.Join(problems, "; ") }

// printed is the output of a side the spec writes as lines joined by " / ".
func printed(text string) string { return strings.ReplaceAll(text, " / ", "\n") + "\n" }

// shown writes an output back the way the spec does.
func shown(out string) string {
	return strings.Join(strings.Split(strings.TrimSuffix(out, "\n"), "\n"), " / ")
}

// words splits a command line into its words; single quotes group.
func words(line string) []string {
	var out []string
	var cur strings.Builder
	quoted, any := false, false
	for _, r := range line {
		switch {
		case r == '\'':
			quoted = !quoted
			any = true
		case r == ' ' && !quoted:
			if any {
				out = append(out, cur.String())
				cur.Reset()
				any = false
			}
		default:
			cur.WriteRune(r)
			any = true
		}
	}
	if any {
		out = append(out, cur.String())
	}
	return out
}

// checkouts is a base checkout, a head checkout and an out directory.
type checkouts struct{ base, head, out string }

func newCheckouts(t *testing.T) checkouts {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := checkouts{base: filepath.Join(root, "base"), head: filepath.Join(root, "head"), out: filepath.Join(root, "out")}
	for _, d := range []string{c.base, c.head, c.out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func (c checkouts) record(command, name, form string) (*sides.Recording, error) {
	return sides.Run(context.Background(), sides.Options{
		Name: name, Form: form, Base: c.base, Head: c.head, Out: c.out,
		Command: words(command), Timeout: 30 * time.Second,
	})
}

// files counts the files under the out directory.
func (c checkouts) files() int {
	n := 0
	_ = filepath.WalkDir(c.out, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func recording(form, name, base string, baseExit int, head string, headExit int) *sides.Recording {
	return &sides.Recording{
		Name: name, Form: form, Command: []string{"probe"},
		Base: sides.Side{Output: printed(base), Exit: baseExit},
		Head: sides.Side{Output: printed(head), Exit: headExit},
	}
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func num(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }

// exits writes a figure's exit codes as the spec does: "none" or "0, 2".
func exits(codes []int) string {
	if len(codes) == 0 {
		return "none"
	}
	var out []string
	for _, c := range codes {
		out = append(out, strconv.Itoa(c))
	}
	return strings.Join(out, ", ")
}

// rows writes a table as "label | before | after | changed" joined by "; ".
func rows(rs []model.TableRow) string {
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

// lanes writes one side of a timeline as the spec does: each lane as
// "label: " then its spans ("span from-to kind label") and its marks
// ("mark at label") joined by ", ", or "empty"; lanes joined by "; ".
func lanes(tl *model.Timeline) string {
	if tl == nil {
		return "no timeline"
	}
	var out []string
	for _, l := range tl.Lanes {
		var items []string
		for _, sp := range l.Spans {
			items = append(items, strings.TrimSpace(fmt.Sprintf("span %s-%s %s %s", num(sp.From), num(sp.To), sp.Kind, sp.Label)))
		}
		for _, m := range l.Marks {
			items = append(items, strings.TrimSpace(fmt.Sprintf("mark %s %s", num(m.At), m.Label)))
		}
		if len(items) == 0 {
			items = []string{"empty"}
		}
		out = append(out, l.Label+": "+strings.Join(items, ", "))
	}
	return strings.Join(out, "; ")
}

// built is a recording and what sides.Figure made of it.
type built struct {
	rec      *sides.Recording
	fig      *model.BeforeAfter
	problems []string
}

func (b *built) given(s *brine.Step, form, name, base, baseExit, head, headExit string) {
	b.rec = recording(s.Str(form), s.Str(name), s.Str(base), s.Int(baseExit), s.Str(head), s.Int(headExit))
}

func (b *built) build() { b.fig, b.problems = sides.Figure(b.rec) }

// figure is the figure, or an empty one after saying there is none.
func (b *built) figure(s *brine.Step) *model.BeforeAfter {
	s.Assert(b.fig != nil, "a figure was built")
	if b.fig == nil {
		return &model.BeforeAfter{}
	}
	return b.fig
}

const recordingStep = "a {form} recording {name} where base printed {base} with exit {baseExit} and head printed {head} with exit {headExit}"

func TestFIG_001(t *testing.T) {
	var c checkouts
	var rec *sides.Recording
	var err error
	sideIs := func(s *brine.Step, side *sides.Side, dir string) {
		want := s.Str("printed") + " / " + dir
		s.NoError(err)
		s.Assert(rec != nil, "a recording")
		if rec != nil {
			s.Equal(shown(side.Output), want)
		}
	}
	brine.Scenario(t, specs.FIG_001, "fe78", brine.NewSteps().
		Given("a base checkout and a head checkout", func(s *brine.Step) { c = newCheckouts(t) }).
		When("the command {command} is recorded as {name} in the form {form}", func(s *brine.Step) {
			rec, err = c.record(s.Str("command"), s.Str("name"), s.Str("form"))
		}).
		Then("the base side printed {printed} and then the path of the base checkout", func(s *brine.Step) {
			var side *sides.Side
			if rec != nil {
				side = &rec.Base
			}
			sideIs(s, side, c.base)
		}).
		And("the head side printed {printed} and then the path of the head checkout", func(s *brine.Step) {
			var side *sides.Side
			if rec != nil {
				side = &rec.Head
			}
			sideIs(s, side, c.head)
		}).
		And("loading {name} from the out directory gives the command {command}", func(s *brine.Step) {
			want := words(s.Str("command"))
			got, lerr := sides.Load(c.out, s.Str("name"))
			s.NoError(lerr)
			s.Assert(got != nil, "a loaded recording")
			if got != nil {
				s.Equal(strings.Join(got.Command, "\x00"), strings.Join(want, "\x00"))
			}
		}))
}

func TestFIG_002(t *testing.T) {
	var c checkouts
	var rec *sides.Recording
	var err error
	exitIs := func(s *brine.Step, head bool) {
		want := s.Int("code")
		s.NoError(err)
		s.Assert(rec != nil, "a recording")
		if rec != nil {
			side := rec.Base
			if head {
				side = rec.Head
			}
			s.Equal(side.Exit, want)
		}
	}
	brine.Scenario(t, specs.FIG_002, "2554", brine.NewSteps().
		Given("a base checkout that holds a file {file} and a head checkout that does not", func(s *brine.Step) {
			c = newCheckouts(t)
			if err := os.WriteFile(filepath.Join(c.base, s.Str("file")), []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}).
		When("the command {command} is recorded as {name} in the form {form}", func(s *brine.Step) {
			rec, err = c.record(s.Str("command"), s.Str("name"), s.Str("form"))
		}).
		Then("the base side's exit code is {code}", func(s *brine.Step) { exitIs(s, false) }).
		And("the head side's exit code is {code}", func(s *brine.Step) { exitIs(s, true) }))
}

func TestFIG_003(t *testing.T) {
	brine.ScenarioRows(t, specs.FIG_003, "d0f1", func(row *brine.RowSpec) *brine.Steps {
		var c checkouts
		var err error
		return brine.NewSteps().
			Given("a base checkout and a head checkout", func(s *brine.Step) { c = newCheckouts(t) }).
			When("the command {command} is recorded as {name} in the form {form}", func(s *brine.Step) {
				_, err = c.record(s.Str("command"), s.Str("name"), s.Str("form"))
			}).
			Then("it is refused with {error}", func(s *brine.Step) {
				want := dq(s.Str("error"))
				s.Assert(err != nil, "an error")
				if err != nil {
					s.Equal(err.Error(), want)
				}
			}).
			And("the number of files under the out directory is {n}", func(s *brine.Step) {
				s.Equal(c.files(), s.Int("n"))
			})
	})
}

func TestFIG_004(t *testing.T) {
	var b built
	brine.Scenario(t, specs.FIG_004, "df45", brine.NewSteps().
		Given(recordingStep, func(s *brine.Step) { b.given(s, "form", "name", "base", "baseExit", "head", "headExit") }).
		When("its figure is built", func(s *brine.Step) { b.build() }).
		Then("the number of problems is {n}", func(s *brine.Step) {
			s.Assert(len(b.problems) == s.Int("n"), fmt.Sprintf("%d problems, got %q", s.Int("n"), b.problems))
		}).
		And("the figure's kind is {kind}", func(s *brine.Step) {
			want := s.Str("kind")
			s.Equal(b.figure(s).Kind, want)
		}).
		And("the figure is measured {measured}", func(s *brine.Step) {
			want := s.Str("measured")
			s.Equal(yesNo(b.figure(s).Measured), want)
		}).
		And("the before text is {before} and the after text is {after}", func(s *brine.Step) {
			before, after := s.Str("before"), s.Str("after")
			f := b.figure(s)
			s.Equal(shown(f.BeforeText), before)
			s.Equal(shown(f.AfterText), after)
		}).
		And("the figure's exit codes are {codes}", func(s *brine.Step) {
			want := s.Str("codes")
			s.Equal(exits(b.figure(s).Exits), want)
		}))
}

func TestFIG_005(t *testing.T) {
	var b built
	brine.Scenario(t, specs.FIG_005, "89dc", brine.NewSteps().
		Given(recordingStep, func(s *brine.Step) { b.given(s, "form", "name", "base", "baseExit", "head", "headExit") }).
		When("its figure is built", func(s *brine.Step) { b.build() }).
		Then("the number of problems is {n}", func(s *brine.Step) {
			s.Assert(len(b.problems) == s.Int("n"), fmt.Sprintf("%d problems, got %q", s.Int("n"), b.problems))
		}).
		And("the figure's exit codes are {codes}", func(s *brine.Step) {
			want := s.Str("codes")
			s.Equal(exits(b.figure(s).Exits), want)
		}))
}

// problemTable runs an outline whose Then reads the problems as a whole.
func problemTable(t *testing.T, ex *brine.ExampleSpec, pin string) {
	brine.ScenarioRows(t, ex, pin, func(row *brine.RowSpec) *brine.Steps {
		var b built
		return brine.NewSteps().
			Given(recordingStep, func(s *brine.Step) { b.given(s, "form", "name", "base", "baseExit", "head", "headExit") }).
			When("its figure is built", func(s *brine.Step) { b.build() }).
			Then("the problems are {problems}", func(s *brine.Step) {
				s.Equal(joined(b.problems), dq(s.Str("problems")))
			})
	})
}

func TestFIG_006(t *testing.T) { problemTable(t, specs.FIG_006, "c80b") }

func TestFIG_007(t *testing.T) {
	var b built
	brine.Scenario(t, specs.FIG_007, "19be", brine.NewSteps().
		Given(recordingStep, func(s *brine.Step) { b.given(s, "form", "name", "base", "baseExit", "head", "headExit") }).
		When("its figure is built", func(s *brine.Step) { b.build() }).
		Then("the number of problems is {n}", func(s *brine.Step) {
			s.Assert(len(b.problems) == s.Int("n"), fmt.Sprintf("%d problems, got %q", s.Int("n"), b.problems))
		}).
		And("the figure's kind is {kind}", func(s *brine.Step) {
			want := s.Str("kind")
			s.Equal(b.figure(s).Kind, want)
		}).
		And("the rows are {rows}", func(s *brine.Step) {
			want := s.Str("rows")
			s.Equal(rows(b.figure(s).Rows), want)
		}))
}

func TestFIG_008(t *testing.T) { problemTable(t, specs.FIG_008, "962a") }

func TestFIG_009(t *testing.T) {
	var b built
	brine.Scenario(t, specs.FIG_009, "d21d", brine.NewSteps().
		Given(recordingStep, func(s *brine.Step) { b.given(s, "form", "name", "base", "baseExit", "head", "headExit") }).
		When("its figure is built", func(s *brine.Step) { b.build() }).
		Then("the number of problems is {n}", func(s *brine.Step) {
			s.Assert(len(b.problems) == s.Int("n"), fmt.Sprintf("%d problems, got %q", s.Int("n"), b.problems))
		}).
		And("the figure's kind is {kind}", func(s *brine.Step) {
			want := s.Str("kind")
			s.Equal(b.figure(s).Kind, want)
		}).
		And("the figure's max is {max}", func(s *brine.Step) {
			want := float64(s.Int("max"))
			s.Equal(b.figure(s).Max, want)
		}).
		And("the base lanes are {lanes}", func(s *brine.Step) {
			want := s.Str("lanes")
			s.Equal(lanes(b.figure(s).Before), want)
		}).
		And("the head lanes are {lanes}", func(s *brine.Step) {
			want := s.Str("lanes")
			s.Equal(lanes(b.figure(s).After), want)
		}))
}

func TestFIG_010(t *testing.T) { problemTable(t, specs.FIG_010, "d6a3") }

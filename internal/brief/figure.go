package brief

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/sides"
)

// Figures settles every before and after in b, each decision's in order and
// then the context's, and returns the problems. One that names a recording
// (BeforeAfter.Run) is replaced by the recording's figure, keeping the
// agent's title, scenario and each side's summary. One that does not is
// marked reasoned, with its table's changed rows worked out, unless it is an
// image whose two files exist. load finds a recording by name; has reports
// whether a file is in the out directory. Call it before Validate.
func Figures(b *model.Brief, load func(name string) (*sides.Recording, error), has func(file string) bool) []string {
	var problems []string
	for i := range b.Decisions {
		if ba := b.Decisions[i].BeforeAfter; ba != nil {
			problems = append(problems, settle("decision "+b.Decisions[i].ID, ba, load, has)...)
		}
	}
	if b.Context != nil && b.Context.BeforeAfter != nil {
		problems = append(problems, settle("context", b.Context.BeforeAfter, load, has)...)
	}
	return problems
}

// settle fills in one before and after and returns its problems, each
// starting with where it sits.
func settle(where string, ba *model.BeforeAfter, load func(string) (*sides.Recording, error), has func(string) bool) []string {
	var problems []string
	bad := func(format string, a ...any) { problems = append(problems, where+": "+fmt.Sprintf(format, a...)) }
	// Only Docket says a figure is measured.
	ba.Measured = false
	if strings.TrimSpace(ba.Scenario) == "" {
		bad("the before and after has no scenario: name the exact case shown, in one sentence")
	}
	if ba.Run != "" {
		var r *sides.Recording
		if load != nil {
			r, _ = load(ba.Run)
		}
		if r == nil {
			bad("there is no recording %q: run the sides command first and use the name you gave it", ba.Run)
			return problems
		}
		fig, probs := sides.Figure(r)
		for _, p := range probs {
			bad("%s", p)
		}
		if fig == nil {
			return problems
		}
		// The recording is found by the name the brief gave it.
		fig.Run = ba.Run
		fig.Title, fig.Scenario = ba.Title, ba.Scenario
		if fig.Before != nil && ba.Before != nil {
			fig.Before.Summary = ba.Before.Summary
		}
		if fig.After != nil && ba.After != nil {
			fig.After.Summary = ba.After.Summary
		}
		*ba = *fig
		return problems
	}
	// Written by hand: nothing ran, so there is no command and no exit code.
	ba.Command, ba.Exits = "", nil
	switch ba.Kind {
	case "image":
		if ba.BeforeText == "" || ba.AfterText == "" {
			bad("an image before and after needs a screenshot of each side")
			break
		}
		there := true
		for i, file := range []string{ba.BeforeText, ba.AfterText} {
			if i == 1 && file == ba.BeforeText {
				break
			}
			if has == nil || !has(file) {
				bad("the image %q is not in the out directory", file)
				there = false
			}
		}
		ba.Measured = there
	case "timeline":
		bad("a timeline comes from a recording: run the sides command with --as timeline, or use a table")
	case "table":
		changed := false
		for i := range ba.Rows {
			r := &ba.Rows[i]
			r.Changed = r.Before != r.After
			changed = changed || r.Changed
		}
		// Validate reports a table with no rows.
		if len(ba.Rows) > 0 && !changed {
			bad("the table shows no difference between base and head")
		}
	case "text":
		// Validate reports a text with neither side.
		if (ba.BeforeText != "" || ba.AfterText != "") && strings.TrimRight(ba.BeforeText, "\r\n") == strings.TrimRight(ba.AfterText, "\r\n") {
			bad("the two texts are the same, so they show no change")
		}
	}
	return problems
}

// maxQuote is how many lines one At may quote.
const maxQuote = 12

// Ground checks the context page against the code and copies the lines each
// step's and fact's At names into its Excerpt. read returns the lines of a
// file in the "head" or the "base" checkout, and false when it is not there.
// A brief with no context has no problems.
func Ground(b *model.Brief, files []diff.File, read func(side, path string) ([]string, bool)) []string {
	c := b.Context
	if c == nil {
		return nil
	}
	var problems []string
	bad := func(format string, a ...any) { problems = append(problems, "context: "+fmt.Sprintf(format, a...)) }

	if n := len(c.Path); n == 1 || n > 7 {
		bad("the path has %d step%s: give 2 to 7, or leave the path out", n, plural(n))
	}
	changed := false
	for _, s := range c.Path {
		changed = changed || s.Changed
	}
	if len(c.Path) > 0 && !changed {
		bad("no step of the path is marked changed: mark each step this change touches")
	}
	for i := range c.Path {
		s := &c.Path[i]
		s.Excerpt = nil
		if strings.TrimSpace(s.At) == "" {
			if s.Changed {
				bad("step %q is marked changed but has no at", s.Label)
			}
			continue
		}
		ex, path, problem := quote(s.At, read)
		if problem != "" {
			bad("step %q: %s", s.Label, problem)
			continue
		}
		if _, ok := diff.Find(files, path); s.Changed && !ok {
			bad("step %q is marked changed, but %q is not a file in the diff", s.Label, path)
			continue
		}
		s.Excerpt = ex
	}

	pointed := false
	for _, f := range c.Facts {
		pointed = pointed || strings.TrimSpace(f.At) != ""
	}
	if !pointed {
		bad("no fact points at code: give at least one fact an at")
	}
	for i := range c.Facts {
		f := &c.Facts[i]
		f.Excerpt = nil
		if strings.TrimSpace(f.At) == "" {
			if strings.TrimSpace(f.Source) == "" {
				bad("fact %d has neither an at nor a source", i+1)
			}
			continue
		}
		ex, _, problem := quote(f.At, read)
		if problem != "" {
			bad("fact %d: %s", i+1, problem)
			continue
		}
		f.Excerpt = ex
	}
	return problems
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// quote copies the lines at names. It returns the path at names once that
// much of it can be read, and the problem when the lines cannot be copied.
func quote(at string, read func(side, path string) ([]string, bool)) (ex *model.Excerpt, path, problem string) {
	at = strings.TrimSpace(at)
	side, rest := "head", at
	if r, ok := strings.CutPrefix(at, "base:"); ok {
		side, rest = "base", r
	}
	noLine := fmt.Sprintf("%q names no line: write path:line or path:start-end", at)
	i := strings.LastIndex(rest, ":")
	if i <= 0 {
		return nil, "", noLine
	}
	path = rest[:i]
	first, last, isRange := strings.Cut(rest[i+1:], "-")
	start, err := strconv.Atoi(first)
	end := start
	if err == nil && isRange {
		end, err = strconv.Atoi(last)
	}
	if err != nil || start < 1 || end < start {
		return nil, path, noLine
	}
	if n := end - start + 1; n > maxQuote {
		return nil, path, fmt.Sprintf("%q quotes %d lines: quote at most %d", at, n, maxQuote)
	}
	var lines []string
	ok := false
	if read != nil {
		lines, ok = read(side, path)
	}
	if !ok {
		return nil, path, fmt.Sprintf("%q is not in the %s checkout", path, side)
	}
	if end > len(lines) {
		return nil, path, fmt.Sprintf("%q is past the end of the file, which has %d line%s", at, len(lines), plural(len(lines)))
	}
	return &model.Excerpt{Path: path, Side: side, Start: start, Lines: append([]string(nil), lines[start-1:end]...)}, path, ""
}

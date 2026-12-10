package brief

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
)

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

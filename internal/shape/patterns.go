package shape

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/devenjarvis/docket/internal/model"
)

var verdicts = []string{model.Follows, model.Diverges, model.NewWay}

// CheckPatterns returns every problem with a brief's pattern flags, each
// starting with "patterns", in the order of the flags. changed are the
// paths the diff changes, adds or deletes; a precedent must be a file in
// the base checkout (base.Dir). A brief with no flags has none. When
// base.Dir is empty (the base checkout could not be read) precedents are
// not looked up.
func CheckPatterns(b *model.Brief, changed []string, base Graph) []string {
	if b == nil || b.Shape == nil {
		return nil
	}
	decisions := map[string]bool{}
	for _, d := range b.Decisions {
		decisions[d.ID] = true
	}
	var probs []string
	for i, p := range b.Shape.Patterns {
		title := strings.TrimSpace(p.Title)
		name := fmt.Sprintf("patterns[%d]", i)
		if title == "" {
			probs = append(probs, name+" has no title")
		} else {
			name = fmt.Sprintf("patterns: '%s'", title)
		}
		bad := func(format string, a ...any) { probs = append(probs, name+fmt.Sprintf(format, a...)) }

		if !slices.Contains(verdicts, p.Verdict) {
			bad(": verdict must be follows, diverges or new, not '%s'", p.Verdict)
		}
		if len(p.Where) == 0 {
			bad(" names no changed file")
		}
		for _, w := range p.Where {
			if !slices.Contains(changed, w) {
				bad(": '%s' is not in the diff", w)
			}
		}
		switch p.Verdict {
		case model.Diverges:
			if len(p.Precedent) == 0 {
				bad(" diverges from nothing: name the files it was compared against")
			}
		case model.Follows:
			if len(p.Precedent) == 0 {
				bad(" follows nothing: name the file that does the same thing")
			}
		case model.NewWay:
			if len(p.Looked) == 0 {
				bad(" is new but says nowhere it looked")
			}
		}
		if base.Dir != "" {
			for _, f := range p.Precedent {
				if !isFile(base.Dir, f) {
					bad(": precedent '%s' is not a file at base", f)
				}
			}
		}
		if p.Decision != "" && !decisions[p.Decision] {
			bad(" links decision '%s', which is not in the brief", p.Decision)
		}
	}
	return probs
}

// isFile says a slash path names a regular file inside the checkout dir;
// absolute paths and paths leaving the checkout are not.
func isFile(dir, file string) bool {
	p := path.Clean(file)
	if file == "" || path.IsAbs(p) || filepath.IsAbs(file) || p == ".." || strings.HasPrefix(p, "../") || p == "." {
		return false
	}
	fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(p)))
	return err == nil && fi.Mode().IsRegular()
}

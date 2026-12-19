package shape

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/devenjarvis/docket/internal/model"
)

var (
	pathKinds   = []string{model.KindEntry, model.KindModule, model.KindWorker}
	unseenKinds = []string{model.KindTable, model.KindQueue, model.KindCache, model.KindOutside}
	lanes       = []string{model.LaneIn, model.LaneLogic, model.LaneStores}
	statuses    = []string{model.StatusSame, model.StatusNew, model.StatusChanged, model.StatusRemoved}
	lineKinds   = []string{"calls", "reads", "writes", "publishes"}
)

// Check returns every problem with the agent's shape, each starting with
// "shape: ", in the order the shape is read: groups, then inferred lines.
// Citations are read from the graphs' checkouts. A nil shape has none.
func Check(s *model.Shape, base, head Graph) []string {
	if s == nil {
		return nil
	}
	v := newView(base, head)
	var probs []string
	bad := func(format string, a ...any) { probs = append(probs, "shape: "+fmt.Sprintf(format, a...)) }

	named := map[string]bool{}
	for i, g := range s.Groups {
		name := strings.TrimSpace(g.Name)
		if name == "" {
			bad("groups[%d] has no name", i)
			continue
		}
		if named[name] {
			bad("group '%s' is named twice", name)
			continue
		}
		named[name] = true
		if slices.Contains(v.names, name) {
			bad("group '%s' has the name of a module: name the group something else", name)
		}
		if len(g.Paths) > 0 {
			if g.Kind != "" && !slices.Contains(pathKinds, g.Kind) {
				bad("group '%s' kind must be entry point, module or worker process, not '%s'", name, g.Kind)
			}
			if !v.anyMatch(g.Paths) {
				bad("group '%s' paths match no source file", name)
			}
			continue
		}
		if !slices.Contains(unseenKinds, g.Kind) {
			bad("group '%s' kind must be table, queue, cache or outside, not '%s'", name, g.Kind)
		}
		if g.Lane != "" && !slices.Contains(lanes, g.Lane) {
			bad("group '%s' lane must be in, logic or stores, not '%s'", name, g.Lane)
		}
		if g.Status != "" && !slices.Contains(statuses, g.Status) {
			bad("group '%s' status must be same, new, changed or removed, not '%s'", name, g.Status)
		}
	}

	for _, l := range s.Inferred {
		line := fmt.Sprintf("line from '%s' to '%s': ", l.From, l.To)
		for _, e := range []string{l.From, l.To} {
			if _, file := v.fileMod[e]; !named[e] && !slices.Contains(v.names, e) && !file {
				bad("%s'%s' is not a box or a source file", line, e)
			}
		}
		if !slices.Contains(lineKinds, l.Kind) {
			bad("%skind must be calls, reads, writes or publishes, not '%s'", line, l.Kind)
		}
		if l.Status != "" && !slices.Contains(statuses, l.Status) {
			bad("%sstatus must be same, new, changed or removed, not '%s'", line, l.Status)
		}
		file, n, ok := citation(l.At)
		if !ok {
			bad("%sat must be file:line, not '%s'", line, l.At)
			continue
		}
		side, g := "head", head
		if l.Status == model.StatusRemoved {
			side, g = "base", base
		}
		count, ok := lineCount(g.Dir, file)
		switch {
		case !ok:
			bad("%s%s is not a file at %s", line, file, side)
		case n > count:
			bad("%s%s has no line %d at %s", line, file, n, side)
		}
	}
	return probs
}

// anyMatch says a glob matches a source file at base or head.
func (v view) anyMatch(globs []string) bool {
	for f := range v.fileMod {
		for _, g := range globs {
			if globMatch(g, f) {
				return true
			}
		}
	}
	return false
}

// citation splits "path:line".
func citation(at string) (string, int, bool) {
	i := strings.LastIndex(at, ":")
	if i <= 0 {
		return "", 0, false
	}
	n, err := strconv.Atoi(at[i+1:])
	if err != nil || n < 1 {
		return "", 0, false
	}
	return at[:i], n, true
}

// lineCount is how many lines a file in the checkout has; false when it
// is not a file there.
func lineCount(dir, file string) (int, bool) {
	p := path.Clean(file)
	if dir == "" || path.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../") {
		return 0, false
	}
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
	if err != nil {
		return 0, false
	}
	n := bytes.Count(b, []byte("\n"))
	if len(b) > 0 && b[len(b)-1] != '\n' {
		n++
	}
	return n, true
}

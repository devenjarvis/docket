package review

import (
	"os"
	"strings"

	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
)

// maxQuoted is the largest file a context page may quote from.
const maxQuoted = 8 << 20

// ground copies the lines b's context points at out of ws's checkouts and
// returns the problems, for the agent. It changes b: run it before
// brief.Validate, and keep the brief it filled. It can be run again on a
// brief it filled.
func ground(b *model.Brief, ws repo.Workspace, files []diff.File) []string {
	return brief.Ground(b, files, func(side, path string) ([]string, bool) {
		dir := ws.Head
		if side == "base" {
			dir = ws.Base
		}
		return linesIn(dir, path)
	})
}

// linesIn reads the lines of the file at path under dir, and reports false
// when there is no such file under dir. A path that leaves dir, by its own
// spelling or through a link, is not there.
func linesIn(dir, path string) ([]string, bool) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	st, err := root.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxQuoted {
		return nil, false
	}
	raw, err := root.ReadFile(path)
	if err != nil {
		return nil, false
	}
	text := strings.TrimSuffix(string(raw), "\n")
	if text == "" {
		return nil, true
	}
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines, true
}

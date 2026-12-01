package review

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/sides"
)

// maxQuoted is the largest file a context page may quote from.
const maxQuoted = 8 << 20

// settle builds b's figures from the recordings under ws.Out and copies the
// lines its context points at out of ws's checkouts, and returns the
// problems, for the agent. It changes b: run it before brief.Validate, and
// keep the brief it filled. It can be run again on a brief it filled.
//
// readers are the out directories of the readers of a pair: a recording the
// brief names that only a reader made is copied into ws.Out.
func settle(b *model.Brief, ws repo.Workspace, files []diff.File, readers ...string) []string {
	problems := brief.Figures(b, func(name string) (*sides.Recording, error) {
		r, err := sides.Load(ws.Out, name)
		if err == nil {
			return r, nil
		}
		for _, out := range readers {
			if r, rerr := sides.Load(out, name); rerr == nil {
				if serr := sides.Save(ws.Out, r); serr != nil {
					return nil, serr
				}
				return r, nil
			}
		}
		return nil, err
	}, func(file string) bool {
		st, err := statIn(ws.Out, file)
		return err == nil && st.Mode().IsRegular()
	})
	return append(problems, brief.Ground(b, files, func(side, path string) ([]string, bool) {
		dir := ws.Head
		if side == "base" {
			dir = ws.Base
		}
		return linesIn(dir, path)
	})...)
}

// statIn stats the file at path under dir. A path that leaves dir, by its
// own spelling or through a link, is an error.
func statIn(dir, path string) (os.FileInfo, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Stat(path)
}

// linesIn reads the lines of the file at path under dir, and reports false
// when there is no such file under dir.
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

// keepRecordings copies the recordings b's figures were built from, from one
// out directory to another.
func keepRecordings(b *model.Brief, from, to string) {
	keep := func(ba *model.BeforeAfter) {
		if ba == nil || ba.Run == "" {
			return
		}
		if _, err := os.Stat(filepath.Join(to, "sides", ba.Run+".json")); err == nil {
			return
		}
		if r, err := sides.Load(from, ba.Run); err == nil {
			_ = sides.Save(to, r)
		}
	}
	for _, d := range b.Decisions {
		keep(d.BeforeAfter)
	}
	if b.Context != nil {
		keep(b.Context.BeforeAfter)
	}
}

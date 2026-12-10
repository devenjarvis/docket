package demo

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/repo"
)

// layOut fills a sample pull request's checkouts with the files the demo
// has whole (fixtures/files/<number>): each as it is in the head checkout
// and, in the base checkout, as it was before the sample diff. A brief's
// context page quotes its code from them.
func layOut(ws repo.Workspace, number int, patch string) error {
	root := fmt.Sprintf("fixtures/files/%d", number)
	files := diff.Parse(patch)
	err := fs.WalkDir(fixtures, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		head, err := fixtures.ReadFile(p)
		if err != nil {
			return err
		}
		rel := filepath.FromSlash(strings.TrimPrefix(p, root+"/"))
		if err := writeFile(filepath.Join(ws.Head, rel), head); err != nil {
			return err
		}
		f, changed := diff.Find(files, strings.TrimPrefix(p, root+"/"))
		switch {
		case !changed:
			return writeFile(filepath.Join(ws.Base, rel), head)
		case f.Status == "added":
			return nil
		}
		return writeFile(filepath.Join(ws.Base, rel), before(head, f))
	})
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// before is a file as it was before f's changes, given it whole after them.
func before(head []byte, f diff.File) []byte {
	lines := strings.Split(strings.TrimSuffix(string(head), "\n"), "\n")
	var out []string
	next := 1 // the next head line not yet copied
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if l.New > 0 {
				for ; next < l.New && next <= len(lines); next++ {
					out = append(out, lines[next-1])
				}
				next = l.New + 1
			}
			if l.Kind != "+" {
				out = append(out, l.Text)
			}
		}
	}
	if next <= len(lines) {
		out = append(out, lines[next-1:]...)
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
)

func groundWorkspace(t *testing.T) repo.Workspace {
	t.Helper()
	dir := t.TempDir()
	ws := repo.Workspace{Dir: dir, Head: filepath.Join(dir, "head"), Base: filepath.Join(dir, "base"),
		Scratch: filepath.Join(dir, "scratch"), Out: filepath.Join(dir, "out")}
	for _, d := range []string{ws.Head, ws.Base, ws.Scratch, ws.Out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return ws
}

// A context page quotes only files inside the checkouts.
func TestGroundStaysInsideTheWorkspace(t *testing.T) {
	ws := groundWorkspace(t)
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(ws.Head, "a.go"), "one\r\ntwo\nthree\n")
	write(filepath.Join(ws.Dir, "secret"), "token\n")
	write(filepath.Join(ws.Out, "shot.png"), "png")
	if err := os.Symlink(filepath.Join(ws.Dir, "secret"), filepath.Join(ws.Head, "link")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	files := []diff.File{{Path: "a.go", Status: "modified"}}
	context := func(at string) *model.Brief {
		return &model.Brief{Context: &model.Context{Title: "How it works", Facts: []model.Fact{{Text: "It holds.", At: at}}}}
	}

	b := context("a.go:1-3")
	if probs := ground(b, ws, files); len(probs) != 0 {
		t.Fatalf("problems: %q", probs)
	}
	if ex := b.Context.Facts[0].Excerpt; ex == nil || strings.Join(ex.Lines, "|") != "one|two|three" || ex.Side != "head" || ex.Start != 1 {
		t.Errorf("excerpt = %+v", ex)
	}
	for at, want := range map[string]string{
		"../secret:1":            `"../secret" is not in the head checkout`,
		"link:1":                 `"link" is not in the head checkout`,
		ws.Dir + "/secret:1":     "is not in the head checkout",
		"base:a.go:1":            `"a.go" is not in the base checkout`,
		"a.go:4":                 "is past the end of the file, which has 3 lines",
		".:1":                    `"." is not in the head checkout`,
		"base:../head/a.go:1":    "is not in the base checkout",
		"../out/shot.png:1":      "is not in the head checkout",
		"a.go/../../secret:1":    "is not in the head checkout",
		"./a.go/../../secret:1 ": "is not in the head checkout",
	} {
		b := context(at)
		probs := ground(b, ws, files)
		if len(probs) != 1 || !strings.Contains(probs[0], want) || b.Context.Facts[0].Excerpt != nil {
			t.Errorf("at %q: problems %q, excerpt %+v; want one containing %q", at, probs, b.Context.Facts[0].Excerpt, want)
		}
	}
}

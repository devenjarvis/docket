package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/sides"
)

func figureWorkspace(t *testing.T) repo.Workspace {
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

func figureRecording(name string) *sides.Recording {
	return &sides.Recording{Name: name, Form: sides.Text, Command: []string{"probe"},
		Base: sides.Side{Output: "200\n"}, Head: sides.Side{Output: "404\n"}}
}

// A merge may name a recording only a reader made: it is found in the
// reader's out directory and kept in the read's own. Settling the filled
// brief again changes nothing.
func TestSettleFindsAReadersRecordingAndKeepsIt(t *testing.T) {
	ws := figureWorkspace(t)
	reader := filepath.Join(ws.Dir, "readers", "blind", "out")
	if err := sides.Save(reader, figureRecording("resp")); err != nil {
		t.Fatal(err)
	}
	b := &model.Brief{Decisions: []model.Decision{{ID: "d1", BeforeAfter: &model.BeforeAfter{Run: "resp", Title: "A missing user", Scenario: "GET /users/9."}}}}

	if probs := settle(b, ws, nil); len(probs) != 1 || !strings.Contains(probs[0], `there is no recording "resp"`) {
		t.Fatalf("without the reader's out directory: %q", probs)
	}
	for try := 1; try <= 2; try++ {
		if probs := settle(b, ws, nil, reader); len(probs) != 0 {
			t.Fatalf("try %d: %q", try, probs)
		}
		ba := b.Decisions[0].BeforeAfter
		if ba.Kind != "text" || !ba.Measured || ba.BeforeText != "200" || ba.AfterText != "404" || ba.Title != "A missing user" || ba.Run != "resp" {
			t.Fatalf("try %d: figure = %+v", try, ba)
		}
	}
	if _, err := sides.Load(ws.Out, "resp"); err != nil {
		t.Errorf("the recording was not copied into the read's out directory: %v", err)
	}
}

// A context page quotes only files inside the checkouts, and an image is
// only a file inside the out directory.
func TestSettleStaysInsideTheWorkspace(t *testing.T) {
	ws := figureWorkspace(t)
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
	if probs := settle(b, ws, files); len(probs) != 0 {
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
		probs := settle(b, ws, files)
		if len(probs) != 1 || !strings.Contains(probs[0], want) || b.Context.Facts[0].Excerpt != nil {
			t.Errorf("at %q: problems %q, excerpt %+v; want one containing %q", at, probs, b.Context.Facts[0].Excerpt, want)
		}
	}

	image := func(before, after string) *model.Brief {
		return &model.Brief{Decisions: []model.Decision{{ID: "d1", BeforeAfter: &model.BeforeAfter{Kind: "image", Scenario: "The empty cart.", BeforeText: before, AfterText: after}}}}
	}
	b = image("shot.png", "shot.png")
	if probs := settle(b, ws, files); len(probs) != 0 || !b.Decisions[0].BeforeAfter.Measured {
		t.Errorf("two saved screenshots: problems %q, figure %+v", probs, b.Decisions[0].BeforeAfter)
	}
	b = image("shot.png", "../secret")
	if probs := settle(b, ws, files); len(probs) != 1 || !strings.Contains(probs[0], `the image "../secret" is not in the out directory`) || b.Decisions[0].BeforeAfter.Measured {
		t.Errorf("a screenshot outside the out directory: problems %q", probs)
	}
}

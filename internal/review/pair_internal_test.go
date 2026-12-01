package review

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
)

func TestPairCountsByWhoRaisedEachDecision(t *testing.T) {
	b := &model.Brief{Decisions: []model.Decision{
		{ID: "d1", Readers: []string{model.ReaderBlind}},
		{ID: "d2", Readers: []string{model.ReaderSighted, model.ReaderBlind}},
		{ID: "d3", Readers: []string{model.ReaderSighted}},
		{ID: "d4", Readers: []string{model.ReaderSighted}},
		{ID: "d5"},
	}}
	blind, sighted, both := pairCounts(b)
	if blind != 1 || sighted != 2 || both != 1 {
		t.Errorf("counts = %d only blind, %d only sighted, %d both", blind, sighted, both)
	}
}

func TestThePairsLineLimit(t *testing.T) {
	e := &Engine{}
	if got := e.pairLines(); got != 100 {
		t.Errorf("nil limit = %d, want 100", got)
	}
	for _, c := range []struct{ set, want int }{{0, 0}, {250, 250}, {-1, 100}} {
		e.PairLines = func() int { return c.set }
		if got := e.pairLines(); got != c.want {
			t.Errorf("limit %d reads as %d, want %d", c.set, got, c.want)
		}
	}
}

func TestCopyCheckoutsGivesAReaderItsOwnCopy(t *testing.T) {
	ws := repo.Layout(t.TempDir(), model.PR{Owner: "o", Repo: "r", Number: 1, HeadSHA: "abc"})
	if err := os.MkdirAll(filepath.Join(ws.Head, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws.Head, "src", "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("src/a.go", filepath.Join(ws.Head, "link")); err != nil {
		t.Fatal(err)
	}
	// No base checkout at all: the reader still gets an empty one.
	rws := repo.Beside(ws, model.ReaderBlind)
	if err := copyCheckouts(ws, rws); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(rws.Head, "src", "a.go")); err != nil || string(b) != "package a\n" {
		t.Errorf("copied file = %q, %v", b, err)
	}
	if target, err := os.Readlink(filepath.Join(rws.Head, "link")); err != nil || target != "src/a.go" {
		t.Errorf("copied link = %q, %v", target, err)
	}
	for _, d := range []string{rws.Base, rws.Scratch, rws.Out} {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("no %s: %v", d, err)
		}
	}
	// Writing in the copy leaves the read's own checkout alone.
	if err := os.WriteFile(filepath.Join(rws.Head, "src", "a.go"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(ws.Head, "src", "a.go")); string(b) != "package a\n" {
		t.Errorf("the copy shares files with the original: %q", b)
	}
}

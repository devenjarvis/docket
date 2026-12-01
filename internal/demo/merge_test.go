package demo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
)

func TestTheScriptedMergeCreditsTheReaders(t *testing.T) {
	dir := t.TempDir()
	ws := repo.Workspace{Dir: dir, Head: filepath.Join(dir, "head"), Base: filepath.Join(dir, "base"), Scratch: filepath.Join(dir, "scratch"), Out: filepath.Join(dir, "out")}
	write := func(role string) string {
		p := filepath.Join(dir, "readers", role, "out", "brief.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(fixture("4127.json")), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	readers := func(body string) [][]string {
		var b model.Brief
		if err := json.Unmarshal([]byte(body), &b); err != nil {
			t.Fatal(err)
		}
		var out [][]string
		for _, d := range b.Decisions {
			out = append(out, d.Readers)
		}
		return out
	}
	both := readers(mergeBriefs(brief.MergePrompt(brief.MergeData{Workspace: ws, Blind: write("blind"), Sighted: write("sighted")})))
	if len(both) < 2 || len(both[0]) != 2 || len(both[1]) != 1 {
		t.Errorf("with both briefs, readers = %q", both)
	}
	one := readers(mergeBriefs(brief.MergePrompt(brief.MergeData{Workspace: ws, Blind: write("blind")})))
	for _, r := range one {
		if len(r) != 1 || r[0] != model.ReaderBlind {
			t.Errorf("with only the blind brief, readers = %q", one)
			break
		}
	}
	if got := mergeBriefs(brief.MergePrompt(brief.MergeData{Workspace: ws})); got != "" {
		t.Errorf("no briefs should merge to nothing, got %d bytes", len(got))
	}
}

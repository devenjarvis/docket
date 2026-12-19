package review_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/devenjarvis/docket/internal/index"
	"github.com/devenjarvis/docket/internal/review"
)

// An indexer runs in the head checkout before the agent reads, outside
// it, and one that fails leaves the read to go on.
func TestReadIndexesTheHeadAndGoesOnWhenAnIndexerFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake indexer is a shell script")
	}
	bin := filepath.Join(t.TempDir(), "fake-indexer")
	where := bin + ".where"
	script := "#!/bin/sh\npwd >> '" + where + "'\necho 'cannot index' >&2\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	var dir string
	eng, _ := start(t, func(e *review.Engine, home string) {
		dir = filepath.Join(home, "scip")
		var exts []string
		for _, tool := range index.Tools() {
			exts = append(exts, tool.Exts...)
		}
		e.Indexer = &index.Indexer{
			Dir:      dir,
			Tools:    []index.Tool{{Name: "fake-indexer", Exts: exts, Args: []string{"{out}"}}},
			LookPath: func(string) (string, error) { return bin, nil },
			Logf:     t.Logf,
		}
	})
	waitReady(t, eng, "acme/payments-api#4127")

	b, err := os.ReadFile(where)
	if err != nil {
		t.Fatalf("the indexer never ran: %v", err)
	}
	ran := false
	for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.Contains(ln, filepath.Join("acme", "payments-api", "4127")) && filepath.Base(ln) == "head" {
			ran = true
		}
	}
	if !ran {
		t.Errorf("the indexer ran in %q; want the head checkout of #4127", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "acme", "payments-api", "recent.json")); err != nil {
		t.Errorf("the indexed commit is not on the repository's list: %v", err)
	}
}

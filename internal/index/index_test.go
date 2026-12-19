package index_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devenjarvis/docket/internal/index"
)

// script installs a shell script as a fake tool and returns its path.
func script(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake tools are shell scripts")
	}
	p := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho run >> '"+p+".runs'\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func runs(p string) int {
	b, _ := os.ReadFile(p + ".runs")
	return strings.Count(string(b), "run\n")
}

func tsCheckout(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.ts"), []byte("export const a = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func fakeIndexer(t *testing.T, bin string) *index.Indexer {
	return &index.Indexer{
		Dir:      t.TempDir(),
		Tools:    []index.Tool{{Name: "scip-typescript", Exts: []string{".ts"}, Args: []string{"{out}"}}},
		LookPath: func(string) (string, error) { return bin, nil },
		Logf:     t.Logf,
	}
}

func TestToolsWriteOnlyTheirOutput(t *testing.T) {
	for _, tool := range index.Tools() {
		i := slices.Index(tool.Args, "{out}")
		if i < 1 || tool.Args[i-1] != "--output" {
			t.Errorf("%s does not write its index to {out}: %q", tool.Name, tool.Args)
		}
		if len(tool.Exts) == 0 {
			t.Errorf("%s indexes no files", tool.Name)
		}
	}
}

func TestSetupWritesOutsideTheCheckout(t *testing.T) {
	for _, tool := range index.Tools() {
		if tool.Setup == nil {
			continue
		}
		checkout, scratch := tsCheckout(t), t.TempDir()
		args, err := tool.Setup(checkout, scratch)
		if err != nil {
			t.Fatalf("%s: %v", tool.Name, err)
		}
		entries, _ := os.ReadDir(checkout)
		if len(entries) != 1 {
			t.Errorf("%s's setup wrote into the checkout", tool.Name)
		}
		for _, a := range args {
			if filepath.IsAbs(a) && !strings.HasPrefix(a, scratch) {
				t.Errorf("%s's setup names %s, outside scratch", tool.Name, a)
			}
		}
	}
}

func TestTypeScriptUsesTheCheckoutsOwnConfig(t *testing.T) {
	checkout := tsCheckout(t)
	if err := os.WriteFile(filepath.Join(checkout, "tsconfig.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tool := range index.Tools() {
		if tool.Name != "scip-typescript" {
			continue
		}
		if args, err := tool.Setup(checkout, t.TempDir()); err != nil || len(args) != 0 {
			t.Errorf("with a tsconfig.json, setup gives %q, %v; want no project of its own", args, err)
		}
	}
}

func TestOneCommitIsIndexedOnceAtATime(t *testing.T) {
	bin := script(t, "sleep 0.2\necho x > \"$1\"")
	x, dir := fakeIndexer(t, bin), tsCheckout(t)
	var wg sync.WaitGroup
	got := make([][]index.File, 3)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i] = x.Index(context.Background(), "acme/api", "abc", dir)
		}()
	}
	wg.Wait()
	if n := runs(bin); n != 1 {
		t.Errorf("the tool ran %d times; want 1", n)
	}
	for _, g := range got {
		if len(g) != 1 {
			t.Errorf("a call got %v; want the one index", g)
		}
	}
}

func TestACalledOffReadIsNoFailure(t *testing.T) {
	bin := script(t, "sleep 5\necho x > \"$1\"")
	x, dir := fakeIndexer(t, bin), tsCheckout(t)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if got := x.Index(ctx, "acme/api", "abc", dir); len(got) != 0 {
		t.Fatalf("a called-off read gave %v", got)
	}
	// The tool is fixed in place; the commit is tried again.
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho run >> '"+bin+".runs'\necho x > \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := x.Index(context.Background(), "acme/api", "abc", dir); len(got) != 1 {
		t.Errorf("after a called-off read, the commit gave %v; want an index", got)
	}
}

func TestUnsafeNamesStayInsideDir(t *testing.T) {
	bin := script(t, "echo x > \"$1\"")
	x, dir := fakeIndexer(t, bin), tsCheckout(t)
	got := x.Index(context.Background(), "../../evil", "../x", dir)
	for _, f := range got {
		if rel, err := filepath.Rel(x.Dir, f.Path); err != nil || strings.HasPrefix(rel, "..") {
			t.Errorf("index %s is outside %s", f.Path, x.Dir)
		}
	}
	if got := x.Index(context.Background(), "acme/api", "..", dir); len(got) != 0 {
		t.Errorf("a commit named .. gave %v", got)
	}
}

func TestFoldersOffTheListAreDeleted(t *testing.T) {
	bin := script(t, "echo x > \"$1\"")
	x, dir := fakeIndexer(t, bin), tsCheckout(t)
	stray := filepath.Join(x.Dir, "acme", "api", "stray")
	if err := os.MkdirAll(stray, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := x.Index(context.Background(), "acme/api", "abc", dir); len(got) != 1 {
		t.Fatalf("got %v", got)
	}
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Errorf("a commit folder off the list was kept")
	}
}

func TestSkippedFoldersHoldNoLanguage(t *testing.T) {
	bin := script(t, "echo x > \"$1\"")
	x := fakeIndexer(t, bin)
	dir := t.TempDir()
	for _, p := range []string{"node_modules/x/a.ts", "vendor/b.ts", ".git/c.ts", "README.md"} {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := x.Index(context.Background(), "acme/api", "abc", dir); len(got) != 0 {
		t.Errorf("got %v; installed packages and dot-folders hold no language", got)
	}
}

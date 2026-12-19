package shape

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/devenjarvis/docket/internal/model"
)

func TestIsFileStaysInsideTheCheckout(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "base")
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	for p, body := range map[string]string{"base/src/a.ts": "a\n", "outside.ts": "o\n"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(p)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for file, want := range map[string]bool{
		"src/a.ts":                        true,
		"./src/a.ts":                      true,
		"src":                             false,
		"":                                false,
		".":                               false,
		"../outside.ts":                   false,
		"src/../../outside.ts":            false,
		filepath.Join(root, "outside.ts"): false,
	} {
		if got := isFile(dir, file); got != want {
			t.Errorf("isFile(%q) = %v, want %v", file, got, want)
		}
	}
}

func TestCheckPatternsSkipsPrecedentsWithoutABase(t *testing.T) {
	b := &model.Brief{Shape: &model.Shape{Patterns: []model.Pattern{{
		Verdict: model.Follows, Title: "Same", Where: []string{"a.ts"}, Precedent: []string{"nowhere.ts"},
	}}}}
	if probs := CheckPatterns(b, []string{"a.ts"}, Graph{}); len(probs) != 0 {
		t.Fatalf("problems = %v, want none", probs)
	}
	probs := CheckPatterns(b, []string{"a.ts"}, Graph{Dir: t.TempDir()})
	if !slices.Contains(probs, "patterns: 'Same': precedent 'nowhere.ts' is not a file at base") {
		t.Fatalf("problems = %v", probs)
	}
}

func TestCheckPatternsWithoutAShape(t *testing.T) {
	if probs := CheckPatterns(&model.Brief{}, nil, Graph{}); probs != nil {
		t.Fatalf("problems = %v, want none", probs)
	}
}

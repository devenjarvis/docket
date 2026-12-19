package demo

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/shape"
)

// number is the pull request a fixture named "4127" is for.
func number(name string) int {
	n, _ := strconv.Atoi(name)
	return n
}

// Every brief the scripted agent can write passes the checks Docket runs on a
// real agent's, against its own diff, and carries no field the brief no
// longer has.
func TestDemoBriefsHoldUp(t *testing.T) {
	for _, n := range []string{"4127", "311", "2214"} {
		t.Run(n, func(t *testing.T) {
			b, err := brief.Parse([]byte(fixture(n + ".json")))
			if err != nil {
				t.Fatal(err)
			}
			files := diff.Parse(fixture(n + ".patch"))
			if len(files) == 0 {
				t.Fatal("no diff")
			}
			if probs := append(brief.Validate(b, files), brief.CheckRisk(b)...); len(probs) > 0 {
				t.Errorf("problems: %q", probs)
			}
			for _, gone := range []string{`"beforeAfter"`, `"lens"`, `"readers"`, `"sections"`, `"context"`, `"ruleHits"`, `"uncovered"`, `"work"`, `"rule"`, `"section"`} {
				if strings.Contains(fixture(n+".json"), gone) {
					t.Errorf("the fixture still has %s", gone)
				}
			}
		})
	}
}

// Every whole file the demo can show agrees with its diff: each line the
// diff has on the new side is that line of the file.
func TestDemoFilesMatchTheirDiffs(t *testing.T) {
	for _, n := range []string{"4127", "311", "2214"} {
		for _, f := range diff.Parse(fixture(n + ".patch")) {
			b, err := fixtures.ReadFile("fixtures/files/" + n + "/" + f.Path)
			if err != nil {
				continue
			}
			lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
			for _, h := range f.Hunks {
				for _, l := range h.Lines {
					if l.New == 0 {
						continue
					}
					if l.New > len(lines) || lines[l.New-1] != l.Text {
						t.Errorf("%s %s:%d is not %q", n, f.Path, l.New, l.Text)
					}
				}
			}
		}
	}
}

// The base checkout holds each sample file as it was before the diff: every
// line the diff has on the old side is that line of the file.
func TestDemoBaseFilesMatchTheirDiffs(t *testing.T) {
	for _, n := range []string{"4127", "311", "2214"} {
		patch := fixture(n + ".patch")
		ws, _, err := Checkout{Home: t.TempDir()}.Prepare(context.Background(), model.PR{Owner: "acme", Repo: "demo", Number: number(n), HeadSHA: "head"})
		if err != nil {
			t.Fatal(err)
		}
		checked := 0
		for _, f := range diff.Parse(patch) {
			b, err := os.ReadFile(filepath.Join(ws.Base, filepath.FromSlash(f.Path)))
			if err != nil {
				continue
			}
			if f.Status == "added" {
				t.Errorf("%s %s is new in the diff, but the base checkout has it", n, f.Path)
			}
			lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
			for _, h := range f.Hunks {
				for _, l := range h.Lines {
					if l.Old == 0 {
						continue
					}
					checked++
					if l.Old > len(lines) || lines[l.Old-1] != l.Text {
						t.Errorf("%s base %s:%d is not %q", n, f.Path, l.Old, l.Text)
					}
				}
			}
		}
		if checked == 0 {
			t.Errorf("%s: no base file was checked", n)
		}
	}
}

// Every brief's shape and pattern flags hold up against the demo's own
// checkouts, the way Docket checks a real agent's.
func TestDemoShapesHoldUp(t *testing.T) {
	for _, n := range []string{"4127", "311", "2214"} {
		t.Run(n, func(t *testing.T) {
			b, err := brief.Parse([]byte(fixture(n + ".json")))
			if err != nil {
				t.Fatal(err)
			}
			ws, patch, err := Checkout{Home: t.TempDir()}.Prepare(context.Background(), model.PR{Owner: "acme", Repo: "demo", Number: number(n), HeadSHA: "head"})
			if err != nil {
				t.Fatal(err)
			}
			base, err := shape.Read(ws.Base)
			if err != nil {
				t.Fatal(err)
			}
			head, err := shape.Read(ws.Head)
			if err != nil {
				t.Fatal(err)
			}
			var changed []string
			for _, f := range diff.Parse(patch) {
				changed = append(changed, f.Path)
				if f.OldPath != "" {
					changed = append(changed, f.OldPath)
				}
			}
			probs := append(shape.Check(b.Shape, base, head), shape.CheckPatterns(b, changed, base)...)
			if len(probs) > 0 {
				t.Errorf("problems: %q", probs)
			}
		})
	}
}

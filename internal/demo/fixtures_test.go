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
	"github.com/devenjarvis/docket/internal/sides"
)

// number is the pull request a fixture named "4140" or "4140-fixed" is for.
func number(name string) int {
	n, _ := strconv.Atoi(strings.TrimSuffix(name, "-fixed"))
	return n
}

// Every brief the scripted agent can write passes the checks Docket runs on a
// real agent's, against its own diff, checkouts and recordings.
func TestDemoBriefsHoldUp(t *testing.T) {
	rules := map[string]bool{"R03": true, "R07": true, "R09": true, "R12": true, "R15": true}
	for _, n := range []string{"4127", "311", "2214", "4133", "318", "2230", "4140", "4140-fixed"} {
		t.Run(n, func(t *testing.T) {
			b, err := brief.Parse([]byte(fixture(n + ".json")))
			if err != nil {
				t.Fatal(err)
			}
			files := diff.Parse(fixture(n + ".patch"))
			if len(files) == 0 {
				t.Fatal("no diff")
			}
			pr := model.PR{Owner: "acme", Repo: "demo", Number: number(n), HeadSHA: "head"}
			if strings.HasSuffix(n, "-fixed") {
				pr.HeadSHA = commitRefundFix
			}
			ws, _, err := Checkout{Home: t.TempDir()}.Prepare(context.Background(), pr)
			if err != nil {
				t.Fatal(err)
			}
			probs := brief.Figures(b,
				func(name string) (*sides.Recording, error) { return sides.Load(ws.Out, name) },
				func(string) bool { return false })
			probs = append(probs, brief.Ground(b, files, func(side, path string) ([]string, bool) {
				raw, err := os.ReadFile(filepath.Join(ws.Dir, side, filepath.FromSlash(path)))
				if err != nil {
					return nil, false
				}
				return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n"), true
			})...)
			if probs = append(probs, brief.Validate(b, files, rules)...); len(probs) > 0 {
				t.Errorf("problems: %q", probs)
			}
			for _, d := range b.Decisions {
				if ba := d.BeforeAfter; ba != nil && ba.Run != "" && !ba.Measured {
					t.Errorf("decision %s: the figure from %q is not measured", d.ID, ba.Run)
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

package index_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/index"
	"github.com/devenjarvis/docket/specs"
	"github.com/scip-code/scip/bindings/go/scip"
	"google.golang.org/protobuf/proto"
)

// repo is the repository every example indexes.
const repo = "acme/payments-api"

// names splits "a, b and c" into its names; "nothing" is none.
func names(v string) []string {
	if v == "nothing" {
		return nil
	}
	return strings.Split(strings.ReplaceAll(v, " and ", ", "), ", ")
}

// sortedJoin is the names sorted and joined with ", ".
func sortedJoin(list []string) string {
	c := append([]string(nil), list...)
	sort.Strings(c)
	return strings.Join(c, ", ")
}

// source is a file's content, in its language.
func source(p string) string {
	switch {
	case p == "go.mod":
		return "module example.com/m\n\ngo 1.22\n"
	case strings.HasSuffix(p, ".go"):
		return "package main\n\nfunc main() {}\n"
	case strings.HasSuffix(p, ".py"):
		return "x = 1\n"
	case strings.HasSuffix(p, ".md"):
		return "# Readme\n"
	default:
		return "export const v = 1;\n"
	}
}

// checkout lays the files out in a fresh directory.
func checkout(t *testing.T, s *brine.Step, paths []string) string {
	dir := t.TempDir()
	for _, p := range paths {
		full := filepath.Join(dir, filepath.FromSlash(p))
		s.NoError(os.MkdirAll(filepath.Dir(full), 0o755))
		s.NoError(os.WriteFile(full, []byte(source(p)), 0o644))
	}
	return dir
}

// fake is a set of fake indexers: shell scripts that count their runs and
// behave as told.
type fake struct {
	t       *testing.T
	bin     string
	scip    string // a valid SCIP index the scripts copy to {out}
	scripts map[string]string
}

func newFake(t *testing.T, s *brine.Step) *fake {
	f := &fake{t: t, bin: t.TempDir(), scripts: map[string]string{}}
	idx := &scip.Index{Metadata: &scip.Metadata{
		Version:              scip.ProtocolVersion_UnspecifiedProtocolVersion,
		ToolInfo:             &scip.ToolInfo{Name: "fake", Version: "1.0.0"},
		ProjectRoot:          "file:///repo",
		TextDocumentEncoding: scip.TextEncoding_UTF8,
	}}
	b, err := proto.Marshal(idx)
	s.NoError(err)
	f.scip = filepath.Join(f.bin, "fixture.scip")
	s.NoError(os.WriteFile(f.scip, b, 0o644))
	return f
}

// install installs a fake indexer whose run, after it is counted, is body
// ("$1" is the path its index is to be written to).
func (f *fake) install(s *brine.Step, name, body string) {
	p := filepath.Join(f.bin, name)
	script := "#!/bin/sh\necho run >> '" + p + ".runs'\n" + body + "\n"
	s.NoError(os.WriteFile(p, []byte(script), 0o755))
	f.scripts[name] = p
}

// installWorking installs a fake indexer that writes an index.
func (f *fake) installWorking(s *brine.Step, name string) {
	f.install(s, name, "cp '"+f.scip+"' \"$1\"")
}

// runs is how many times the indexer ran.
func (f *fake) runs(name string) int {
	b, err := os.ReadFile(f.scripts[name] + ".runs")
	if err != nil {
		return 0
	}
	return strings.Count(string(b), "run\n")
}

// indexer is an Indexer that finds only the installed fakes, with Docket's
// tools' names and languages and the fakes' arguments.
func (f *fake) indexer(timeout time.Duration) *index.Indexer {
	var tools []index.Tool
	for _, tool := range index.Tools() {
		tool.Args = []string{"{out}"}
		tools = append(tools, tool)
	}
	return &index.Indexer{
		Dir:   f.t.TempDir(),
		Tools: tools,
		LookPath: func(name string) (string, error) {
			if p, ok := f.scripts[name]; ok {
				return p, nil
			}
			return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
		},
		Timeout: timeout,
		Logf:    f.t.Logf,
	}
}

// madeBy are the tools of the indexes, sorted, after checking each index
// is a file outside the checkout.
func madeBy(s *brine.Step, files []index.File, dir string) string {
	var tools []string
	for _, f := range files {
		tools = append(tools, f.Tool)
		_, err := os.Stat(f.Path)
		s.NoError(err)
		rel, err := filepath.Rel(dir, f.Path)
		s.Assert(err != nil || strings.HasPrefix(rel, ".."), "the index "+f.Path+" is outside the checkout")
	}
	return sortedJoin(tools)
}

// SHAPE-026: Which indexers run
func TestSHAPE_026(t *testing.T) {
	brine.ScenarioRows(t, specs.SHAPE_026, "6eeb", func(row *brine.RowSpec) *brine.Steps {
		var f *fake
		var dir string
		var got []index.File
		return brine.NewSteps().
			Given("a checkout holding {files}, and the indexers {installed} installed", func(s *brine.Step) {
				dir = checkout(t, s, names(s.Str("files")))
				f = newFake(t, s)
				for _, name := range names(s.Str("installed")) {
					f.installWorking(s, name)
				}
			}).
			When("Docket indexes the commit", func(s *brine.Step) {
				got = f.indexer(0).Index(context.Background(), repo, "abc123", dir)
			}).
			Then("it has indexes from {made}", func(s *brine.Step) {
				s.Equal(madeBy(s, got, dir), sortedJoin(names(s.Str("made"))))
			})
	})
}

// SHAPE-027: A commit is indexed once
func TestSHAPE_027(t *testing.T) {
	var f *fake
	var x *index.Indexer
	var dir string
	var first, second []index.File
	brine.Scenario(t, specs.SHAPE_027, "38bd", brine.NewSteps().
		Given("a checkout of commit {commit} holding {file}, and {tool} installed", func(s *brine.Step) {
			s.Assert(s.Str("commit") != "", "the checkout has a commit")
			dir = checkout(t, s, []string{s.Str("file")})
			f = newFake(t, s)
			f.installWorking(s, s.Str("tool"))
			x = f.indexer(0)
		}).
		When("Docket indexes commit {commit} of the same repository twice", func(s *brine.Step) {
			first = x.Index(context.Background(), repo, s.Str("commit"), dir)
			second = x.Index(context.Background(), repo, s.Str("commit"), dir)
		}).
		Then("{tool} ran {n} time", func(s *brine.Step) {
			s.Equal(f.runs(s.Str("tool")), s.Int("n"))
		}).
		And("both times it has indexes from {made}", func(s *brine.Step) {
			s.Equal(madeBy(s, first, dir), s.Str("made"))
			s.Equal(madeBy(s, second, dir), s.Str("made"))
		}))
}

// noIndex are the scripts of an indexer that gives no index, by outcome.
var noIndex = map[string]string{
	"exits with an error": "echo 'scip-typescript: cannot read tsconfig.json' >&2\nexit 2",
	// Sleeps well past the test's time limit, then would write an index.
	"runs past its time limit": "sleep 30\ncp '{scip}' \"$1\"",
	"writes no index":          "exit 0",
}

// SHAPE-028: An indexer that gives no index
func TestSHAPE_028(t *testing.T) {
	brine.ScenarioRows(t, specs.SHAPE_028, "01f4", func(row *brine.RowSpec) *brine.Steps {
		var f *fake
		var x *index.Indexer
		var dir string
		var first, second []index.File
		return brine.NewSteps().
			Given("a checkout holding {file}, and {tool} installed, which {outcome}", func(s *brine.Step) {
				dir = checkout(t, s, []string{s.Str("file")})
				f = newFake(t, s)
				body, ok := noIndex[s.Str("outcome")]
				s.Assert(ok, "the test knows the outcome "+s.Str("outcome"))
				f.install(s, s.Str("tool"), strings.ReplaceAll(body, "{scip}", f.scip))
				// A short time limit stands in for the 5 minutes.
				x = f.indexer(300 * time.Millisecond)
			}).
			When("Docket indexes the commit twice", func(s *brine.Step) {
				start := time.Now()
				first = x.Index(context.Background(), repo, "abc123", dir)
				second = x.Index(context.Background(), repo, "abc123", dir)
				s.Assert(time.Since(start) < 20*time.Second, fmt.Sprintf("indexing stops at the time limit; it took %s", time.Since(start)))
			}).
			Then("it has indexes from {made}", func(s *brine.Step) {
				s.Equal(madeBy(s, first, dir), sortedJoin(names(s.Str("made"))))
				s.Equal(madeBy(s, second, dir), sortedJoin(names(s.Str("made"))))
			}).
			And("{tool} ran {runs} times", func(s *brine.Step) {
				s.Equal(f.runs(s.Str("tool")), s.Int("runs"))
			})
	})
}

// SHAPE-029: Old indexes are deleted
func TestSHAPE_029(t *testing.T) {
	brine.ScenarioRows(t, specs.SHAPE_029, "8a95", func(row *brine.RowSpec) *brine.Steps {
		var x *index.Indexer
		var dir string
		var n int
		var firstIndex string
		return brine.NewSteps().
			Given("a repository whose {count} commits Docket indexed, one after another", func(s *brine.Step) {
				dir = checkout(t, s, []string{"src/a.ts"})
				f := newFake(t, s)
				f.installWorking(s, "scip-typescript")
				x = f.indexer(0)
				for n = 0; n < s.Int("count"); n++ {
					got := x.Index(context.Background(), repo, fmt.Sprintf("c%03d", n), dir)
					if n == 0 && len(got) == 1 {
						firstIndex = got[0].Path
					}
				}
			}).
			When("Docket indexes one more commit", func(s *brine.Step) {
				x.Index(context.Background(), repo, fmt.Sprintf("c%03d", n), dir)
			}).
			Then("the first commit's index is {kept}", func(s *brine.Step) {
				s.Assert(firstIndex != "", "the first commit was indexed")
				state := "kept"
				if _, err := os.Stat(firstIndex); errors.Is(err, os.ErrNotExist) {
					state = "deleted"
				}
				s.Equal(state, s.Str("kept"))
			})
	})
}

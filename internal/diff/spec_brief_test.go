package diff_test

import (
	"fmt"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/specs"
)

// sample is the spec's sample diff.
const sample = `diff --git a/a.txt b/a.txt
index 1111111..2222222 100644
--- a/a.txt
+++ b/a.txt
@@ -1,6 +1,7 @@ func top()
 one
-two
-three
+TWO
+THREE
+three and a half
 four
 five
 six
diff --git a/old.go b/new.go
similarity index 90%
rename from old.go
rename to new.go
index 3333333..4444444 100644
--- a/old.go
+++ b/new.go
@@ -10,3 +10,3 @@
 x
-y
+z
 w
diff --git a/gone.txt b/gone.txt
deleted file mode 100644
index 5555555..0000000
--- a/gone.txt
+++ /dev/null
@@ -1,2 +0,0 @@
-bye
-now
`

func fileNumber(s *brine.Step, files []diff.File) {
	n := s.Int("n")
	s.Assert(n >= 1 && n <= len(files), fmt.Sprintf("file number %d of %d", n, len(files)))
	if n < 1 || n > len(files) {
		return
	}
	f := files[n-1]
	s.Equal(f.Path, s.Str("path"))
	s.Equal(f.Status, s.Str("status"))
	s.Equal(f.Additions, s.Int("added"))
	s.Equal(f.Deletions, s.Int("removed"))
}

func file(s *brine.Step, files []diff.File, path string) (diff.File, bool) {
	for _, f := range files {
		if f.Path == path {
			return f, true
		}
	}
	s.Assert(false, "the diff has "+path)
	return diff.File{}, false
}

func TestBRIEF_020(t *testing.T) {
	brine.ScenarioRows(t, specs.BRIEF_020, "54ca", func(row *brine.RowSpec) *brine.Steps {
		var text string
		var files []diff.File
		return brine.NewSteps().
			Given("the sample diff", func(s *brine.Step) { text = sample }).
			When("it is parsed", func(s *brine.Step) { files = diff.Parse(text) }).
			Then("file number {n} is {path} with status {status}, {added} lines added and {removed} removed", func(s *brine.Step) {
				fileNumber(s, files)
			})
	})
}

func TestBRIEF_021(t *testing.T) {
	var text string
	var files []diff.File
	brine.Scenario(t, specs.BRIEF_021, "a228", brine.NewSteps().
		Given("the sample diff", func(s *brine.Step) { text = sample }).
		When("it is parsed", func(s *brine.Step) { files = diff.Parse(text) }).
		Then("the renamed file's old path is {old}", func(s *brine.Step) {
			var renamed []diff.File
			for _, f := range files {
				if f.Status == "renamed" {
					renamed = append(renamed, f)
				}
			}
			s.Equal(len(renamed), 1)
			if len(renamed) == 1 {
				s.Equal(renamed[0].OldPath, s.Str("old"))
			}
		}).
		And("looking up the path {path} finds the file {found}", func(s *brine.Step) {
			f, ok := diff.Find(files, s.Str("path"))
			s.Assert(ok, "Find finds "+s.Str("path"))
			s.Equal(f.Path, s.Str("found"))
		}))
}

func TestBRIEF_022(t *testing.T) {
	var text string
	var files []diff.File
	brine.Scenario(t, specs.BRIEF_022, "c31a", brine.NewSteps().
		Given("a diff of one file {path} with mode line {mode} and a hunk {hunk} adding {first} and {second}", func(s *brine.Step) {
			p := s.Str("path")
			text = fmt.Sprintf("diff --git a/%s b/%s\n%s\nindex 0000000..1111111\n--- /dev/null\n+++ b/%s\n%s\n+%s\n+%s\n",
				p, p, s.Str("mode"), p, s.Str("hunk"), s.Str("first"), s.Str("second"))
		}).
		When("it is parsed", func(s *brine.Step) { files = diff.Parse(text) }).
		Then("file number {n} is {path} with status {status}, {added} lines added and {removed} removed", func(s *brine.Step) {
			fileNumber(s, files)
		}))
}

func TestBRIEF_023(t *testing.T) {
	var text string
	var files []diff.File
	brine.Scenario(t, specs.BRIEF_023, "6646", brine.NewSteps().
		Given("the sample diff", func(s *brine.Step) { text = sample }).
		When("it is parsed", func(s *brine.Step) { files = diff.Parse(text) }).
		Then("the first hunk of {path} has header {header} and starts at old line {old} and new line {new}", func(s *brine.Step) {
			f, ok := file(s, files, s.Str("path"))
			if !ok || len(f.Hunks) == 0 {
				s.Assert(false, "a hunk")
				return
			}
			h := f.Hunks[0]
			s.Equal(h.Header, s.Str("header"))
			s.Equal(h.OldStart, s.Int("old"))
			s.Equal(h.NewStart, s.Int("new"))
		}))
}

func TestBRIEF_024(t *testing.T) {
	brine.ScenarioRows(t, specs.BRIEF_024, "8481", func(row *brine.RowSpec) *brine.Steps {
		var text string
		var files []diff.File
		return brine.NewSteps().
			Given("the sample diff", func(s *brine.Step) { text = sample }).
			When("it is parsed", func(s *brine.Step) { files = diff.Parse(text) }).
			Then("the line {text} in {path} has kind {kind}, old number {old} and new number {new}", func(s *brine.Step) {
				f, _ := file(s, files, s.Str("path"))
				var found []diff.Line
				for _, h := range f.Hunks {
					for _, l := range h.Lines {
						if l.Text == s.Str("text") {
							found = append(found, l)
						}
					}
				}
				s.Equal(len(found), 1)
				if len(found) == 1 {
					s.Equal(found[0].Kind, s.Str("kind"))
					s.Equal(found[0].Old, s.Int("old"))
					s.Equal(found[0].New, s.Int("new"))
				}
			})
	})
}

func TestBRIEF_025(t *testing.T) {
	brine.ScenarioRows(t, specs.BRIEF_025, "df97", func(row *brine.RowSpec) *brine.Steps {
		var files []diff.File
		var present bool
		return brine.NewSteps().
			Given("the sample diff", func(s *brine.Step) { files = diff.Parse(sample) }).
			When("new line {line} of {path} is looked up", func(s *brine.Step) {
				f, _ := file(s, files, s.Str("path"))
				present = diff.HasNewLine(f, s.Int("line"))
			}).
			Then("the answer is {present}", func(s *brine.Step) {
				want := map[string]bool{"yes": true, "no": false}
				w, ok := want[s.Str("present")]
				s.Assert(ok, "yes or no")
				s.Equal(present, w)
			})
	})
}

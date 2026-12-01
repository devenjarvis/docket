package diff

import "testing"

const sample = `diff --git a/a.txt b/a.txt
index 1..2 100644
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
--- a/old.go
+++ b/new.go
@@ -10,3 +10,3 @@
 x
-y
+z
 w
diff --git a/gone.txt b/gone.txt
deleted file mode 100644
--- a/gone.txt
+++ /dev/null
@@ -1,2 +0,0 @@
-bye
-now
`

func TestParse(t *testing.T) {
	files := Parse(sample)
	if len(files) != 3 {
		t.Fatalf("files = %d", len(files))
	}
	a := files[0]
	if a.Path != "a.txt" || a.Additions != 3 || a.Deletions != 2 || a.Hunks[0].Header != "func top()" {
		t.Errorf("a.txt parsed wrong: %+v", a)
	}
	// New-side numbering: one=1, TWO=2, THREE=3, half=4, four=5.
	if l := a.Hunks[0].Lines[5]; l.Kind != "+" || l.New != 4 {
		t.Errorf("line numbering is off: %+v", l)
	}
	if r := files[1]; r.Status != "renamed" || r.Path != "new.go" || r.OldPath != "old.go" {
		t.Errorf("rename parsed wrong: %+v", r)
	}
	if d := files[2]; d.Status != "deleted" || d.Path != "gone.txt" || d.Deletions != 2 {
		t.Errorf("deletion parsed wrong: %+v", d)
	}
	if _, ok := Find(files, "old.go"); !ok {
		t.Error("a renamed file should be found by its old path too")
	}
}

func TestSliceKeepsOnlyTheRangeAndItsContext(t *testing.T) {
	a := Parse(sample)[0]
	hs := Slice(a, [][2]int{{4, 4}}, 1)
	if len(hs) != 1 {
		t.Fatalf("hunks = %d", len(hs))
	}
	var got string
	for _, l := range hs[0].Lines {
		got += l.Kind + l.Text + "|"
	}
	if got != "+THREE|+three and a half| four|" {
		t.Errorf("slice = %q", got)
	}
	// Removed lines belong to the position of the next new line, so a range
	// over the replacement shows what it replaced.
	if n := Changed(Slice(a, [][2]int{{2, 2}}, 0)); n != 3 {
		t.Errorf("changed lines at new line 2 = %d, want the 2 removals and 1 addition", n)
	}
	if !HasNewLine(a, 7) || HasNewLine(a, 8) {
		t.Error("HasNewLine should know the hunk's extent on the new side")
	}
}

// A changed line no part prints is uncovered; one a part prints, even as
// context, is not.
func TestUncoveredIsWhatNoPartPrints(t *testing.T) {
	big := `diff --git a/b.txt b/b.txt
--- a/b.txt
+++ b/b.txt
@@ -1,12 +1,12 @@
-a
+A
 2
 3
 4
 5
 6
 7
 8
 9
 10
-k
+K
 12
`
	f := Parse(big)[0]
	if got := Uncovered(f, [][]Hunk{f.Hunks}, 3); got != nil {
		t.Errorf("everything is shown, got %+v", got)
	}
	top := Slice(f, [][2]int{{1, 1}}, 3)
	got := Uncovered(f, [][]Hunk{top}, 1)
	if len(got) != 1 || Changed(got) != 2 || got[0].Lines[0].Text != "10" || got[0].Lines[len(got[0].Lines)-1].Text != "12" {
		t.Fatalf("uncovered = %+v, want k/K with one line of context", got)
	}
	// Shown only as the context of another part still counts as shown.
	if got := Uncovered(f, [][]Hunk{top, Slice(f, [][2]int{{10, 10}}, 3)}, 3); got != nil {
		t.Errorf("k/K are printed as context, got %+v", got)
	}
	if got := Uncovered(f, nil, 0); Changed(got) != 4 {
		t.Errorf("with no parts every change is uncovered, got %d", Changed(got))
	}
}

// A removed line has no number on the new side. "Line 0" must not match it,
// or a comment with no line is sent to GitHub at line 0 and the review fails.
func TestHasNewLineIsFalseForNoLine(t *testing.T) {
	files := Parse("diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1,1 @@\n one\n-two\n")
	if len(files) != 1 {
		t.Fatalf("parsed %d files", len(files))
	}
	if HasNewLine(files[0], 0) {
		t.Error("HasNewLine(f, 0) is true")
	}
	if !HasNewLine(files[0], 1) {
		t.Error("HasNewLine(f, 1) is false")
	}
}

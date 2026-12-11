package brief_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// The BRIEF validator examples build the brief as the agent writes it,
// brief.json, and read it with brief.Parse, so they hold whatever Go types
// the brief has. The JSON these tests write for the spec's words:
//
//	summary            "summary": "..."
//	minutes            "minutes": 5
//	the call, its why  "call": "needs-you", "callWhy": "..."
//	a listed file      "files": [{"path": "a.go", "look": "read" | "vouched", "why": "..."}]
//	claims, decisions  "claims": [...], "decisions": [...] as model.Claim and model.Decision write them
//	the risk           "risk": {"level": "low" | "medium" | "high", "why": "..."}
//
// Validate and CheckRisk are called through call, which hands each
// parameter the brief, the diff, or nothing, so the examples hold whatever
// else those functions come to take.

// dq turns the spec's single quotes into the double quotes the validator
// writes (see the spec's term "single quotes"). An apostrophe, between two
// letters as in "reviewer's", stays.
func dq(s string) string {
	r := []rune(s)
	letter := func(i int) bool { return i >= 0 && i < len(r) && unicode.IsLetter(r[i]) }
	for i, c := range r {
		if c == '\'' && !(letter(i-1) && letter(i+1)) {
			r[i] = '"'
		}
	}
	return string(r)
}

// joined is the problems as the spec writes them: one string, "; " between.
func joined(problems []string) string { return strings.Join(problems, "; ") }

// obj is one JSON object of the brief.
type obj = map[string]any

// call calls fn (brief.Validate or brief.CheckRisk) with b, files where it
// takes a diff, and the zero value for any other parameter, and returns its
// problems.
func call(fn any, b *model.Brief, files []diff.File) []string {
	v := reflect.ValueOf(fn)
	ft := v.Type()
	args := make([]reflect.Value, ft.NumIn())
	for i := range args {
		switch in := ft.In(i); in {
		case reflect.TypeOf(b):
			args[i] = reflect.ValueOf(b)
		case reflect.TypeOf(files):
			args[i] = reflect.ValueOf(files)
		default:
			args[i] = reflect.Zero(in)
		}
	}
	out := v.Call(args)
	problems, _ := out[0].Interface().([]string)
	return problems
}

// parsed reads a brief written as JSON, the way Docket reads brief.json.
func parsed(t *testing.T, doc obj) *model.Brief {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	b, err := brief.Parse(raw)
	if err != nil {
		t.Fatalf("setup: the brief does not parse: %v", err)
	}
	return b
}

func validate(t *testing.T, doc obj, files []diff.File) []string {
	t.Helper()
	return call(brief.Validate, parsed(t, doc), files)
}

// twoFileDiff is "a.go", whose one hunk adds new line 1, and "b.go", with no
// hunks.
func twoFileDiff() []diff.File {
	return []diff.File{
		{Path: "a.go", Status: "modified", Additions: 1, Hunks: []diff.Hunk{{
			OldStart: 1, NewStart: 1,
			Lines: []diff.Line{{Kind: "+", New: 1, Text: "added"}},
		}}},
		{Path: "b.go", Status: "modified"},
	}
}

func goodDecision() obj {
	return obj{
		"id": "d1", "title": "It is not safe.", "headline": "Not safe.", "question": "Accept?",
		"options": []any{
			obj{"id": "a", "label": "Block", "effect": "blocking", "comment": "Fix it."},
			obj{"id": "b", "label": "Accept", "effect": "accept"},
		},
		"anchor":   obj{"path": "a.go", "line": 1},
		"evidence": []any{obj{"kind": "probe", "title": "a probe"}},
	}
}

// goodBrief is the spec's good brief.
func goodBrief() obj {
	return obj{
		"summary": "Does a thing.",
		"minutes": 5,
		"call":    "needs-you",
		"callWhy": "One question for you.",
		"files": []any{
			obj{"path": "a.go", "look": "read", "why": "The retry loop changes."},
			obj{"path": "b.go", "look": "vouched", "why": "Generated; regenerated and compared."},
		},
		"claims": []any{
			obj{"id": "c1", "text": "It is safe.", "status": "contradicted", "evidence": "probe", "decision": "d1"},
		},
		"decisions": []any{goodDecision()},
	}
}

func list(doc obj, key string) []any {
	l, _ := doc[key].([]any)
	return l
}

func item(doc obj, key string, i int) obj { return list(doc, key)[i].(obj) }

// file is the listed file with path.
func file(doc obj, path string) obj {
	for _, f := range list(doc, "files") {
		if f.(obj)["path"] == path {
			return f.(obj)
		}
	}
	panic("no file " + path)
}

func decision(doc obj) obj { return item(doc, "decisions", 0) }

func option(doc obj, id string) obj {
	for _, o := range decision(doc)["options"].([]any) {
		if o.(obj)["id"] == id {
			return o.(obj)
		}
	}
	panic("no option " + id)
}

func claim(doc obj) obj { return item(doc, "claims", 0) }

func addHot(doc obj, path string) {
	d := decision(doc)
	hot, _ := d["hot"].([]any)
	d["hot"] = append(hot, obj{"path": path})
}

// changes maps each <change> in the spec's tables to what it does to the
// good brief.
var changes = map[string]func(b obj){
	// BRIEF-003
	"summary set to blank spaces": func(b obj) { b["summary"] = "   " },
	"minutes set to 0":            func(b obj) { b["minutes"] = 0 },
	"minutes set to 1":            func(b obj) { b["minutes"] = 1 },
	"call set to merge":           func(b obj) { b["call"] = "merge" },
	"call why set to empty":       func(b obj) { b["callWhy"] = "" },
	// BRIEF-007
	"file b.go listed twice": func(b obj) {
		b["files"] = append(list(b, "files"), obj{"path": "b.go", "look": "vouched", "why": "Generated; regenerated and compared."})
	},
	"file a.go look set to maybe": func(b obj) { file(b, "a.go")["look"] = "maybe" },
	"file b.go why set to empty":  func(b obj) { file(b, "b.go")["why"] = "" },
	"file a.go why set to empty":  func(b obj) { file(b, "a.go")["why"] = "" },
	"file zzz.go added to read": func(b obj) {
		b["files"] = append(list(b, "files"), obj{"path": "zzz.go", "look": "read", "why": "It changes too."})
	},
	// BRIEF-010
	"decision d1 id set to empty":       func(b obj) { decision(b)["id"] = "" },
	"decision d1 added a second time":   func(b obj) { b["decisions"] = append(list(b, "decisions"), goodDecision()) },
	"decision d1 title set to empty":    func(b obj) { decision(b)["title"] = "" },
	"decision d1 question set to empty": func(b obj) { decision(b)["question"] = "" },
	"decision d1 evidence removed":      func(b obj) { delete(decision(b), "evidence") },
	// BRIEF-012
	"only option a kept":            func(b obj) { decision(b)["options"] = []any{option(b, "a")} },
	"option b id set to a":          func(b obj) { option(b, "b")["id"] = "a" },
	"option b id set to empty":      func(b obj) { option(b, "b")["id"] = "" },
	"option b effect set to maybe":  func(b obj) { option(b, "b")["effect"] = "maybe" },
	"option a comment set to empty": func(b obj) { option(b, "a")["comment"] = "" },
	"option a effect set to ask, comment empty": func(b obj) {
		o := option(b, "a")
		o["effect"], o["comment"] = "ask", ""
	},
	// BRIEF-013
	"decision d1 anchor path set to zz.go": func(b obj) { decision(b)["anchor"].(obj)["path"] = "zz.go" },
	"decision d1 hot path q.go added":      func(b obj) { addHot(b, "q.go") },
	"decision d1 hot path b.go added":      func(b obj) { addHot(b, "b.go") },
	// BRIEF-015
	"claim c1 status set to maybe":   func(b obj) { claim(b)["status"] = "maybe" },
	"claim c1 evidence set to empty": func(b obj) { claim(b)["evidence"] = "" },
	"claim c1 decision set to d9":    func(b obj) { claim(b)["decision"] = "d9" },
	"claim c1 decision set to empty": func(b obj) { claim(b)["decision"] = "" },
	"claim c1 proved with no decision": func(b obj) {
		c := claim(b)
		c["status"] = "proved"
		delete(c, "decision")
	},
}

func goodBriefWith(s *brine.Step, change string) obj {
	b := goodBrief()
	f, ok := changes[change]
	s.Assert(ok, "a known change: "+change)
	if ok {
		f(b)
	}
	return b
}

// changeTable runs one of the "Given the good brief with <change>" outlines,
// whose Then reads the problems as a whole or as including one.
func changeTable(t *testing.T, ex *brine.ExampleSpec, pin, then string, check func(s *brine.Step, problems []string)) {
	brine.ScenarioRows(t, ex, pin, func(row *brine.RowSpec) *brine.Steps {
		var b obj
		var problems []string
		return brine.NewSteps().
			Given("the good brief with {change}", func(s *brine.Step) { b = goodBriefWith(s, s.Str("change")) }).
			When("it is validated against the two-file diff", func(s *brine.Step) {
				problems = validate(t, b, twoFileDiff())
			}).
			Then(then, func(s *brine.Step) { check(s, problems) })
	})
}

func problemsAre(s *brine.Step, problems []string) {
	s.Equal(joined(problems), dq(s.Str("problems")))
}

func problemsInclude(s *brine.Step, problems []string) {
	want := dq(s.Str("problem"))
	found := false
	for _, p := range problems {
		if p == want {
			found = true
		}
	}
	s.Assert(found, fmt.Sprintf("the problems %q include %q", problems, want))
}

func countIs(s *brine.Step, problems []string) {
	s.Assert(len(problems) == s.Int("count"), fmt.Sprintf("%d problems, got %q", s.Int("count"), problems))
}

func validateTwoFile(t *testing.T, b *obj, problems *[]string) func(s *brine.Step) {
	return func(s *brine.Step) { *problems = validate(t, *b, twoFileDiff()) }
}

func TestBRIEF_001(t *testing.T) {
	var b obj
	var problems []string
	brine.Scenario(t, specs.BRIEF_001, "0707", brine.NewSteps().
		Given("the good brief", func(s *brine.Step) { b = goodBrief() }).
		When("it is validated against the two-file diff", validateTwoFile(t, &b, &problems)).
		Then("the number of problems is {count}", func(s *brine.Step) { countIs(s, problems) }))
}

func TestBRIEF_002(t *testing.T) {
	var b obj
	var problems []string
	brine.Scenario(t, specs.BRIEF_002, "9622", brine.NewSteps().
		Given("the good brief with summary {summary} and file {file} with no why", func(s *brine.Step) {
			b = goodBrief()
			b["summary"] = s.Str("summary")
			file(b, s.Str("file"))["why"] = ""
		}).
		When("it is validated against the two-file diff", validateTwoFile(t, &b, &problems)).
		Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, problems) }))
}

func TestBRIEF_003(t *testing.T) {
	changeTable(t, specs.BRIEF_003, "c36f", "the problems are {problems}", problemsAre)
}

func TestBRIEF_004(t *testing.T) {
	var b obj
	var problems []string
	brine.Scenario(t, specs.BRIEF_004, "a1b2", brine.NewSteps().
		Given("the good brief without file {file}", func(s *brine.Step) {
			b = goodBrief()
			var kept []any
			for _, f := range list(b, "files") {
				if f.(obj)["path"] != s.Str("file") {
					kept = append(kept, f)
				}
			}
			b["files"] = kept
		}).
		When("it is validated against the two-file diff", validateTwoFile(t, &b, &problems)).
		Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, problems) }))
}

func TestBRIEF_005(t *testing.T) {
	brine.ScenarioRows(t, specs.BRIEF_005, "dc0a", func(row *brine.RowSpec) *brine.Steps {
		var b obj
		var files []diff.File
		var problems []string
		return brine.NewSteps().
			Given("the good brief with no files, no decisions and no claims", func(s *brine.Step) {
				b = goodBrief()
				b["files"], b["decisions"], b["claims"] = []any{}, []any{}, []any{}
			}).
			And("a diff of {count} files named {first}, {second} and so on", func(s *brine.Step) {
				s.Equal(s.Str("first"), "f0.go")
				s.Equal(s.Str("second"), "f1.go")
				for i := 0; i < s.Int("count"); i++ {
					files = append(files, diff.File{Path: fmt.Sprintf("f%d.go", i), Status: "modified"})
				}
			}).
			When("it is validated", func(s *brine.Step) { problems = validate(t, b, files) }).
			Then("the problem about missing files is {problem}", func(s *brine.Step) {
				got := ""
				for _, p := range problems {
					if strings.HasPrefix(p, "these changed files are not listed") {
						got = p
					}
				}
				s.Equal(got, dq(s.Str("problem")))
			})
	})
}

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

func TestBRIEF_006(t *testing.T) {
	brine.ScenarioRows(t, specs.BRIEF_006, "08ed", func(row *brine.RowSpec) *brine.Steps {
		var files []diff.File
		var b obj
		var problems []string
		return brine.NewSteps().
			Given("the sample diff, cut to the renamed file", func(s *brine.Step) {
				for _, f := range diff.Parse(sample) {
					if f.Status == "renamed" {
						files = append(files, f)
					}
				}
				if len(files) != 1 {
					t.Fatalf("setup: the sample diff has %d renamed files", len(files))
				}
			}).
			And("the good brief with no decisions, no claims, and one file to {look} naming {path} with why {why}", func(s *brine.Step) {
				b = goodBrief()
				b["decisions"], b["claims"] = []any{}, []any{}
				b["files"] = []any{obj{"path": s.Str("path"), "look": s.Str("look"), "why": s.Str("why")}}
			}).
			When("it is validated", func(s *brine.Step) { problems = validate(t, b, files) }).
			Then("the number of problems is {count}", func(s *brine.Step) { countIs(s, problems) })
	})
}

func TestBRIEF_007(t *testing.T) {
	changeTable(t, specs.BRIEF_007, "833c", "the problems include {problem}", problemsInclude)
}

func TestBRIEF_008(t *testing.T) {
	var b obj
	var problems []string
	brine.Scenario(t, specs.BRIEF_008, "df6e", brine.NewSteps().
		Given("the good brief with file {file} {look}, why {why}", func(s *brine.Step) {
			b = goodBrief()
			f := file(b, s.Str("file"))
			f["look"], f["why"] = s.Str("look"), s.Str("why")
		}).
		When("it is validated against the two-file diff", validateTwoFile(t, &b, &problems)).
		Then("the number of problems is {count}", func(s *brine.Step) { countIs(s, problems) }))
}

func TestBRIEF_010(t *testing.T) {
	changeTable(t, specs.BRIEF_010, "5037", "the problems include {problem}", problemsInclude)
}

func TestBRIEF_011(t *testing.T) {
	brine.ScenarioRows(t, specs.BRIEF_011, "6eb9", func(row *brine.RowSpec) *brine.Steps {
		var b obj
		var problems []string
		return brine.NewSteps().
			Given("the good brief with decision {decision} headline of {length} characters", func(s *brine.Step) {
				b = goodBrief()
				d := decision(b)
				if d["id"] != s.Str("decision") {
					t.Fatalf("setup: the good brief's decision is %v", d["id"])
				}
				d["headline"] = strings.Repeat("x", s.Int("length"))
			}).
			When("it is validated against the two-file diff", validateTwoFile(t, &b, &problems)).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, problems) })
	})
}

func TestBRIEF_012(t *testing.T) {
	changeTable(t, specs.BRIEF_012, "2dd4", "the problems include {problem}", problemsInclude)
}

func TestBRIEF_013(t *testing.T) {
	changeTable(t, specs.BRIEF_013, "6665", "the problems are {problems}", problemsAre)
}

func TestBRIEF_015(t *testing.T) {
	changeTable(t, specs.BRIEF_015, "80d3", "the problems are {problems}", problemsAre)
}

func TestBRIEF_018(t *testing.T) {
	var text string
	var b *model.Brief
	var err error
	brine.Scenario(t, specs.BRIEF_018, "a60a", brine.NewSteps().
		Given("the file text {open} then a line with the JSON summary {summary} then a line {close}", func(s *brine.Step) {
			text = s.Str("open") + "\n" + fmt.Sprintf(`{"summary": %q}`, s.Str("summary")) + "\n" + s.Str("close") + "\n"
		}).
		When("it is parsed", func(s *brine.Step) { b, err = brief.Parse([]byte(text)) }).
		Then("the summary is {summary}", func(s *brine.Step) {
			s.NoError(err)
			if b != nil {
				s.Equal(b.Summary, s.Str("summary"))
			}
		}))
}

func TestBRIEF_019(t *testing.T) {
	var text string
	var err error
	brine.Scenario(t, specs.BRIEF_019, "06ee", brine.NewSteps().
		Given("the file text {text}", func(s *brine.Step) { text = s.Str("text") }).
		When("it is parsed", func(s *brine.Step) { _, err = brief.Parse([]byte(text)) }).
		Then("the error starts with {prefix}", func(s *brine.Step) {
			s.Assert(err != nil, "an error")
			if err != nil {
				s.Assert(strings.HasPrefix(err.Error(), s.Str("prefix")), fmt.Sprintf("%q starts with %q", err.Error(), s.Str("prefix")))
			}
		}))
}

func TestBRIEF_028(t *testing.T) {
	var out string
	var problems []string
	var lines []string
	brine.Scenario(t, specs.BRIEF_028, "a1e1", brine.NewSteps().
		Given("the out directory {out} and the problems {first} and {second}", func(s *brine.Step) {
			out = s.Str("out")
			problems = []string{dq(s.Str("first")), dq(s.Str("second"))}
		}).
		When("the retry prompt is written", func(s *brine.Step) {
			for _, l := range strings.Split(strings.TrimSpace(brief.RetryPrompt(out, problems)), "\n") {
				if strings.TrimSpace(l) != "" {
					lines = append(lines, l)
				}
			}
		}).
		Then("its first line is {line}", func(s *brine.Step) {
			s.Assert(len(lines) > 0, "the prompt has lines")
			if len(lines) > 0 {
				s.Equal(lines[0], s.Str("line"))
			}
		}).
		And("its bullets are {bullets}", func(s *brine.Step) {
			var bullets []string
			for _, l := range lines {
				if strings.HasPrefix(l, "- ") {
					bullets = append(bullets, l)
				}
			}
			s.Equal(strings.Join(bullets, "; "), dq(s.Str("bullets")))
		}).
		And("its last line is {line}", func(s *brine.Step) {
			s.Assert(len(lines) > 0, "the prompt has lines")
			if len(lines) > 0 {
				s.Equal(lines[len(lines)-1], s.Str("line"))
			}
		}))
}

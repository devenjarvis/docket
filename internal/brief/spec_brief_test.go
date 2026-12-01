package brief_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// dq turns the spec's single quotes into the double quotes the validator
// writes (see the spec's term "single quotes").
func dq(s string) string { return strings.ReplaceAll(s, "'", `"`) }

// joined is the problems as the spec writes them: one string, "; " between.
func joined(problems []string) string { return strings.Join(problems, "; ") }

func ruleSet(ids ...string) map[string]bool {
	m := map[string]bool{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			m[id] = true
		}
	}
	return m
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

func goodBrief() *model.Brief {
	return &model.Brief{
		Summary: "Does a thing.",
		Sections: []model.Section{
			{ID: "s1", Kind: model.Judgment, Title: "A", Files: []model.FileRange{{Path: "a.go"}}},
			{ID: "s2", Kind: model.Mechanical, Title: "B", Proof: "trees equal", Files: []model.FileRange{{Path: "b.go"}}},
		},
		Claims: []model.Claim{
			{ID: "c1", Text: "It is safe.", Status: model.Contradicted, Evidence: "probe", Decision: "d1"},
		},
		Decisions: []model.Decision{goodDecision()},
	}
}

func goodDecision() model.Decision {
	return model.Decision{
		ID: "d1", Section: "s1", Title: "It is not safe.", Headline: "Not safe.", Question: "Accept?", Rule: "R01",
		Options: []model.Option{
			{ID: "a", Label: "Block", Effect: model.Blocking, Comment: "Fix it."},
			{ID: "b", Label: "Accept", Effect: model.Accept},
		},
		Anchor:   model.Anchor{Path: "a.go", Line: 1},
		Evidence: []model.Evidence{{Kind: "probe", Title: "a probe"}},
	}
}

func section(b *model.Brief, id string) *model.Section {
	for i := range b.Sections {
		if b.Sections[i].ID == id {
			return &b.Sections[i]
		}
	}
	panic("no section " + id)
}

// changes maps each <change> in the spec's tables to what it does to the
// good brief.
var changes = map[string]func(b *model.Brief){
	// BRIEF-003
	"summary set to blank spaces": func(b *model.Brief) { b.Summary = "   " },
	"no sections, no decisions and no claims": func(b *model.Brief) {
		b.Sections, b.Decisions, b.Claims = nil, nil, nil
	},
	// BRIEF-007
	"section s2 id set to empty":       func(b *model.Brief) { b.Sections[1].ID = "" },
	"section s2 id set to s1":          func(b *model.Brief) { b.Sections[1].ID = "s1" },
	"section s1 kind set to important": func(b *model.Brief) { section(b, "s1").Kind = "important" },
	"section s1 title set to empty":    func(b *model.Brief) { section(b, "s1").Title = "" },
	"section s2 kind set to skim and proof empty": func(b *model.Brief) {
		s := section(b, "s2")
		s.Kind, s.Proof = model.Skim, ""
	},
	"section s2 files removed":           func(b *model.Brief) { section(b, "s2").Files = nil },
	"section s1 file path set to zzz.go": func(b *model.Brief) { section(b, "s1").Files[0].Path = "zzz.go" },
	// BRIEF-010
	"decision d1 id set to empty":       func(b *model.Brief) { b.Decisions[0].ID = "" },
	"decision d1 added a second time":   func(b *model.Brief) { b.Decisions = append(b.Decisions, goodDecision()) },
	"decision d1 section set to nope":   func(b *model.Brief) { b.Decisions[0].Section = "nope" },
	"decision d1 title set to empty":    func(b *model.Brief) { b.Decisions[0].Title = "" },
	"decision d1 question set to empty": func(b *model.Brief) { b.Decisions[0].Question = "" },
	"decision d1 evidence removed":      func(b *model.Brief) { b.Decisions[0].Evidence = nil },
	// BRIEF-012
	"only option a kept":            func(b *model.Brief) { b.Decisions[0].Options = b.Decisions[0].Options[:1] },
	"option b id set to a":          func(b *model.Brief) { b.Decisions[0].Options[1].ID = "a" },
	"option b id set to empty":      func(b *model.Brief) { b.Decisions[0].Options[1].ID = "" },
	"option b effect set to maybe":  func(b *model.Brief) { b.Decisions[0].Options[1].Effect = "maybe" },
	"option a comment set to empty": func(b *model.Brief) { b.Decisions[0].Options[0].Comment = "" },
	"option a effect set to ask, comment empty": func(b *model.Brief) {
		o := &b.Decisions[0].Options[0]
		o.Effect, o.Comment = model.Ask, ""
	},
	// BRIEF-013
	"decision d1 anchor path set to zz.go": func(b *model.Brief) { b.Decisions[0].Anchor.Path = "zz.go" },
	"decision d1 hot path q.go added": func(b *model.Brief) {
		b.Decisions[0].Hot = append(b.Decisions[0].Hot, model.FileRange{Path: "q.go"})
	},
	"decision d1 hot path b.go added": func(b *model.Brief) {
		b.Decisions[0].Hot = append(b.Decisions[0].Hot, model.FileRange{Path: "b.go"})
	},
	// BRIEF-014
	"decision d1 rule set to R99":  func(b *model.Brief) { b.Decisions[0].Rule = "R99" },
	"decision d1 rule set to repo": func(b *model.Brief) { b.Decisions[0].Rule = "repo" },
	"rule hit R02 with result violated added": func(b *model.Brief) {
		b.RuleHits = append(b.RuleHits, model.RuleHit{Rule: "R02", Result: "violated"})
	},
	"rule hit repo with result passed added": func(b *model.Brief) {
		b.RuleHits = append(b.RuleHits, model.RuleHit{Rule: "repo", Result: "passed"})
	},
	"rule hit R01 with result ok added": func(b *model.Brief) {
		b.RuleHits = append(b.RuleHits, model.RuleHit{Rule: "R01", Result: "ok"})
	},
	// BRIEF-015
	"claim c1 status set to maybe":   func(b *model.Brief) { b.Claims[0].Status = "maybe" },
	"claim c1 evidence set to empty": func(b *model.Brief) { b.Claims[0].Evidence = "" },
	"claim c1 decision set to d9":    func(b *model.Brief) { b.Claims[0].Decision = "d9" },
	"claim c1 decision set to empty": func(b *model.Brief) { b.Claims[0].Decision = "" },
	"claim c1 proved with no decision": func(b *model.Brief) {
		b.Claims[0].Status, b.Claims[0].Decision = model.Proved, ""
	},
	// BRIEF-016
	"decision d1 beforeAfter of kind timeline with nothing else": func(b *model.Brief) {
		b.Decisions[0].BeforeAfter = &model.BeforeAfter{Kind: "timeline"}
	},
	"decision d1 timeline max 10, an empty after, and a before lane api spanning 2 to 11": func(b *model.Brief) {
		b.Decisions[0].BeforeAfter = &model.BeforeAfter{
			Kind: "timeline", Max: 10,
			Before: &model.Timeline{Lanes: []model.Lane{{Label: "api", Spans: []model.Span{{From: 2, To: 11}}}}},
			After:  &model.Timeline{},
		}
	},
	"decision d1 beforeAfter of kind table with no rows": func(b *model.Brief) {
		b.Decisions[0].BeforeAfter = &model.BeforeAfter{Kind: "table"}
	},
	"decision d1 beforeAfter of kind text with no texts": func(b *model.Brief) {
		b.Decisions[0].BeforeAfter = &model.BeforeAfter{Kind: "text"}
	},
	"decision d1 beforeAfter of kind image with only afterText shot.png": func(b *model.Brief) {
		b.Decisions[0].BeforeAfter = &model.BeforeAfter{Kind: "image", AfterText: "shot.png"}
	},
	"context beforeAfter of kind chart": func(b *model.Brief) {
		b.Context = &model.Context{BeforeAfter: &model.BeforeAfter{Kind: "chart"}}
	},
	"decision d1 beforeAfter naming the recording resp, with no kind": func(b *model.Brief) {
		b.Decisions[0].BeforeAfter = &model.BeforeAfter{Run: "resp"}
	},
}

func goodBriefWith(s *brine.Step, change string) *model.Brief {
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
		var b *model.Brief
		var problems []string
		return brine.NewSteps().
			Given("the good brief with {change}", func(s *brine.Step) { b = goodBriefWith(s, s.Str("change")) }).
			When("it is validated against the two-file diff with given rules {rules}", func(s *brine.Step) {
				problems = brief.Validate(b, twoFileDiff(), ruleSet(strings.Split(s.Str("rules"), ",")...))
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

func validateTwoFile(b **model.Brief, problems *[]string) func(s *brine.Step) {
	return func(s *brine.Step) {
		*problems = brief.Validate(*b, twoFileDiff(), ruleSet(strings.Split(s.Str("rules"), ",")...))
	}
}

func TestBRIEF_001(t *testing.T) {
	var b *model.Brief
	var problems []string
	brine.Scenario(t, specs.BRIEF_001, "be9b", brine.NewSteps().
		Given("the good brief", func(s *brine.Step) { b = goodBrief() }).
		When("it is validated against the two-file diff with given rules {rules}", validateTwoFile(&b, &problems)).
		Then("the number of problems is {count}", func(s *brine.Step) {
			countIs(s, problems)
		}))
}

func TestBRIEF_002(t *testing.T) {
	var b *model.Brief
	var problems []string
	brine.Scenario(t, specs.BRIEF_002, "45ad", brine.NewSteps().
		Given("the good brief with summary {summary} and section {section} with no proof", func(s *brine.Step) {
			b = goodBrief()
			b.Summary = s.Str("summary")
			section(b, s.Str("section")).Proof = ""
		}).
		When("it is validated against the two-file diff with given rules {rules}", validateTwoFile(&b, &problems)).
		Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, problems) }))
}

func TestBRIEF_003(t *testing.T) {
	changeTable(t, specs.BRIEF_003, "9277", "the problems are {problems}", problemsAre)
}

func TestBRIEF_004(t *testing.T) {
	var b *model.Brief
	var problems []string
	brine.Scenario(t, specs.BRIEF_004, "37de", brine.NewSteps().
		Given("the good brief without section {section}", func(s *brine.Step) {
			b = goodBrief()
			var kept []model.Section
			for _, sec := range b.Sections {
				if sec.ID != s.Str("section") {
					kept = append(kept, sec)
				}
			}
			b.Sections = kept
		}).
		When("it is validated against the two-file diff with given rules {rules}", validateTwoFile(&b, &problems)).
		Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, problems) }))
}

func TestBRIEF_005(t *testing.T) {
	brine.ScenarioRows(t, specs.BRIEF_005, "ed67", func(row *brine.RowSpec) *brine.Steps {
		var b *model.Brief
		var files []diff.File
		var problems []string
		return brine.NewSteps().
			Given("a brief with summary {summary} and no sections", func(s *brine.Step) {
				b = &model.Brief{Summary: s.Str("summary")}
			}).
			And("a diff of {count} files named {first}, {second} and so on", func(s *brine.Step) {
				s.Equal(s.Str("first"), "f0.go")
				s.Equal(s.Str("second"), "f1.go")
				for i := 0; i < s.Int("count"); i++ {
					files = append(files, diff.File{Path: fmt.Sprintf("f%d.go", i), Status: "modified"})
				}
			}).
			When("it is validated with no given rules", func(s *brine.Step) {
				problems = brief.Validate(b, files, map[string]bool{})
			}).
			Then("the problem about missing files is {problem}", func(s *brine.Step) {
				// The missing-files problem may follow "sections is empty" in
				// the same line; take the part about missing files.
				got := ""
				for _, part := range strings.Split(joined(problems), "; ") {
					if strings.HasPrefix(part, "these changed files are in no section") {
						got = part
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
	brine.ScenarioRows(t, specs.BRIEF_006, "c016", func(row *brine.RowSpec) *brine.Steps {
		var files []diff.File
		var b *model.Brief
		var problems []string
		return brine.NewSteps().
			Given("the sample diff, cut to the renamed file", func(s *brine.Step) {
				for _, f := range diff.Parse(sample) {
					if f.Status == "renamed" {
						files = append(files, f)
					}
				}
				s.Equal(len(files), 1)
			}).
			And("a brief with summary {summary} and one judgment section {id} titled {title} naming {path}", func(s *brine.Step) {
				b = &model.Brief{Summary: s.Str("summary"), Sections: []model.Section{{
					ID: s.Str("id"), Kind: model.Judgment, Title: s.Str("title"),
					Files: []model.FileRange{{Path: s.Str("path")}},
				}}}
			}).
			When("it is validated with no given rules", func(s *brine.Step) {
				problems = brief.Validate(b, files, map[string]bool{})
			}).
			Then("the number of problems is {count}", func(s *brine.Step) {
				countIs(s, problems)
			})
	})
}

func TestBRIEF_007(t *testing.T) {
	changeTable(t, specs.BRIEF_007, "4175", "the problems include {problem}", problemsInclude)
}

func TestBRIEF_008(t *testing.T) {
	var b *model.Brief
	var problems []string
	brine.Scenario(t, specs.BRIEF_008, "4ad3", brine.NewSteps().
		Given("the good brief with section {section} kind {kind} and proof {proof}", func(s *brine.Step) {
			b = goodBrief()
			sec := section(b, s.Str("section"))
			sec.Kind, sec.Proof = s.Str("kind"), s.Str("proof")
		}).
		When("it is validated against the two-file diff with given rules {rules}", validateTwoFile(&b, &problems)).
		Then("the number of problems is {count}", func(s *brine.Step) {
			countIs(s, problems)
		}))
}

func TestBRIEF_009(t *testing.T) {
	brine.ScenarioRows(t, specs.BRIEF_009, "7078", func(row *brine.RowSpec) *brine.Steps {
		var b *model.Brief
		var problems []string
		return brine.NewSteps().
			Given("the good brief with section {section} naming {path} with range {start} to {end}", func(s *brine.Step) {
				b = goodBrief()
				sec := section(b, s.Str("section"))
				sec.Files = []model.FileRange{{Path: s.Str("path"), Ranges: [][2]int{{s.Int("start"), s.Int("end")}}}}
			}).
			When("it is validated against the two-file diff with given rules {rules}", validateTwoFile(&b, &problems)).
			Then("the number of problems is {count}", func(s *brine.Step) {
				countIs(s, problems)
			}).
			And("the problems are {problems}", func(s *brine.Step) { problemsAre(s, problems) })
	})
}

func TestBRIEF_010(t *testing.T) {
	changeTable(t, specs.BRIEF_010, "2d59", "the problems include {problem}", problemsInclude)
}

func TestBRIEF_011(t *testing.T) {
	brine.ScenarioRows(t, specs.BRIEF_011, "029e", func(row *brine.RowSpec) *brine.Steps {
		var b *model.Brief
		var problems []string
		return brine.NewSteps().
			Given("the good brief with decision {decision} headline of {length} characters", func(s *brine.Step) {
				b = goodBrief()
				s.Equal(b.Decisions[0].ID, s.Str("decision"))
				b.Decisions[0].Headline = strings.Repeat("x", s.Int("length"))
			}).
			When("it is validated against the two-file diff with given rules {rules}", validateTwoFile(&b, &problems)).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, problems) })
	})
}

func TestBRIEF_012(t *testing.T) {
	changeTable(t, specs.BRIEF_012, "e429", "the problems include {problem}", problemsInclude)
}

func TestBRIEF_013(t *testing.T) {
	changeTable(t, specs.BRIEF_013, "97d4", "the problems are {problems}", problemsAre)
}

func TestBRIEF_014(t *testing.T) {
	changeTable(t, specs.BRIEF_014, "05b5", "the problems are {problems}", problemsAre)
}

func TestBRIEF_015(t *testing.T) {
	changeTable(t, specs.BRIEF_015, "a56b", "the problems are {problems}", problemsAre)
}

func TestBRIEF_016(t *testing.T) {
	changeTable(t, specs.BRIEF_016, "49f3", "the problems are {problems}", problemsAre)
}

func TestBRIEF_017(t *testing.T) {
	brine.ScenarioRows(t, specs.BRIEF_017, "2418", func(row *brine.RowSpec) *brine.Steps {
		var b *model.Brief
		var ran map[string]bool
		var problems []string
		return brine.NewSteps().
			Given("a brief whose decision {decision} credits lens {lens}", func(s *brine.Step) {
				d := goodDecision()
				d.ID, d.Lens = s.Str("decision"), s.Str("lens")
				b = &model.Brief{Summary: "x", Decisions: []model.Decision{d}}
			}).
			And("the lenses that ran are {ran}", func(s *brine.Step) {
				ran = ruleSet(strings.Split(s.Str("ran"), ",")...)
			}).
			When("its lenses are validated", func(s *brine.Step) {
				problems = brief.ValidateLenses(b, ran)
			}).
			Then("the problems are {problems}", func(s *brine.Step) { problemsAre(s, problems) })
	})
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

func parseRanges(text string) [][2]int {
	if text == "none" {
		return nil
	}
	var a, b int
	if _, err := fmt.Sscanf(text, "%d to %d", &a, &b); err != nil {
		panic("bad ranges " + text)
	}
	return [][2]int{{a, b}}
}

func TestBRIEF_026(t *testing.T) {
	brine.ScenarioRows(t, specs.BRIEF_026, "1108", func(row *brine.RowSpec) *brine.Steps {
		var files []diff.File
		var b *model.Brief
		return brine.NewSteps().
			Given("the sample diff", func(s *brine.Step) { files = diff.Parse(sample) }).
			And("a brief whose section {section} names {path} with ranges {ranges} and says it has {lines} lines", func(s *brine.Step) {
				b = &model.Brief{Summary: "x", Sections: []model.Section{{
					ID: s.Str("section"), Kind: model.Judgment, Title: "T",
					Files: []model.FileRange{{Path: s.Str("path"), Ranges: parseRanges(s.Str("ranges"))}},
					Lines: s.Int("lines"),
				}}}
			}).
			When("its line counts are filled in", func(s *brine.Step) { brief.Fill(b, files) }).
			Then("section {section} has {lines} lines", func(s *brine.Step) {
				s.Equal(section(b, s.Str("section")).Lines, s.Int("lines"))
			})
	})
}

func TestBRIEF_027(t *testing.T) {
	var files []diff.File
	var b *model.Brief
	brine.Scenario(t, specs.BRIEF_027, "1f9a", brine.NewSteps().
		Given("the sample diff", func(s *brine.Step) { files = diff.Parse(sample) }).
		And("a brief whose section {section} names {first} and {second} with no ranges", func(s *brine.Step) {
			b = &model.Brief{Summary: "x", Sections: []model.Section{{
				ID: s.Str("section"), Kind: model.Judgment, Title: "T",
				Files: []model.FileRange{{Path: s.Str("first")}, {Path: s.Str("second")}},
			}}}
		}).
		When("its line counts are filled in", func(s *brine.Step) { brief.Fill(b, files) }).
		Then("section {section} has {lines} lines", func(s *brine.Step) {
			s.Equal(section(b, s.Str("section")).Lines, s.Int("lines"))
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

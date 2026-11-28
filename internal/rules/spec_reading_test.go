package rules_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/rules"
	"github.com/devenjarvis/docket/specs"
)

func openRules(t *testing.T) *rules.Store {
	t.Helper()
	rs, err := rules.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func save(t *testing.T, rs *rules.Store, r model.Rule) model.Rule {
	t.Helper()
	if r.Text == "" {
		r.Text = "Rule " + r.ID + "."
	}
	got, err := rs.Save(r, "set up by the test")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func ids(rs []model.Rule) string {
	var out []string
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return strings.Join(out, ", ")
}

// READ-026: Which rules hold where
func TestREAD_026(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_026, "4b51", func(row *brine.RowSpec) *brine.Steps {
		rs := openRules(t)
		var got []model.Rule
		var err error
		return brine.NewSteps().
			Given("rule {r1} scoped {s1}, rule {r2} scoped {s2}, rule {r3} retired, and rule {r4} scoped {s4} except {except}", func(s *brine.Step) {
				save(t, rs, model.Rule{ID: s.Str("r1"), Scope: s.Str("s1"), Severity: "note", Status: "active"})
				save(t, rs, model.Rule{ID: s.Str("r2"), Scope: s.Str("s2"), Severity: "note", Status: "active"})
				save(t, rs, model.Rule{ID: s.Str("r3"), Scope: "everywhere", Severity: "note", Status: "retired"})
				save(t, rs, model.Rule{ID: s.Str("r4"), Scope: s.Str("s4"), Except: []string{s.Str("except")}, Severity: "note", Status: "active"})
			}).
			When("the rules for {repo} are listed", func(s *brine.Step) {
				got, err = rs.ForRepo(s.Str("repo"))
			}).
			Then("they are {ids}", func(s *brine.Step) {
				s.NoError(err)
				s.Equal(ids(got), s.Str("ids"))
			})
	})
}

// READ-027: A rule file with no id or no sentence is skipped
func TestREAD_027(t *testing.T) {
	rs := openRules(t)
	var got []model.Rule
	var err error
	brine.Scenario(t, specs.READ_027, "d48c", brine.NewSteps().
		Given("the rule files {f1} with id {id1} and text {text}, and {f2} with id {id2} and no text", func(s *brine.Step) {
			write := func(name, body string) {
				if err := os.WriteFile(filepath.Join(rs.Dir(), name), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			front := func(id string) string {
				return "---\nid: " + id + "\nscope: everywhere\nseverity: note\nstatus: active\ncreated: 2026-11-01\n---\n"
			}
			write(s.Str("f1"), front(s.Str("id1"))+s.Str("text")+"\n")
			write(s.Str("f2"), front(s.Str("id2")))
		}).
		When("the rules are listed", func(s *brine.Step) {
			got, err = rs.List()
		}).
		Then("the ids are {ids}", func(s *brine.Step) {
			s.NoError(err)
			s.Equal(ids(got), s.Str("ids"))
		}))
}

// READ-028: The next id
func TestREAD_028(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_028, "7102", func(row *brine.RowSpec) *brine.Steps {
		rs := openRules(t)
		var saved model.Rule
		var err error
		return brine.NewSteps().
			Given("the rulebook holds {existing}", func(s *brine.Step) {
				if s.Str("existing") == "" {
					return
				}
				for _, id := range strings.Split(s.Str("existing"), ", ") {
					save(t, rs, model.Rule{ID: id, Scope: "everywhere", Severity: "note", Status: "active"})
				}
			}).
			When("a rule {text} with no id is saved", func(s *brine.Step) {
				saved, err = rs.Save(model.Rule{Text: s.Str("text")}, "a new rule")
			}).
			Then("its id is {id}", func(s *brine.Step) {
				s.NoError(err)
				s.Equal(saved.ID, s.Str("id"))
			}).
			And("its scope is {scope}", func(s *brine.Step) {
				s.Equal(saved.Scope, s.Str("scope"))
			}).
			And("its severity is {severity}", func(s *brine.Step) {
				s.Equal(saved.Severity, s.Str("severity"))
			}).
			And("its status is {status}", func(s *brine.Step) {
				s.Equal(saved.Status, s.Str("status"))
			})
	})
}

// READ-029: A rule with no sentence is refused
func TestREAD_029(t *testing.T) {
	var rs *rules.Store
	var err error
	brine.Scenario(t, specs.READ_029, "65ce", brine.NewSteps().
		Given("an empty rulebook", func(s *brine.Step) {
			rs = openRules(t)
		}).
		When("a rule with the text {text} is saved", func(s *brine.Step) {
			_, err = rs.Save(model.Rule{Text: s.Str("text")}, "a new rule")
		}).
		Then("the error is {text}", func(s *brine.Step) {
			s.Assert(err != nil, "an error")
			if err != nil {
				s.Equal(err.Error(), s.Str("text"))
			}
		}))
}

// READ-030: Counting and moving a verdict
func TestREAD_030(t *testing.T) {
	var rs *rules.Store
	var id, first string
	stats := func() model.RuleStats {
		r, ok := rs.Get(id)
		if !ok {
			t.Fatalf("no rule %s", id)
		}
		return r.Stats
	}
	brine.Scenario(t, specs.READ_030, "b4a8", brine.NewSteps().
		Given("an empty rulebook", func(s *brine.Step) {
			rs = openRules(t)
		}).
		When("rule {id} is recorded {verdict} with no earlier verdict", func(s *brine.Step) {
			id, first = s.Str("id"), s.Str("verdict")
			// The rule has to be in the rulebook for its counts to be read back.
			save(t, rs, model.Rule{ID: id, Scope: "everywhere", Severity: "note", Status: "active"})
			rs.Record(id, "", first)
		}).
		And("then recorded {verdict} over the earlier {earlier}", func(s *brine.Step) {
			rs.Record(id, s.Str("earlier"), s.Str("verdict"))
		}).
		Then("its fired count is {n}", func(s *brine.Step) {
			s.Equal(stats().Fired, s.Int("n"))
		}).
		And("its agreed count is {n}", func(s *brine.Step) {
			s.Equal(stats().Agreed, s.Int("n"))
		}).
		And("its overrode count is {n}", func(s *brine.Step) {
			s.Equal(stats().Overrode, s.Int("n"))
		}))
}

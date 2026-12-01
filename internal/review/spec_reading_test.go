package review_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/acp/acptest"
	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/ledger"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/specs"
)

// The test binary also serves acptest's scripted agent, which acts on the
// [run:CMD] markers in its prompts, for the examples where the agent asks
// Docket to run a command. init runs before engine_test.go's TestMain.
func init() {
	if os.Getenv("DOCKET_TEST_ACPTEST") == "1" {
		_ = (&acptest.Agent{}).Serve(os.Stdin, os.Stdout)
		os.Exit(0)
	}
}

func acptestCommand() string {
	self, _ := os.Executable()
	return fmt.Sprintf("DOCKET_TEST_ACPTEST=1 %q", self)
}

// lensesOn leaves the first n lenses, in their order, on and the rest off.
func lensesOn(n int) func(*review.Engine, string) {
	return func(eng *review.Engine, _ string) {
		all, err := eng.Lenses.List()
		if err != nil {
			panic(err)
		}
		for i, l := range all {
			l.On = i < n
			if _, err := eng.Lenses.Save(l); err != nil {
				panic(err)
			}
		}
	}
}

// waitDone waits for a read to finish, ready or failed.
func waitDone(t *testing.T, eng *review.Engine, key string) *review.View {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if v, ok := eng.Get(key); ok && (v.Status == "ready" || v.Status == "failed") {
			return v
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s never finished reading", key)
	return nil
}

// criticIs says whether a critic run is in the state the spec names.
func criticIs(c *model.CriticRun, state string) bool {
	switch state {
	case "absent":
		return c == nil
	case "failed":
		return c != nil && c.Failed
	}
	panic("unknown critic state " + state)
}

func ledgerEntry(t *testing.T, home, kind string, number int) (ledger.Entry, bool) {
	t.Helper()
	all, err := ledger.Open(home).All()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		if e.Kind == kind && e.Number == number {
			return e, true
		}
	}
	return ledger.Entry{}, false
}

func prNumber(t *testing.T, key string) int {
	t.Helper()
	_, _, n, ok := model.ParseRef(key)
	if !ok {
		t.Fatalf("not a pull request: %q", key)
	}
	return n
}

// READ-002: A single read
func TestREAD_002(t *testing.T) {
	var strategy, home string
	var v *review.View
	brine.Scenario(t, specs.READ_002, "f5fe", brine.NewSteps().
		Given("the reading strategy is {strategy}", func(s *brine.Step) {
			strategy = s.Str("strategy")
		}).
		When("pull request {key} is read", func(s *brine.Step) {
			var eng *review.Engine
			eng, home = start(t, withStrategy(strategy, ""))
			v = waitReady(t, eng, s.Str("key"))
		}).
		Then("the review's strategy is {strategy}", func(s *brine.Step) {
			s.Equal(v.Strategy, s.Str("strategy"))
		}).
		And("it has {n} lens runs", func(s *brine.Step) {
			s.Equal(len(v.Lenses), s.Int("n"))
		}).
		And("its critic run is {state}", func(s *brine.Step) {
			s.Assert(criticIs(v.Critic, s.Str("state")), "critic run "+s.Str("state"))
		}).
		And("the ledger's read entry for number {number} has strategy {strategy}", func(s *brine.Step) {
			e, ok := ledgerEntry(t, home, ledger.KindRead, s.Int("number"))
			s.Assert(ok, "a read entry")
			s.Equal(e.Strategy, s.Str("strategy"))
		}))
}

// READ-003: The built-in panel feeds the lead reader
func TestREAD_003(t *testing.T) {
	var strategy, home string
	var v *review.View
	var setup []func(*review.Engine, string)
	brine.Scenario(t, specs.READ_003, "4f7a", brine.NewSteps().
		Given("the reading strategy is {strategy}", func(s *brine.Step) {
			strategy = s.Str("strategy")
		}).
		And("the {n} built-in lenses are as shipped, with {off} off", func(s *brine.Step) {
			n, off := s.Int("n"), s.Str("off")
			setup = append(setup, func(eng *review.Engine, _ string) {
				all, err := eng.Lenses.List()
				if err != nil || len(all) != n {
					t.Fatalf("a fresh home has %d lenses (%v)", len(all), err)
				}
				for _, l := range all {
					if !l.Builtin || l.Edited || l.On == (l.ID == off) {
						t.Fatalf("lens %+v is not as shipped", l)
					}
				}
			})
		}).
		When("pull request {key} is read", func(s *brine.Step) {
			var eng *review.Engine
			eng, home = start(t, append([]func(*review.Engine, string){withStrategy(strategy, "")}, setup...)...)
			v = waitReady(t, eng, s.Str("key"))
		}).
		Then("the review's strategy is {strategy}", func(s *brine.Step) {
			s.Equal(v.Strategy, s.Str("strategy"))
		}).
		And("it has {n} lens runs", func(s *brine.Step) {
			s.Equal(len(v.Lenses), s.Int("n"))
		}).
		And("every lens run's model is the agent's smallest model {model}", func(s *brine.Step) {
			s.Assert(len(v.Lenses) > 0, "lens runs")
			for _, r := range v.Lenses {
				s.Equal(r.Model, s.Str("model"))
			}
		}).
		And("no lens run is for {id}", func(s *brine.Step) {
			for _, r := range v.Lenses {
				s.NotEqual(r.ID, s.Str("id"))
			}
		}).
		And("the review's model is not {model}", func(s *brine.Step) {
			s.NotEqual(v.Model, s.Str("model"))
		}).
		And("lenses.json names the lens {id}", func(s *brine.Step) {
			b, err := os.ReadFile(filepath.Join(filepath.Dir(v.OutDir), "lenses.json"))
			s.NoError(err)
			s.Contains(string(b), `"`+s.Str("id")+`"`)
		}))
	_ = home
}

// READ-004: The ledger records the panel and splits usage by model
func TestREAD_004(t *testing.T) {
	var strategy, home string
	var on int
	var e ledger.Entry
	brine.Scenario(t, specs.READ_004, "8353", brine.NewSteps().
		Given("the reading strategy is {strategy}", func(s *brine.Step) {
			strategy = s.Str("strategy")
		}).
		And("{n} lenses are on", func(s *brine.Step) {
			on = s.Int("n")
		}).
		When("pull request {key} is read", func(s *brine.Step) {
			var eng *review.Engine
			eng, home = start(t, withStrategy(strategy, ""), lensesOn(on))
			waitReady(t, eng, s.Str("key"))
		}).
		Then("the ledger's read entry for number {number} has strategy {strategy}", func(s *brine.Step) {
			var ok bool
			e, ok = ledgerEntry(t, home, ledger.KindRead, s.Int("number"))
			s.Assert(ok, "a read entry")
			s.Equal(e.Strategy, s.Str("strategy"))
		}).
		And("it has {n} lens runs", func(s *brine.Step) {
			s.Equal(len(e.Lenses), s.Int("n"))
		}).
		And("its usage is split across at least {n} models", func(s *brine.Step) {
			models := map[string]bool{}
			for _, u := range e.Usage {
				models[u.Model] = true
			}
			s.Assert(len(models) >= s.Int("n"), fmt.Sprintf("usage across %d models: %+v", len(models), e.Usage))
		}))
}

// READ-005: Everything on the small model
func TestREAD_005(t *testing.T) {
	var strategy string
	var on int
	var v *review.View
	brine.Scenario(t, specs.READ_005, "3aea", brine.NewSteps().
		Given("the reading strategy is {strategy}", func(s *brine.Step) {
			strategy = s.Str("strategy")
		}).
		And("{n} lenses are on", func(s *brine.Step) {
			on = s.Int("n")
		}).
		When("pull request {key} is read", func(s *brine.Step) {
			eng, _ := start(t, withStrategy(strategy, ""), lensesOn(on))
			v = waitReady(t, eng, s.Str("key"))
		}).
		Then("the review's model is {model}", func(s *brine.Step) {
			s.Equal(v.Model, s.Str("model"))
		}).
		And("it has {n} lens runs", func(s *brine.Step) {
			s.Equal(len(v.Lenses), s.Int("n"))
		}))
}

// READ-006: No lens on
func TestREAD_006(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_006, "92a8", func(row *brine.RowSpec) *brine.Steps {
		var strategy string
		var v *review.View
		return brine.NewSteps().
			Given("the reading strategy is {strategy}", func(s *brine.Step) {
				strategy = s.Str("strategy")
			}).
			And("every lens is off", func(s *brine.Step) {}).
			When("pull request {key} is read", func(s *brine.Step) {
				eng, _ := start(t, withStrategy(strategy, ""), lensesOn(0))
				v = waitReady(t, eng, s.Str("key"))
			}).
			Then("the review's strategy is {strategy}", func(s *brine.Step) {
				s.Equal(v.Strategy, s.Str("strategy"))
			}).
			And("it has {n} lens runs", func(s *brine.Step) {
				s.Equal(len(v.Lenses), s.Int("n"))
			})
	})
}

// READ-013: Kept counts follow the brief's decisions
func TestREAD_013(t *testing.T) {
	var strategy string
	var v *review.View
	brine.Scenario(t, specs.READ_013, "45c1", brine.NewSteps().
		Given("the reading strategy is {strategy}", func(s *brine.Step) {
			strategy = s.Str("strategy")
		}).
		// The scripted agent's lead brief of #4127 has three decisions, each
		// crediting a lens of the panel.
		And("the lead reader's brief has {n} decisions, each naming a lens that ran", func(s *brine.Step) {}).
		When("pull request {key} is read", func(s *brine.Step) {
			eng, _ := start(t, withStrategy(strategy, ""))
			v = waitReady(t, eng, s.Str("key"))
		}).
		Then("the lens runs' kept counts add up to {n}", func(s *brine.Step) {
			kept := 0
			for _, r := range v.Lenses {
				kept += r.Kept
			}
			s.Equal(kept, s.Int("n"))
		}))
}

// READ-014: The critic removes one of three decisions
func TestREAD_014(t *testing.T) {
	var strategy, key, home string
	var v *review.View
	brine.Scenario(t, specs.READ_014, "c581", brine.NewSteps().
		Given("the reading strategy is {strategy}", func(s *brine.Step) {
			strategy = s.Str("strategy")
		}).
		// The scripted agent's first brief of #4127 has three decisions, and
		// its critic removes the last.
		And("the first brief of {key} has {n} decisions", func(s *brine.Step) {
			key = s.Str("key")
		}).
		And("the critic removes the last decision", func(s *brine.Step) {}).
		When("the pull request is read", func(s *brine.Step) {
			var eng *review.Engine
			eng, home = start(t, withStrategy(strategy, ""))
			v = waitReady(t, eng, key)
		}).
		Then("the brief has {n} decisions", func(s *brine.Step) {
			s.Equal(len(v.Brief.Decisions), s.Int("n"))
		}).
		And("the critic run lists {n} dropped decision and is not {state}", func(s *brine.Step) {
			s.Assert(v.Critic != nil, "a critic run")
			if v.Critic != nil {
				s.Equal(len(v.Critic.Dropped), s.Int("n"))
			}
			s.Assert(!criticIs(v.Critic, s.Str("state")), "critic run not "+s.Str("state"))
		}).
		And("the work log has an entry starting {prefix}", func(s *brine.Step) {
			found := false
			for _, w := range v.Brief.Work {
				found = found || strings.HasPrefix(w.Did, s.Str("prefix"))
			}
			s.Assert(found, "a work entry starting "+s.Str("prefix"))
		}).
		And("the review's out directory holds {file}", func(s *brine.Step) {
			_, err := os.Stat(filepath.Join(v.OutDir, s.Str("file")))
			s.NoError(err)
		}).
		And("the ledger's read entry has strategy {strategy} and {n} dropped", func(s *brine.Step) {
			e, ok := ledgerEntry(t, home, ledger.KindRead, prNumber(t, key))
			s.Assert(ok, "a read entry")
			s.Equal(e.Strategy, s.Str("strategy"))
			s.Equal(e.Dropped, s.Int("n"))
		}))
}

// readyWithRule starts the engine, waits for key and checks the decision is
// raised by the rule.
func readyWithRule(t *testing.T, key, decision, rule string) *review.Engine {
	t.Helper()
	eng, _ := start(t)
	v := waitReady(t, eng, key)
	for _, d := range v.Brief.Decisions {
		if d.ID == decision {
			if d.Rule != rule {
				t.Fatalf("decision %s is raised by rule %q", decision, d.Rule)
			}
			return eng
		}
	}
	t.Fatalf("no decision %s", decision)
	return nil
}

// READ-031: Acting on a rule's decision counts as useful
func TestREAD_031(t *testing.T) {
	var eng *review.Engine
	var key, decision string
	var before model.Rule
	brine.Scenario(t, specs.READ_031, "d3a2", brine.NewSteps().
		Given("the review of {key} is ready, with decision {decision} raised by rule {rule}", func(s *brine.Step) {
			key = s.Str("key")
			eng = readyWithRule(t, key, s.Str("decision"), s.Str("rule"))
			before, _ = eng.Rules.Get(s.Str("rule"))
		}).
		When("the reviewer answers {decision} with {option} and no feedback", func(s *brine.Step) {
			decision = s.Str("decision")
			if err := eng.SetAnswer(key, decision, model.Answer{Option: s.Str("option")}); err != nil {
				t.Fatal(err)
			}
		}).
		Then("the answer's feedback is {feedback}", func(s *brine.Step) {
			v, _ := eng.Get(key)
			s.Equal(v.Answers[decision].Feedback, s.Str("feedback"))
		}).
		And("rule {rule}'s agreed count rises by {n}", func(s *brine.Step) {
			after, _ := eng.Rules.Get(s.Str("rule"))
			s.Equal(after.Stats.Agreed-before.Stats.Agreed, s.Int("n"))
		}))
}

// READ-032: Saying a rule does not hold here exempts the repository
func TestREAD_032(t *testing.T) {
	var eng *review.Engine
	var key string
	brine.Scenario(t, specs.READ_032, "9bb6", brine.NewSteps().
		Given("the review of {key} is ready, with decision {decision} raised by rule {rule} scoped {scope}", func(s *brine.Step) {
			key = s.Str("key")
			eng = readyWithRule(t, key, s.Str("decision"), s.Str("rule"))
			if r, _ := eng.Rules.Get(s.Str("rule")); r.Scope != s.Str("scope") {
				t.Fatalf("rule %s is scoped %q", r.ID, r.Scope)
			}
		}).
		When("the reviewer answers {decision} with {option} and feedback {feedback}", func(s *brine.Step) {
			if err := eng.SetAnswer(key, s.Str("decision"), model.Answer{Option: s.Str("option"), Feedback: s.Str("feedback")}); err != nil {
				t.Fatal(err)
			}
		}).
		Then("rule {rule} excepts {repo}", func(s *brine.Step) {
			r, _ := eng.Rules.Get(s.Str("rule"))
			s.Equal(strings.Join(r.Except, ", "), s.Str("repo"))
		}).
		And("the rules for {repo} do not include {rule}", func(s *brine.Step) {
			rs, err := eng.Rules.ForRepo(s.Str("repo"))
			s.NoError(err)
			for _, r := range rs {
				s.NotEqual(r.ID, s.Str("rule"))
			}
		}))
}

// READ-033: Saying stop retires a rule
func TestREAD_033(t *testing.T) {
	var eng *review.Engine
	var key string
	brine.Scenario(t, specs.READ_033, "1089", brine.NewSteps().
		Given("the review of {key} is ready, with decision {decision} raised by rule {rule}", func(s *brine.Step) {
			key = s.Str("key")
			eng = readyWithRule(t, key, s.Str("decision"), s.Str("rule"))
		}).
		When("the reviewer answers {decision} with {option} and feedback {feedback}", func(s *brine.Step) {
			if err := eng.SetAnswer(key, s.Str("decision"), model.Answer{Option: s.Str("option"), Feedback: s.Str("feedback")}); err != nil {
				t.Fatal(err)
			}
		}).
		Then("rule {rule}'s status is {status}", func(s *brine.Step) {
			r, _ := eng.Rules.Get(s.Str("rule"))
			s.Equal(r.Status, s.Str("status"))
		}))
}

// READ-037: Naming an area
func TestREAD_037(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_037, "e8f6", func(row *brine.RowSpec) *brine.Steps {
		var path, area string
		return brine.NewSteps().
			Given("the file {path}", func(s *brine.Step) {
				path = s.Str("path")
			}).
			When("its area is named", func(s *brine.Step) {
				area = review.Area(path)
			}).
			Then("it is {area}", func(s *brine.Step) {
				s.Equal(area, s.Str("area"))
			})
	})
}

// sectionAreas lists the areas of a brief's sections of one kind.
func sectionAreas(b *model.Brief, kind string) map[string]bool {
	out := map[string]bool{}
	for _, sec := range b.Sections {
		if sec.Kind != kind {
			continue
		}
		for _, f := range sec.Files {
			out[review.Area(f.Path)] = true
		}
	}
	return out
}

// READ-038: Posting a review updates the familiarity map
func TestREAD_038(t *testing.T) {
	var eng *review.Engine
	var home, repoName, key string
	brine.Scenario(t, specs.READ_038, "7f7e", brine.NewSteps().
		Given("the familiarity map has {repo} area {area} seen in {n} reviews", func(s *brine.Step) {
			// The demo seeds the reviewer's map.
			eng, home = start(t)
			repoName = s.Str("repo")
			if got := review.LoadMap(home)[repoName][s.Str("area")].Reviews; got != s.Int("n") {
				t.Fatalf("the map has %s seen in %d reviews", s.Str("area"), got)
			}
		}).
		And("the brief of {key} has judgment sections in {j1} and {j2} and a skim section in {skim}", func(s *brine.Step) {
			key = s.Str("key")
			v := waitReady(t, eng, key)
			judged, skimmed := sectionAreas(v.Brief, model.Judgment), sectionAreas(v.Brief, model.Skim)
			if !judged[s.Str("j1")] || !judged[s.Str("j2")] || !skimmed[s.Str("skim")] || judged[s.Str("skim")] {
				t.Fatalf("judgment areas %v, skim areas %v", judged, skimmed)
			}
		}).
		When("the reviewer answers every decision and posts without opening any section", func(s *brine.Step) {
			v, _ := eng.Get(key)
			for _, d := range v.Brief.Decisions {
				if err := eng.SetAnswer(key, d.ID, model.Answer{Option: "accept"}); err != nil {
					t.Fatal(err)
				}
			}
			draft, err := eng.Compose(key, false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := eng.Post(context.Background(), key, review.PostInput{Event: draft.Event, Comments: draft.Comments}); err != nil {
				t.Fatal(err)
			}
		}).
		Then("the map has {area} seen in {n} reviews", func(s *brine.Step) {
			s.Equal(review.LoadMap(home)[repoName][s.Str("area")].Reviews, s.Int("n"))
		}).
		And("it has {area} seen in {n} review", func(s *brine.Step) {
			s.Equal(review.LoadMap(home)[repoName][s.Str("area")].Reviews, s.Int("n"))
		}).
		And("it has no area {area}", func(s *brine.Step) {
			_, ok := review.LoadMap(home)[repoName][s.Str("area")]
			s.Assert(!ok, "no area "+s.Str("area"))
		}))
}

// READ-041: Recording a posted review
func TestREAD_041(t *testing.T) {
	var eng *review.Engine
	var home, key string
	var post ledger.Entry
	brine.Scenario(t, specs.READ_041, "c84a", brine.NewSteps().
		Given("the review of {key} is ready with {n} decisions", func(s *brine.Step) {
			eng, home = start(t, func(e *review.Engine, home string) { e.Ledger = ledger.Open(home) })
			key = s.Str("key")
			if v := waitReady(t, eng, key); len(v.Brief.Decisions) != s.Int("n") {
				t.Fatalf("the brief has %d decisions", len(v.Brief.Decisions))
			}
		}).
		And("the reviewer answers {d1} with {o1}, {d2} and {d3} with {o2}", func(s *brine.Step) {
			for d, o := range map[string]string{s.Str("d1"): s.Str("o1"), s.Str("d2"): s.Str("o2"), s.Str("d3"): s.Str("o2")} {
				if err := eng.SetAnswer(key, d, model.Answer{Option: o}); err != nil {
					t.Fatal(err)
				}
			}
		}).
		And("spends {s1} seconds on {id} and {s2} seconds on the brief", func(s *brine.Step) {
			eng.AddTime(key, s.Str("id"), s.Int("s1"))
			eng.AddTime(key, "brief", s.Int("s2"))
		}).
		When("the review is posted with the receipt", func(s *brine.Step) {
			draft, err := eng.Compose(key, true)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := eng.Post(context.Background(), key, review.PostInput{Event: draft.Event, Comments: draft.Comments, Receipt: true}); err != nil {
				t.Fatal(err)
			}
			var ok bool
			if post, ok = ledgerEntry(t, home, ledger.KindPost, prNumber(t, key)); !ok {
				t.Fatal("no post entry in the ledger")
			}
		}).
		Then("the ledger's post entry has event {event}", func(s *brine.Step) {
			s.Equal(post.Event, s.Str("event"))
		}).
		And("it has {answered} answered and {blocking} blocking", func(s *brine.Step) {
			s.Equal(post.Answered, s.Int("answered"))
			s.Equal(post.Blocking, s.Int("blocking"))
		}).
		And("its your-seconds are {total}, with {p1} {n1} and {p2} {n2}", func(s *brine.Step) {
			s.Equal(post.YourSeconds, s.Int("total"))
			s.Equal(post.Time[s.Str("p1")], s.Int("n1"))
			s.Equal(post.Time[s.Str("p2")], s.Int("n2"))
		}).
		And("its receipt is {receipt}", func(s *brine.Step) {
			s.Equal(fmt.Sprint(post.Receipt), s.Str("receipt"))
		}))
}

// READ-052: The agent asks Docket to run a command
func TestREAD_052(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_052, "3b5a", func(row *brine.RowSpec) *brine.Steps {
		var runCode bool
		var job string
		marker := filepath.Join(t.TempDir(), "ran")
		ask := "[run:touch " + marker + "]"
		return brine.NewSteps().
			Given("run-code is {setting} for the repository", func(s *brine.Step) {
				switch s.Str("setting") {
				case "on":
					runCode = true
				case "off":
					runCode = false
				default:
					t.Fatalf("unknown setting %q", s.Str("setting"))
				}
			}).
			And("the reading agent asks Docket to run a command during the {job}", func(s *brine.Step) {
				job = s.Str("job")
			}).
			When("the pull request is read", func(s *brine.Step) {
				const key = "acme/payments-api#4127"
				var scripted atomic.Bool
				eng, _ := start(t, func(e *review.Engine, _ string) {
					e.RunCode = func(string) bool { return runCode }
					demoAgent := e.Agent
					e.Agent = func() (string, string) {
						if scripted.Load() {
							return acptestCommand(), "scripted agent"
						}
						return demoAgent()
					}
					switch job {
					case "reading":
						// The scripted agent acts on the marker in its
						// reading prompt, which carries the standing
						// instructions.
						scripted.Store(true)
						e.Instructions = func() string { return ask }
					case "follow-up question":
					default:
						t.Fatalf("unknown job %q", job)
					}
				})
				if job == "reading" {
					waitDone(t, eng, key)
					return
				}
				waitReady(t, eng, key)
				scripted.Store(true)
				if _, err := eng.Ask(context.Background(), key, "d1", "Does it hold? "+ask); err != nil {
					t.Fatal(err)
				}
				deadline := time.Now().Add(30 * time.Second)
				for {
					v, _ := eng.Get(key)
					if n := len(v.Asks); n > 0 && !v.Asks[n-1].Pending {
						return
					}
					if time.Now().After(deadline) {
						t.Fatal("the question was never answered")
					}
					time.Sleep(20 * time.Millisecond)
				}
			}).
			Then("the command ran {ran}", func(s *brine.Step) {
				_, err := os.Stat(marker)
				ran := "no"
				if err == nil {
					ran = "yes"
				}
				s.Equal(ran, s.Str("ran"))
			})
	})
}

// pairGH is the demo GitHub with one pull request waiting, whose changed
// lines (additions plus deletions) and description the example sets.
type pairGH struct {
	demo.GitHub
	key   string
	lines int
	body  *string
}

func (g pairGH) shape(p model.PR) model.PR {
	p.Additions, p.Deletions = g.lines, 0
	if g.body != nil {
		p.Body = *g.body
	}
	return p
}

func (g pairGH) Assigned(ctx context.Context) ([]model.PR, error) {
	all, err := g.GitHub.Assigned(ctx)
	var out []model.PR
	for _, p := range all {
		if p.Key() == g.key {
			out = append(out, g.shape(p))
		}
	}
	return out, err
}

func (g pairGH) PR(ctx context.Context, owner, name string, n int) (model.PR, error) {
	p, err := g.GitHub.PR(ctx, owner, name, n)
	if err != nil {
		return p, err
	}
	return g.shape(p), nil
}

// pairRead is one read of a pull request under the pair strategy.
type pairRead struct {
	key       string
	strategy  string
	limit     *int
	lines     int
	body      *string
	agentDir  string // set: the pair spec agent below reads, else the demo's
	home      string
	view      *review.View
	mustReady bool
}

func (r *pairRead) run(t *testing.T) {
	t.Helper()
	setup := []func(*review.Engine, string){withStrategy(r.strategy, ""), func(e *review.Engine, home string) {
		e.GH = pairGH{GitHub: demo.GitHub{Home: home}, key: r.key, lines: r.lines, body: r.body}
		e.Inbox = pairGH{GitHub: demo.GitHub{Home: home}, key: r.key, lines: r.lines, body: r.body}
		if r.limit != nil {
			limit := *r.limit
			e.PairLines = func() int { return limit }
		}
		if r.agentDir != "" {
			self, _ := os.Executable()
			e.Agent = func() (string, string) {
				return fmt.Sprintf("PAIR_SPEC_AGENT=1 PAIR_SPEC_DIR=%q %q -test.run=TestPairSpecAgentProcess", r.agentDir, self), "pair agent"
			}
		}
	}}
	var eng *review.Engine
	eng, r.home = start(t, setup...)
	if r.mustReady {
		r.view = waitReady(t, eng, r.key)
	} else {
		r.view = waitDone(t, eng, r.key)
	}
}

func (r *pairRead) readers() []model.PairReader {
	if r.view == nil || r.view.Pair == nil {
		return nil
	}
	return r.view.Pair.Readers
}

func (r *pairRead) reader(role string) (model.PairReader, bool) {
	for _, pr := range r.readers() {
		if pr.Role == role {
			return pr, true
		}
	}
	return model.PairReader{}, false
}

// prDescription is the "description" in a reader's pr.json.
func prDescription(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "pr.json"))
	if err != nil {
		return "", err
	}
	var pr map[string]any
	if err := json.Unmarshal(b, &pr); err != nil {
		return "", err
	}
	d, _ := pr["description"].(string)
	return d, nil
}

// The pair spec agent: this test binary again, started on
// TestPairSpecAgentProcess with PAIR_SPEC_AGENT set. It tells the blind
// reader, the sighted reader and the merge apart by brief.BlindMark,
// brief.SightedMark and brief.MergePrefix (a retry prompt by the out
// directory it names), and writes <dir>/<role>.json as that session's
// brief.json. A session whose file is missing writes nothing, so it fails.

type pairLog struct {
	Role string `json:"role"`
	Out  string `json:"out"`
}

func readPairLog(path string) []pairLog {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []pairLog
	for _, line := range strings.Split(string(b), "\n") {
		var e pairLog
		if json.Unmarshal([]byte(line), &e) == nil && e.Out != "" {
			out = append(out, e)
		}
	}
	return out
}

var pairBriefPathRe = regexp.MustCompile(`(/[^\s"'\x60]+)/brief\.json`)

// TestPairSpecAgentProcess is the pair spec agent, not a test.
func TestPairSpecAgentProcess(t *testing.T) {
	if os.Getenv("PAIR_SPEC_AGENT") == "" {
		return
	}
	dir := os.Getenv("PAIR_SPEC_DIR")
	logPath := filepath.Join(dir, "sessions.jsonl")
	a := &acptest.Agent{}
	a.Reply = func(prompt string) string {
		var outs []string
		for _, m := range pairBriefPathRe.FindAllStringSubmatch(prompt, -1) {
			outs = append(outs, filepath.Clean(m[1]))
		}
		logged := readPairLog(logPath)
		role, out := "", ""
		switch {
		case strings.HasPrefix(prompt, brief.MergePrefix):
			role = "merged"
			readerOut := map[string]bool{}
			for _, e := range logged {
				if e.Role != "merged" {
					readerOut[e.Out] = true
				}
			}
			for _, o := range outs {
				if !readerOut[o] {
					out = o
					break
				}
			}
		case strings.Contains(prompt, brief.BlindMark):
			role = model.ReaderBlind
		case strings.Contains(prompt, brief.SightedMark):
			role = model.ReaderSighted
		default:
			// A retry: the session whose out directory it names.
			for _, e := range logged {
				for _, o := range outs {
					if e.Out == o {
						role, out = e.Role, o
					}
				}
			}
		}
		if out == "" && len(outs) > 0 {
			out = outs[0]
		}
		if role == "" || out == "" {
			return "Done."
		}
		if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			b, _ := json.Marshal(pairLog{Role: role, Out: out})
			_, _ = f.Write(append(b, '\n'))
			_ = f.Close()
		}
		if b, err := os.ReadFile(filepath.Join(dir, role+".json")); err == nil {
			_ = os.MkdirAll(out, 0o755)
			_ = os.WriteFile(filepath.Join(out, "brief.json"), b, 0o644)
		}
		return "Done."
	}
	_ = a.Serve(os.Stdin, os.Stdout)
	os.Exit(0)
}

// markedBrief is the demo's brief of #4127 with its summary marked by who
// wrote it, so the brief that stood can be told apart.
func markedBrief(t *testing.T, who string) *model.Brief {
	b := demoBrief(t)
	b.Summary += " [" + who + "]"
	return b
}

func briefWas(b *model.Brief) string {
	if b == nil {
		return "none"
	}
	for _, who := range []string{"merged", model.ReaderSighted, model.ReaderBlind} {
		if strings.HasSuffix(b.Summary, " ["+who+"]") {
			return who
		}
	}
	return "unmarked"
}

// READ-053: Two readers and a merge
func TestREAD_053(t *testing.T) {
	r := &pairRead{mustReady: true}
	brine.Scenario(t, specs.READ_053, "d00f", brine.NewSteps().
		Given("the reading strategy is {strategy}", func(s *brine.Step) {
			r.strategy = s.Str("strategy")
		}).
		And("the pair's line limit is {n}", func(s *brine.Step) {
			n := s.Int("n")
			r.limit = &n
		}).
		And("pull request {key} has {lines} changed lines", func(s *brine.Step) {
			r.key, r.lines = s.Str("key"), s.Int("lines")
		}).
		When("the pull request is read", func(s *brine.Step) { r.run(t) }).
		Then("the review's strategy is {strategy}", func(s *brine.Step) {
			s.Equal(r.view.Strategy, s.Str("strategy"))
		}).
		And("it has {n} pair readers", func(s *brine.Step) {
			s.Equal(len(r.readers()), s.Int("n"))
		}).
		And("every pair reader's model is the agent's smallest model {model}", func(s *brine.Step) {
			want := s.Str("model")
			s.Assert(len(r.readers()) > 0, "pair readers")
			for _, pr := range r.readers() {
				s.Equal(pr.Model, want)
			}
		}).
		And("the review's model is not {model}", func(s *brine.Step) {
			s.NotEqual(r.view.Model, s.Str("model"))
		}).
		And("it has {n} lens runs", func(s *brine.Step) {
			s.Equal(len(r.view.Lenses), s.Int("n"))
		}).
		And("the review's out directory holds {a} and {b}", func(s *brine.Step) {
			for _, f := range []string{s.Str("a"), s.Str("b")} {
				_, err := os.Stat(filepath.Join(r.view.OutDir, f))
				s.NoError(err)
			}
		}).
		And("the ledger's read entry has strategy {strategy} and {n} readers", func(s *brine.Step) {
			strategy, n := s.Str("strategy"), s.Int("n")
			e, ok := ledgerEntry(t, r.home, ledger.KindRead, prNumber(t, r.key))
			s.Assert(ok, "a read entry")
			s.Equal(e.Strategy, strategy)
			s.Equal(e.Readers, n)
		}))
}

// READ-054: Only the sighted reader gets the description
func TestREAD_054(t *testing.T) {
	r := &pairRead{mustReady: true}
	brine.Scenario(t, specs.READ_054, "0354", brine.NewSteps().
		Given("the reading strategy is {strategy}", func(s *brine.Step) {
			r.strategy = s.Str("strategy")
		}).
		And("pull request {key} has {lines} changed lines and the description {description}", func(s *brine.Step) {
			body := s.Str("description")
			r.key, r.lines, r.body = s.Str("key"), s.Int("lines"), &body
		}).
		When("the pull request is read", func(s *brine.Step) { r.run(t) }).
		Then("the blind reader's pr.json has the description {description}", func(s *brine.Step) {
			want := s.Str("description")
			pr, ok := r.reader(model.ReaderBlind)
			s.Assert(ok, "a blind reader")
			if ok {
				got, err := prDescription(pr.Dir)
				s.NoError(err)
				s.Equal(got, want)
			}
		}).
		And("the sighted reader's pr.json has the description {description}", func(s *brine.Step) {
			want := s.Str("description")
			pr, ok := r.reader(model.ReaderSighted)
			s.Assert(ok, "a sighted reader")
			if ok {
				got, err := prDescription(pr.Dir)
				s.NoError(err)
				s.Equal(got, want)
			}
		}).
		And("the two readers' head checkouts are {are}", func(s *brine.Step) {
			want := s.Str("are")
			blind, _ := r.reader(model.ReaderBlind)
			sighted, _ := r.reader(model.ReaderSighted)
			s.Assert(blind.Head != "" && sighted.Head != "", "both readers have a head checkout")
			got := "same"
			if blind.Head != sighted.Head {
				got = "different"
			}
			s.Equal(got, want)
		}))
}

// READ-055: The line limit
func TestREAD_055(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_055, "dea4", func(row *brine.RowSpec) *brine.Steps {
		r := &pairRead{mustReady: true}
		return brine.NewSteps().
			Given("the reading strategy is {strategy}", func(s *brine.Step) {
				r.strategy = s.Str("strategy")
			}).
			And("the pair's line limit is {limit}", func(s *brine.Step) {
				n := s.Int("limit")
				r.limit = &n
			}).
			And("pull request {key} has {lines} changed lines", func(s *brine.Step) {
				r.key, r.lines = s.Str("key"), s.Int("lines")
			}).
			When("the pull request is read", func(s *brine.Step) { r.run(t) }).
			Then("the review's strategy is {strategy}", func(s *brine.Step) {
				s.Equal(r.view.Strategy, s.Str("strategy"))
			}).
			And("it has {readers} pair readers", func(s *brine.Step) {
				s.Equal(len(r.readers()), s.Int("readers"))
			}).
			And("the merge is {merge}", func(s *brine.Step) {
				want := s.Str("merge")
				s.Assert(r.view.Pair != nil, "a pair run")
				if r.view.Pair != nil {
					s.Equal(r.view.Pair.Merge, want)
				}
			}).
			And("the review's model is the smallest model: {small}", func(s *brine.Step) {
				s.Equal(fmt.Sprint(r.view.Model == demo.DemoSmallModel), s.Str("small"))
			})
	})
}

// READ-056: Counting who found what
func TestREAD_056(t *testing.T) {
	r := &pairRead{agentDir: t.TempDir(), lines: 250}
	brine.Scenario(t, specs.READ_056, "e986", brine.NewSteps().
		Given("the reading strategy is {strategy}", func(s *brine.Step) {
			r.strategy = s.Str("strategy")
		}).
		And("the merge's brief has decision {d1} from {r1}, {d2} from {r2}, {d3} from {r3} and {d4} from no reader", func(s *brine.Step) {
			writeBrief(t, filepath.Join(r.agentDir, model.ReaderBlind+".json"), markedBrief(t, model.ReaderBlind))
			writeBrief(t, filepath.Join(r.agentDir, model.ReaderSighted+".json"), markedBrief(t, model.ReaderSighted))
			merged := markedBrief(t, "merged")
			s.Assert(len(merged.Decisions) == 3, "the demo brief has 3 decisions")
			// The fourth decision is the third again, under its own id.
			d4 := merged.Decisions[2]
			d4.ID, d4.Title = s.Str("d4"), d4.Title+" (seen by the merge)"
			merged.Decisions = append(merged.Decisions, d4)
			for i, pair := range [][2]string{{s.Str("d1"), s.Str("r1")}, {s.Str("d2"), s.Str("r2")}, {s.Str("d3"), s.Str("r3")}} {
				merged.Decisions[i].ID = pair[0]
				merged.Decisions[i].Readers = strings.Split(pair[1], ", ")
			}
			writeBrief(t, filepath.Join(r.agentDir, "merged.json"), merged)
		}).
		When("pull request {key} is read", func(s *brine.Step) {
			r.key = s.Str("key")
			r.run(t)
		}).
		Then("the ledger's read entry counts {blind} found only blind, {sighted} found only sighted and {both} found by both", func(s *brine.Step) {
			blind, sighted, both := s.Int("blind"), s.Int("sighted"), s.Int("both")
			e, ok := ledgerEntry(t, r.home, ledger.KindRead, prNumber(t, r.key))
			s.Assert(ok, "a read entry")
			s.Equal(e.OnlyBlind, blind)
			s.Equal(e.OnlySighted, sighted)
			s.Equal(e.Both, both)
		}))
}

// READ-058: Failures in a pair
func TestREAD_058(t *testing.T) {
	brine.ScenarioRows(t, specs.READ_058, "c705", func(row *brine.RowSpec) *brine.Steps {
		r := &pairRead{agentDir: t.TempDir()}
		// session writes who's brief when it finishes; a failing one writes none.
		session := func(s *brine.Step, who, does string) {
			switch does {
			case "finishes":
				writeBrief(t, filepath.Join(r.agentDir, who+".json"), markedBrief(t, who))
			case "fails":
			default:
				t.Fatalf("unknown outcome %q", does)
			}
		}
		return brine.NewSteps().
			Given("the reading strategy is {strategy}", func(s *brine.Step) {
				r.strategy = s.Str("strategy")
			}).
			And("pull request {key} has {lines} changed lines", func(s *brine.Step) {
				r.key, r.lines = s.Str("key"), s.Int("lines")
			}).
			And("the blind reader {blind}", func(s *brine.Step) { session(s, model.ReaderBlind, s.Str("blind")) }).
			And("the sighted reader {sighted}", func(s *brine.Step) { session(s, model.ReaderSighted, s.Str("sighted")) }).
			And("the merge {merge}", func(s *brine.Step) { session(s, "merged", s.Str("merge")) }).
			When("the pull request is read", func(s *brine.Step) { r.run(t) }).
			Then("the review is {status}", func(s *brine.Step) {
				s.Equal(r.view.Status, s.Str("status"))
			}).
			And("its brief is {brief}", func(s *brine.Step) {
				s.Equal(briefWas(r.view.Brief), s.Str("brief"))
			}).
			And("its error starts with {error}", func(s *brine.Step) {
				want := s.Str("error")
				s.Assert(strings.HasPrefix(r.view.Error, want), fmt.Sprintf("%q starts with %q", r.view.Error, want))
			})
	})
}

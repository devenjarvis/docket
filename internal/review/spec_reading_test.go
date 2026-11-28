package review_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/acp/acptest"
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

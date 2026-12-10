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

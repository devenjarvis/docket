package model_test

import (
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// list splits the spec's "a, b, c" into its items; "" is no items.
func list(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	out := strings.Split(s, ",")
	for i := range out {
		out[i] = strings.TrimSpace(out[i])
	}
	return out
}

func kinds(bs []model.Blocker) string {
	var out []string
	for _, b := range bs {
		out = append(out, b.Kind)
	}
	return strings.Join(out, ", ")
}

func texts(bs []model.Blocker) string {
	var out []string
	for _, b := range bs {
		out = append(out, b.Text)
	}
	return strings.Join(out, " ")
}

// checks makes failing finished checks and running ones.
func checks(failing, running int) []model.Check {
	var out []model.Check
	for i := 0; i < failing; i++ {
		out = append(out, model.Check{Name: "fail", Status: "COMPLETED", Conclusion: "FAILURE"})
	}
	for i := 0; i < running; i++ {
		out = append(out, model.Check{Name: "run", Status: "IN_PROGRESS"})
	}
	// A passing check is never a blocker, so one is always there.
	out = append(out, model.Check{Name: "ok", Status: "COMPLETED", Conclusion: "SUCCESS"})
	return out
}

func thread(id, author string, resolved bool) model.Thread {
	return model.Thread{ID: id, Path: "a.go", Line: 1, Resolved: resolved, Comments: []model.Comment{
		{ID: id + "-c0", Author: "reviewer", Body: "Why?"},
		{ID: id + "-c1", Author: author, Body: "Because."},
	}}
}

// MINE-001: One blocker at a time
func TestMINE_001(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_001, "a195", func(row *brine.RowSpec) *brine.Steps {
		var draft bool
		var st model.MergeState
		var cs []model.Check
		var got []model.Blocker
		return brine.NewSteps().
			Given("my pull request is {draft} a draft, with mergeable {mergeable}, merge state {status} and review decision {decision}", func(s *brine.Step) {
				draft = s.Str("draft") == "is"
				st = model.MergeState{Mergeable: s.Str("mergeable"), MergeStateStatus: s.Str("status"), ReviewDecision: s.Str("decision")}
			}).
			And("it has {failing} failing checks and {running} running checks", func(s *brine.Step) {
				cs = checks(s.Int("failing"), s.Int("running"))
			}).
			When("its blockers are listed", func(s *brine.Step) {
				got = model.Blockers("me", draft, st, cs, model.Conversation{})
			}).
			Then("the blocker kinds are {kinds}", func(s *brine.Step) {
				s.Equal(kinds(got), strings.Join(list(s.Str("kinds")), ", "))
			}).
			And("the blocker texts are {texts}", func(s *brine.Step) {
				s.Equal(texts(got), s.Str("texts"))
			})
	})
}

// MINE-002: Several blockers come in the fixed order
func TestMINE_002(t *testing.T) {
	var st model.MergeState
	var cs []model.Check
	var got []model.Blocker
	brine.Scenario(t, specs.MINE_002, "014f", brine.NewSteps().
		Given("my pull request is a draft, with mergeable {mergeable}, merge state {state} and review decision {decision}", func(s *brine.Step) {
			st = model.MergeState{Mergeable: s.Str("mergeable"), MergeStateStatus: s.Str("state"), ReviewDecision: s.Str("decision")}
		}).
		And("it has {failing} failing check and {running} running check", func(s *brine.Step) {
			cs = checks(s.Int("failing"), s.Int("running"))
		}).
		When("its blockers are listed", func(s *brine.Step) {
			got = model.Blockers("me", true, st, cs, model.Conversation{})
		}).
		Then("the blocker kinds are {are}", func(s *brine.Step) {
			s.Equal(kinds(got), strings.Join(list(s.Str("are")), ", "))
		}))
}

// MINE-003: Check conclusions
func TestMINE_003(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_003, "c09a", func(row *brine.RowSpec) *brine.Steps {
		var c model.Check
		var failed, pending bool
		yes := func(b bool) string {
			if b {
				return "is"
			}
			return "not"
		}
		return brine.NewSteps().
			Given("a check with status {status} and conclusion {conclusion}", func(s *brine.Step) {
				c = model.Check{Name: "ci", Status: s.Str("status"), Conclusion: s.Str("conclusion")}
			}).
			When("it is classed", func(s *brine.Step) {
				failed, pending = c.Failed(), c.Pending()
			}).
			Then("it is {failed} failing", func(s *brine.Step) {
				s.Equal(yes(failed), s.Str("failed"))
			}).
			And("it is {pending} running", func(s *brine.Step) {
				s.Equal(yes(pending), s.Str("pending"))
			})
	})
}

// MINE-004: Threads
func TestMINE_004(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_004, "7a3a", func(row *brine.RowSpec) *brine.Steps {
		var viewer string
		var st model.MergeState
		var conv model.Conversation
		var got []model.Blocker
		return brine.NewSteps().
			Given("my login is {text} and my pull request is otherwise clean and approved", func(s *brine.Step) {
				viewer = s.Str("text")
				st = model.MergeState{Mergeable: "MERGEABLE", MergeStateStatus: "CLEAN", ReviewDecision: "APPROVED"}
			}).
			And("it has {theirs} unresolved threads last answered by {text} and {mine} unresolved threads last answered by {text2} and {resolved} resolved thread", func(s *brine.Step) {
				n := 0
				add := func(author string, resolved bool) {
					n++
					conv.Threads = append(conv.Threads, thread("t"+string(rune('0'+n)), author, resolved))
				}
				for i := 0; i < s.Int("theirs"); i++ {
					add(s.Str("text"), false)
				}
				for i := 0; i < s.Int("mine"); i++ {
					add(s.Str("text2"), false)
				}
				for i := 0; i < s.Int("resolved"); i++ {
					add(s.Str("text"), true)
				}
			}).
			When("its blockers are listed", func(s *brine.Step) {
				got = model.Blockers(viewer, false, st, checks(0, 0), conv)
			}).
			Then("the blocker texts are {texts}", func(s *brine.Step) {
				s.Equal(texts(got), s.Str("texts"))
			}).
			And("the lane is {lane}", func(s *brine.Step) {
				s.Equal(model.LaneOf(got), s.Str("lane"))
			})
	})
}

// MINE-005: Lanes from blockers
func TestMINE_005(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_005, "2768", func(row *brine.RowSpec) *brine.Steps {
		var bs []model.Blocker
		var lane string
		return brine.NewSteps().
			Given("my pull request's blockers are {kinds}", func(s *brine.Step) {
				// Each blocker comes from a pull request in the state that
				// raises it, so whose move it is stays the model's call.
				draft := false
				st := model.MergeState{Mergeable: "MERGEABLE", MergeStateStatus: "CLEAN", ReviewDecision: "APPROVED"}
				failing, running := 0, 0
				want := list(s.Str("kinds"))
				for _, k := range want {
					switch k {
					case model.BlockDraft:
						draft = true
					case model.BlockChecksPending:
						running = 1
					case model.BlockChecksFailing:
						failing = 1
					case model.BlockReviewRequired:
						st.ReviewDecision = "REVIEW_REQUIRED"
					default:
						t.Fatalf("no state for blocker kind %q", k)
					}
				}
				bs = model.Blockers("me", draft, st, checks(failing, running), model.Conversation{})
				got := map[string]bool{}
				for _, b := range bs {
					got[b.Kind] = true
				}
				if len(bs) != len(want) {
					t.Fatalf("setup made blockers %q, want %q", kinds(bs), want)
				}
				for _, k := range want {
					if !got[k] {
						t.Fatalf("setup made blockers %q, want %q", kinds(bs), want)
					}
				}
			}).
			When("its lane is worked out", func(s *brine.Step) {
				lane = model.LaneOf(bs)
			}).
			Then("the lane is {lane}", func(s *brine.Step) {
				s.Equal(lane, s.Str("lane"))
			})
	})
}

package review_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/specs"
)

// The spec's words, mapped onto review.BuildInbox's inputs and its rows.

var inboxNow = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

const viewer = "me"

type inbox struct {
	reviews []*review.Summary
	mine    []*model.Mine
	selfs   map[string]*review.Summary
	snoozes map[string]review.Snooze
	subject string // the key "its row" means
	items   []review.Item
	focus   review.Item // the row a following "its why line" means
}

func newInbox() *inbox {
	return &inbox{selfs: map[string]*review.Summary{}, snoozes: map[string]review.Snooze{}}
}

func prFor(key string) model.PR {
	owner, repo, n, ok := model.ParseRef(key)
	if !ok {
		panic("bad key " + key)
	}
	return model.PR{
		Owner: owner, Repo: repo, Number: n, Title: "Change " + key,
		HeadSHA: "head1", BaseSHA: "base1", BaseRef: "main", HeadRef: "topic",
		UpdatedAt: inboxNow.Add(-time.Hour),
	}
}

// statusFor is the Summary status that goes with a lane.
func statusFor(lane string) string {
	switch lane {
	case "reading", "failed":
		return lane
	case "done":
		return "posted"
	}
	return "ready"
}

func (b *inbox) review(key, author, lane string) *review.Summary {
	pr := prFor(key)
	pr.Author = author
	pr.Why = []string{"review requested"}
	r := &review.Summary{Key: key, PR: pr, Status: statusFor(lane), Lane: lane, Minutes: 5, Found: inboxNow.Add(-time.Hour)}
	b.reviews = append(b.reviews, r)
	if b.subject == "" {
		b.subject = key
	}
	return r
}

func (b *inbox) mineAt(key string) *model.Mine {
	pr := prFor(key)
	pr.Author = viewer
	m := &model.Mine{PR: pr, FetchedAt: inboxNow, State: model.MergeState{
		Mergeable: "MERGEABLE", MergeStateStatus: "BLOCKED", ReviewDecision: "REVIEW_REQUIRED",
		Methods: []string{"MERGE", "SQUASH"}, HeadRepo: pr.Owner + "/" + pr.Repo,
	}}
	b.mine = append(b.mine, m)
	if b.subject == "" {
		b.subject = key
	}
	return m
}

func block(m *model.Mine, bs ...model.Blocker) {
	m.Blockers = bs
	m.Lane = model.LaneOf(bs)
}

func readyToMerge(m *model.Mine) {
	m.State.MergeStateStatus = "CLEAN"
	m.State.ReviewDecision = "APPROVED"
	m.Checks = []model.Check{{ID: "c1", Name: "test", Status: "COMPLETED", Conclusion: "SUCCESS", Required: true}}
	block(m)
}

func waitingForReview(m *model.Mine) {
	block(m, model.Blocker{Kind: model.BlockReviewRequired, Text: "It needs an approving review.", OnYou: false})
}

// stateFor makes the merge state agree with a pull request's first blocker.
func stateFor(m *model.Mine, kind string) {
	switch kind {
	case model.BlockDraft:
		m.PR.Draft = true
		m.State.MergeStateStatus = "DRAFT"
	case model.BlockBehind:
		m.State.MergeStateStatus = "BEHIND"
	case model.BlockConflicts:
		m.State.Mergeable = "CONFLICTING"
		m.State.MergeStateStatus = "DIRTY"
	case model.BlockChangesRequested:
		m.State.ReviewDecision = "CHANGES_REQUESTED"
	}
}

func (b *inbox) selfReview(key string, status string) *review.Summary {
	var pr model.PR
	for _, m := range b.mine {
		if m.PR.Key() == key {
			pr = m.PR
		}
	}
	lane := "judgment"
	if status == "reading" {
		lane = "reading"
	}
	s := &review.Summary{Key: key, PR: pr, Status: status, Lane: lane, Self: true, Minutes: 3, Found: inboxNow.Add(-time.Hour)}
	b.selfs[key] = s
	return s
}

func (b *inbox) build() {
	var rs []review.Summary
	for _, r := range b.reviews {
		rs = append(rs, *r)
	}
	var ms []model.Mine
	for _, m := range b.mine {
		ms = append(ms, *m)
	}
	selfs := map[string]review.Summary{}
	for k, s := range b.selfs {
		selfs[k] = *s
	}
	b.items = review.BuildInbox(viewer, rs, ms, selfs, b.snoozes, inboxNow)
	b.focus = b.row(b.subject)
}

func (b *inbox) row(key string) review.Item {
	for _, it := range b.items {
		if it.Key == key {
			return it
		}
	}
	return review.Item{}
}

func (b *inbox) first() review.Item {
	if len(b.items) == 0 {
		return review.Item{}
	}
	b.focus = b.items[0]
	return b.focus
}

func (b *inbox) keys() string {
	var ks []string
	for _, it := range b.items {
		ks = append(ks, it.Key)
	}
	return strings.Join(ks, ", ")
}

func (b *inbox) bands() string {
	var bs []string
	for _, it := range b.items {
		bs = append(bs, it.Band)
	}
	return strings.Join(bs, ", ")
}

func yesno(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func logins(list string) []string {
	if list == "" {
		return nil
	}
	return strings.Split(list, ", ")
}

func hoursAgo(h int) time.Time { return inboxNow.Add(-time.Duration(h) * time.Hour) }

const me = "me/app#7"

// Outcome steps shared by most examples.
func thenBand(b *inbox) func(s *brine.Step) {
	return func(s *brine.Step) { s.Equal(b.focus.Band, s.Str("group")) }
}
func thenButton(b *inbox) func(s *brine.Step) {
	return func(s *brine.Step) { s.Equal(b.focus.Action, s.Str("action")) }
}
func thenMinutes(b *inbox) func(s *brine.Step) {
	return func(s *brine.Step) { s.Equal(b.focus.Minutes, s.Int("minutes")) }
}
func thenWhy(b *inbox) func(s *brine.Step) {
	return func(s *brine.Step) { s.Equal(b.focus.Why, s.Str("why")) }
}
func thenStatus(b *inbox) func(s *brine.Step) {
	return func(s *brine.Step) { s.Equal(b.focus.Status, s.Str("status")) }
}
func thenLive(b *inbox) func(s *brine.Step) {
	return func(s *brine.Step) { s.Equal(yesno(b.focus.Live), s.Str("live")) }
}
func thenSnooze(b *inbox) func(s *brine.Step) {
	return func(s *brine.Step) { s.Equal(b.focus.Snoozed, s.Str("kind")) }
}
func thenOrder(b *inbox) func(s *brine.Step) {
	return func(s *brine.Step) { s.Equal(b.keys(), s.Str("keys")) }
}
func thenFirst(b *inbox) func(s *brine.Step) {
	return func(s *brine.Step) { s.Equal(b.first().Key, s.Str("key")) }
}
func built(b *inbox) func(s *brine.Step) { return func(*brine.Step) { b.build() } }

// INBOX-001: Questions left on a review
func TestINBOX_001(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_001, "b2e9", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review by {who} in lane {lane} with {decisions} questions, {answered} of them answered, and an estimate of {minutes} minutes", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("who"), s.Str("lane"))
				r.Decisions, r.Answered, r.Minutes = s.Int("decisions"), s.Int("answered"), s.Int("minutes")
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {group}", thenBand(b)).
			And("its button is {action}", thenButton(b)).
			And("it takes {minutes} minutes", thenMinutes(b)).
			And("its why line is {why}", thenWhy(b))
	})
}

// INBOX-003: Every question answered
func TestINBOX_003(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_003, "a221", brine.NewSteps().
		Given("a review by {who} in lane {lane} with {questions} questions, both answered, and an estimate of {minutes} minutes", func(s *brine.Step) {
			r := b.review("o/r#1", s.Str("who"), s.Str("lane"))
			r.Decisions, r.Answered, r.Minutes = s.Int("questions"), s.Int("questions"), s.Int("minutes")
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its button is {action}", thenButton(b)).
		And("it takes {minutes} minutes", thenMinutes(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-004: A re-read after the author pushed, with the answers carried over
func TestINBOX_004(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_004, "6d9d", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		var r *review.Summary
		return brine.NewSteps().
			Given("a review by {who} in lane {lane} with {questions} questions, both answered, and an estimate of {estimate} minutes", func(s *brine.Step) {
				r = b.review("o/r#1", s.Str("who"), s.Str("lane"))
				r.Decisions, r.Answered, r.Minutes = s.Int("questions"), s.Int("questions"), s.Int("estimate")
			}).
			And("the read is a re-read after {who} pushed", func(s *brine.Step) {
				r.Reread = true
				r.PR.Author = s.Str("who")
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {group}", thenBand(b)).
			And("its button is {action}", thenButton(b)).
			And("it takes {minutes} minutes", thenMinutes(b)).
			And("its why line is {why}", thenWhy(b))
	})
}

// INBOX-005: Nothing to decide
func TestINBOX_005(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_005, "f865", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review by {who} in lane {lane} with no questions and an estimate of {minutes} minutes", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("who"), s.Str("lane"))
				r.Minutes = s.Int("minutes")
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {group}", thenBand(b)).
			And("its button is {action}", thenButton(b)).
			And("it takes {minutes} minutes", thenMinutes(b)).
			And("its why line is {why}", thenWhy(b))
	})
}

// INBOX-006: Contradicted claims
func TestINBOX_006(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_006, "60f8", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review by {who} in lane {lane} with no questions and {contradicted} contradicted claims", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("who"), s.Str("lane"))
				r.Contra = s.Int("contradicted")
			}).
			When("the inbox is built", built(b)).
			Then("its why line is {why}", thenWhy(b))
	})
}

// INBOX-007: Being read
func TestINBOX_007(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_007, "9069", brine.NewSteps().
		Given("a review by {who} in lane {lane}", func(s *brine.Step) {
			b.review("o/r#1", s.Str("who"), s.Str("lane"))
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its status is {status}", thenStatus(b)).
		And("it is live {live}", thenLive(b)).
		And("its button is {action}", thenButton(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-008: Being read again after the author pushed
func TestINBOX_008(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_008, "0fa5", brine.NewSteps().
		Given("a review by {who} in lane {lane} whose author pushed since the last read", func(s *brine.Step) {
			r := b.review("o/r#1", s.Str("who"), s.Str("lane"))
			r.Pushed = true
		}).
		When("the inbox is built", built(b)).
		Then("its why line is {why}", thenWhy(b)))
}

// INBOX-009: The agent failed to read it
func TestINBOX_009(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_009, "e085", brine.NewSteps().
		Given("a review by {who} in lane {lane} whose error has the line {first} and then the line {second}", func(s *brine.Step) {
			r := b.review("o/r#1", s.Str("who"), s.Str("lane"))
			r.Error = s.Str("first") + "\n" + s.Str("second")
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its status is {status}", thenStatus(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-010: The agent failed to read it, and said nothing
func TestINBOX_010(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_010, "3003", brine.NewSteps().
		Given("a review by {who} in lane {lane} with no error text", func(s *brine.Step) {
			b.review("o/r#1", s.Str("who"), s.Str("lane"))
		}).
		When("the inbox is built", built(b)).
		Then("its why line is {why}", thenWhy(b)))
}

// INBOX-011: A review you posted
func TestINBOX_011(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_011, "b0db", brine.NewSteps().
		Given("a review by {who} in lane {lane}", func(s *brine.Step) {
			b.review("o/r#1", s.Str("who"), s.Str("lane"))
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its button is {action}", thenButton(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-012: Ready to merge
func TestINBOX_012(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_012, "c5e0", brine.NewSteps().
		Given("a pull request of mine that is ready to merge", func(s *brine.Step) { readyToMerge(b.mineAt(me)) }).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its button is {action}", thenButton(b)).
		And("it takes {minutes} minutes", thenMinutes(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-013: Ready, with auto-merge on
func TestINBOX_013(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_013, "fe0f", brine.NewSteps().
		Given("a pull request of mine that is ready to merge with auto-merge set to {method}", func(s *brine.Step) {
			m := b.mineAt(me)
			readyToMerge(m)
			m.State.AutoMergeAllowed = true
			m.State.AutoMerge = s.Str("method")
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its status is {status}", thenStatus(b)).
		And("its button is {action}", thenButton(b)).
		And("its why line is {why}", thenWhy(b)))
}

// blockerOnMe is a pull request of mine whose first blocker on me is kind.
func blockerOnMe(b *inbox, kind, text string) *model.Mine {
	m := b.mineAt(me)
	stateFor(m, kind)
	if text == "" {
		text = map[string]string{
			model.BlockDraft:            "It is a draft: mark it ready for review.",
			model.BlockBehind:           "The branch is behind its base.",
			model.BlockConflicts:        "It conflicts with the base branch.",
			model.BlockChecksFailing:    "1 check failing.",
			model.BlockChangesRequested: "A reviewer requested changes.",
			model.BlockThreads:          "1 unresolved thread waits on your reply.",
		}[kind]
	}
	block(m, model.Blocker{Kind: kind, Text: text, OnYou: true})
	return m
}

func tendReady(m *model.Mine, actions ...model.TendAction) {
	m.Tend = &model.Tend{Status: "ready", Head: m.PR.HeadSHA, Run: 1, At: inboxNow.Add(-10 * time.Minute), Actions: actions}
}

// INBOX-014: A held fix
func TestINBOX_014(t *testing.T) {
	b := newInbox()
	var m *model.Mine
	var held []model.TendAction
	brine.Scenario(t, specs.INBOX_014, "9406", brine.NewSteps().
		Given("a pull request of mine with a blocker on me {kind}", func(s *brine.Step) {
			m = blockerOnMe(b, s.Str("kind"), "")
		}).
		And("the agent holds a fix for my OK because {because}", func(s *brine.Step) {
			held = append(held, model.TendAction{ID: "a1", Kind: model.ActFix, Commit: "f1x", Why: "Fixes the thread.",
				State: model.StateWaiting, Verdict: &model.Verdict{Decision: model.GateAsk, Reason: s.Str("because")}})
		}).
		And("the agent has a reply already done", func(s *brine.Step) {
			held = append(held, model.TendAction{ID: "a2", Kind: model.ActReply, Thread: "t1", Body: "Done.", Why: "Answers the thread.",
				State: model.StateDone, Verdict: &model.Verdict{Decision: model.GateAuto, Reason: "A plain reply."}})
			tendReady(m, held...)
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its button is {action}", thenButton(b)).
		And("it takes {minutes} minutes", thenMinutes(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-015: Only replies held
func TestINBOX_015(t *testing.T) {
	b := newInbox()
	var m *model.Mine
	brine.Scenario(t, specs.INBOX_015, "12f3", brine.NewSteps().
		Given("a pull request of mine with a blocker on me {kind}", func(s *brine.Step) {
			m = blockerOnMe(b, s.Str("kind"), "")
		}).
		And("the agent holds {replies} replies for my OK, the second because {because}", func(s *brine.Step) {
			var acts []model.TendAction
			for i := 0; i < s.Int("replies"); i++ {
				reason := ""
				if i == 1 {
					reason = s.Str("because")
				}
				acts = append(acts, model.TendAction{ID: fmt.Sprintf("a%d", i+1), Kind: model.ActReply, Thread: fmt.Sprintf("t%d", i+1),
					Body: "A reply.", Why: "Answers the thread.", State: model.StateWaiting,
					Verdict: &model.Verdict{Decision: model.GateAsk, Reason: reason}})
			}
			tendReady(m, acts...)
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its button is {action}", thenButton(b)).
		And("it takes {minutes} minutes", thenMinutes(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-016: The first blocker on me
func TestINBOX_016(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_016, "3ab6", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a pull request of mine against {base} whose first blocker on me is {kind} with text {text}", func(s *brine.Step) {
				m := blockerOnMe(b, s.Str("kind"), s.Str("text"))
				m.PR.BaseRef = s.Str("base")
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {group}", thenBand(b)).
			And("its button is {action}", thenButton(b)).
			And("it takes {minutes} minutes", thenMinutes(b)).
			And("its why line is {why}", thenWhy(b))
	})
}

// INBOX-017: Failing checks are counted
func TestINBOX_017(t *testing.T) {
	b := newInbox()
	var m *model.Mine
	brine.Scenario(t, specs.INBOX_017, "967a", brine.NewSteps().
		Given("a pull request of mine whose first blocker on me is {kind}", func(s *brine.Step) {
			m = blockerOnMe(b, s.Str("kind"), "")
		}).
		And("its checks are one {c1}, one {c2} and one {c3}", func(s *brine.Step) {
			failing := 0
			for i, c := range []string{s.Str("c1"), s.Str("c2"), s.Str("c3")} {
				ch := model.Check{ID: fmt.Sprintf("c%d", i+1), Name: fmt.Sprintf("check %d", i+1), Status: "COMPLETED", Conclusion: c, Required: true}
				if ch.Failed() {
					failing++
				}
				m.Checks = append(m.Checks, ch)
			}
			m.Blockers[0].Text = fmt.Sprintf("%d checks failing.", failing)
		}).
		When("the inbox is built", built(b)).
		Then("its why line is {why}", thenWhy(b)))
}

// INBOX-018: Requested changes name the latest reviewer who asked
func TestINBOX_018(t *testing.T) {
	b := newInbox()
	var m *model.Mine
	brine.Scenario(t, specs.INBOX_018, "9d3c", brine.NewSteps().
		Given("a pull request of mine whose first blocker on me is {kind}", func(s *brine.Step) {
			m = blockerOnMe(b, s.Str("kind"), "")
		}).
		And("{approver} approved it {hours} hours ago and {asker} requested changes {hour} hour ago", func(s *brine.Step) {
			m.Conversation.Reviews = []model.ReviewEvent{
				{ID: "r1", Author: s.Str("approver"), State: "APPROVED", At: hoursAgo(s.Int("hours"))},
				{ID: "r2", Author: s.Str("asker"), State: "CHANGES_REQUESTED", Body: "Please change this.", At: hoursAgo(s.Int("hour"))},
			}
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its button is {action}", thenButton(b)).
		And("it takes {minutes} minutes", thenMinutes(b)).
		And("the person waiting is {who}", func(s *brine.Step) { s.Equal(b.focus.Waiter, s.Str("who")) }).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-019: What it waits on
func TestINBOX_019(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_019, "97c4", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		var m *model.Mine
		return brine.NewSteps().
			Given("a pull request of mine updated {hours} hour ago whose first blocker is {kind}, not on me, with text {text}", func(s *brine.Step) {
				m = b.mineAt(me)
				m.PR.UpdatedAt = hoursAgo(s.Int("hours"))
				if s.Str("kind") == model.BlockChecksPending {
					m.State.ReviewDecision = ""
					m.Checks = []model.Check{{ID: "c1", Name: "test", Status: "IN_PROGRESS", Required: true}}
				}
				block(m, model.Blocker{Kind: s.Str("kind"), Text: s.Str("text"), OnYou: false})
			}).
			And("its requested reviewers are {asked}", func(s *brine.Step) {
				m.State.RequestedReviewers = logins(s.Str("asked"))
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {group}", thenBand(b)).
			And("its status is {status}", thenStatus(b)).
			And("its why line is {why}", thenWhy(b))
	})
}

// INBOX-020: No blockers known yet
func TestINBOX_020(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_020, "8c3f", brine.NewSteps().
		Given("a pull request of mine with no blockers that is not ready to merge", func(s *brine.Step) {
			m := b.mineAt(me)
			m.State.Mergeable = "UNKNOWN"
			m.State.MergeStateStatus = "UNKNOWN"
			m.State.ReviewDecision = ""
			m.Blockers = nil
			m.Lane = model.LaneWaiting
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its status is {status}", thenStatus(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-021: The agent is working on it
func TestINBOX_021(t *testing.T) {
	b := newInbox()
	var m *model.Mine
	brine.Scenario(t, specs.INBOX_021, "6677", brine.NewSteps().
		Given("a pull request of mine whose first blocker on me is {kind}", func(s *brine.Step) {
			m = blockerOnMe(b, s.Str("kind"), "")
		}).
		And("the agent is running on it, started by {trigger}", func(s *brine.Step) {
			m.Tend = &model.Tend{Status: "running", Head: m.PR.HeadSHA, Run: 1, Trigger: s.Str("trigger"), At: inboxNow.Add(-time.Minute)}
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its status is {status}", thenStatus(b)).
		And("it is live {live}", thenLive(b)).
		And("its why line is {why}", thenWhy(b)))
}

// waitingOn is a pull request of mine updated hours ago whose only
// blocker is kind, not on me.
func waitingOn(b *inbox, hours int, kind string) *model.Mine {
	m := b.mineAt(me)
	m.PR.UpdatedAt = hoursAgo(hours)
	text := "It needs an approving review."
	if kind != model.BlockReviewRequired {
		text = "1 check still running."
	}
	block(m, model.Blocker{Kind: kind, Text: text, OnYou: false})
	return m
}

// INBOX-022: Two days without activity
func TestINBOX_022(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_022, "9574", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		var m *model.Mine
		return brine.NewSteps().
			Given("a pull request of mine updated {hours} hours ago whose only blocker is {kind}, not on me", func(s *brine.Step) {
				m = waitingOn(b, s.Int("hours"), s.Str("kind"))
			}).
			And("its requested reviewers are {asked}", func(s *brine.Step) {
				m.State.RequestedReviewers = logins(s.Str("asked"))
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {group}", thenBand(b)).
			And("its button is {action}", thenButton(b))
	})
}

// INBOX-023: The nudge's why line
func TestINBOX_023(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_023, "685b", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		var m *model.Mine
		return brine.NewSteps().
			Given("a pull request of mine updated {hours} hours ago whose only blocker is {kind}, not on me", func(s *brine.Step) {
				m = waitingOn(b, s.Int("hours"), s.Str("kind"))
			}).
			And("its requested reviewers are {asked}", func(s *brine.Step) {
				m.State.RequestedReviewers = logins(s.Str("asked"))
			}).
			When("the inbox is built", built(b)).
			Then("it takes {minutes} minutes", thenMinutes(b)).
			And("its why line is {why}", thenWhy(b))
	})
}

// INBOX-024: Open findings
func TestINBOX_024(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_024, "8221", brine.NewSteps().
		Given("a pull request of mine with no blockers on me that is waiting for review", func(s *brine.Step) {
			waitingForReview(b.mineAt(me))
		}).
		And("its self-review is read with {findings} findings, {settled} of them settled, and an estimate of {minutes} minutes", func(s *brine.Step) {
			r := b.selfReview(me, "ready")
			r.Decisions, r.Answered, r.Minutes = s.Int("findings"), s.Int("settled"), s.Int("minutes")
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its button is {action}", thenButton(b)).
		And("it takes {minutes} minutes", thenMinutes(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-025: Open findings on a draft
func TestINBOX_025(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_025, "cd2c", brine.NewSteps().
		Given("a draft pull request of mine whose first blocker on me is {kind}", func(s *brine.Step) {
			m := blockerOnMe(b, s.Str("kind"), "")
			m.PR.Draft = true
		}).
		And("its self-review is read with {findings} findings, none settled", func(s *brine.Step) {
			r := b.selfReview(me, "ready")
			r.Decisions = s.Int("findings")
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its button is {action}", thenButton(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-026: A failing check comes before the self-review
func TestINBOX_026(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_026, "4680", brine.NewSteps().
		Given("a pull request of mine whose first blocker on me is {kind} with text {text}", func(s *brine.Step) {
			blockerOnMe(b, s.Str("kind"), s.Str("text"))
		}).
		And("its self-review is read with {findings} findings, none settled", func(s *brine.Step) {
			r := b.selfReview(me, "ready")
			r.Decisions = s.Int("findings")
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its button is {action}", thenButton(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-027: Ready to merge with the self-review still open
func TestINBOX_027(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_027, "35f2", brine.NewSteps().
		Given("a pull request of mine that is ready to merge", func(s *brine.Step) { readyToMerge(b.mineAt(me)) }).
		And("its self-review is read with {findings} findings, none settled", func(s *brine.Step) {
			r := b.selfReview(me, "ready")
			r.Decisions = s.Int("findings")
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its button is {action}", thenButton(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-028: Settled, not wrapped up
func TestINBOX_028(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_028, "0214", brine.NewSteps().
		Given("a pull request of mine with no blockers on me that is waiting for review", func(s *brine.Step) {
			waitingForReview(b.mineAt(me))
		}).
		And("its self-review is read with {findings} findings, all settled: {fixes} to fix and {notes} to note for reviewers", func(s *brine.Step) {
			r := b.selfReview(me, "ready")
			r.Decisions, r.Answered = s.Int("findings"), s.Int("findings")
			r.Fixes, r.Notes = s.Int("fixes"), s.Int("notes")
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its button is {action}", thenButton(b)).
		And("it takes {minutes} minutes", thenMinutes(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-029: A draft being self-reviewed
func TestINBOX_029(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_029, "4245", brine.NewSteps().
		Given("a draft pull request of mine whose first blocker on me is {kind}", func(s *brine.Step) {
			m := blockerOnMe(b, s.Str("kind"), "")
			m.PR.Draft = true
		}).
		And("its self-review is being read", func(s *brine.Step) { b.selfReview(me, "reading") }).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its status is {status}", thenStatus(b)).
		And("it is live {live}", thenLive(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-030: Waiting for review while being self-reviewed
func TestINBOX_030(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_030, "19bb", brine.NewSteps().
		Given("a pull request of mine whose only blocker is {kind}, not on me", func(s *brine.Step) {
			waitingOn(b, 1, s.Str("kind"))
		}).
		And("its self-review is being read", func(s *brine.Step) { b.selfReview(me, "reading") }).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its status is {status}", thenStatus(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-031: One row in each group
func TestINBOX_031(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_031, "6c27", brine.NewSteps().
		Given("a review by {who} in lane {lane} with no questions", func(s *brine.Step) {
			b.review("o/r#1", s.Str("who"), s.Str("lane"))
		}).
		And("a review by {who} in lane {lane}", func(s *brine.Step) {
			b.review("o/r#2", s.Str("who"), s.Str("lane"))
		}).
		And("a review by {who} in lane {lane}", func(s *brine.Step) {
			b.review("o/r#3", s.Str("who"), s.Str("lane"))
		}).
		And("a review by {who} in lane {lane} with {questions} question, none answered", func(s *brine.Step) {
			r := b.review("o/r#4", s.Str("who"), s.Str("lane"))
			r.Decisions = s.Int("questions")
		}).
		And("a pull request of mine that is ready to merge", func(s *brine.Step) { readyToMerge(b.mineAt(me)) }).
		When("the inbox is built", built(b)).
		Then("the groups of the rows, in order, are {groups}", func(s *brine.Step) {
			s.Equal(b.bands(), s.Str("groups"))
		}))
}

// INBOX-032: The mixed order of a busy inbox
func TestINBOX_032(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_032, "b27b", brine.NewSteps().
		Given("a review {key} by {who} in lane {lane} with {questions} questions, none answered, {minutes} minutes, found {hours} hours ago", func(s *brine.Step) {
			r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
			r.Decisions, r.Minutes, r.Found = s.Int("questions"), s.Int("minutes"), hoursAgo(s.Int("hours"))
		}).
		And("a review {key} by {who} in lane {lane} with no questions, {minutes} minutes, found {hours} hour ago", func(s *brine.Step) {
			r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
			r.Minutes, r.Found = s.Int("minutes"), hoursAgo(s.Int("hours"))
		}).
		And("a review {key} by {who} in lane {lane} with {questions} questions, both answered, found {hours} hours ago", func(s *brine.Step) {
			r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
			r.Decisions, r.Answered, r.Found = s.Int("questions"), s.Int("questions"), hoursAgo(s.Int("hours"))
		}).
		And("a review {key} by {who} in lane {lane} with {questions} question, none answered, {minutes} minutes, found {hours} hours ago", func(s *brine.Step) {
			r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
			r.Decisions, r.Minutes, r.Found = s.Int("questions"), s.Int("minutes"), hoursAgo(s.Int("hours"))
		}).
		And("a pull request of mine {key} that is ready to merge, updated {hours} hour ago", func(s *brine.Step) {
			m := b.mineAt(s.Str("key"))
			readyToMerge(m)
			m.PR.UpdatedAt = hoursAgo(s.Int("hours"))
		}).
		And("a pull request of mine {key} whose first blocker on me is {kind}, updated {hours} hour ago", func(s *brine.Step) {
			m := b.mineAt(s.Str("key"))
			stateFor(m, s.Str("kind"))
			block(m, model.Blocker{Kind: s.Str("kind"), Text: "It conflicts with the base branch.", OnYou: true})
			m.PR.UpdatedAt = hoursAgo(s.Int("hours"))
		}).
		When("the inbox is built", built(b)).
		Then("the rows, in order, are {keys}", thenOrder(b)))
}

// INBOX-033: A reviewer of yours goes ahead of a shorter review
func TestINBOX_033(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_033, "3dc7", brine.NewSteps().
		Given("a pull request of mine {key} with {who} requested as reviewer", func(s *brine.Step) {
			m := b.mineAt(s.Str("key"))
			waitingForReview(m)
			m.State.RequestedReviewers = []string{s.Str("who")}
		}).
		And("a review {key} by {who} in lane {lane} with {questions} question, none answered, {minutes} minutes, found {hours} hours ago", func(s *brine.Step) {
			r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
			r.Decisions, r.Minutes, r.Found = s.Int("questions"), s.Int("minutes"), hoursAgo(s.Int("hours"))
		}).
		And("a review {key} by {who} in lane {lane} with {questions} question, none answered, {minutes} minutes, found {hours} hour ago", func(s *brine.Step) {
			r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
			r.Decisions, r.Minutes, r.Found = s.Int("questions"), s.Int("minutes"), hoursAgo(s.Int("hours"))
		}).
		When("the inbox is built", built(b)).
		Then("the first row is {key}", thenFirst(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-034: Someone who already reviewed one of yours counts as reviewing it
func TestINBOX_034(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_034, "c873", brine.NewSteps().
		Given("a pull request of mine {key} on which {who} left a review", func(s *brine.Step) {
			m := b.mineAt(s.Str("key"))
			waitingForReview(m)
			m.Conversation.Reviews = []model.ReviewEvent{{ID: "r1", Author: s.Str("who"), State: "COMMENTED", Body: "Looks fine so far.", At: hoursAgo(3)}}
		}).
		And("a review {key} by {who} in lane {lane} with no questions, {minutes} minutes", func(s *brine.Step) {
			r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
			r.Minutes = s.Int("minutes")
		}).
		And("a review {key} by {who} in lane {lane} with no questions, {minutes} minutes", func(s *brine.Step) {
			r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
			r.Minutes = s.Int("minutes")
		}).
		When("the inbox is built", built(b)).
		Then("the first row is {key}", thenFirst(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-035: Waiting over a day moves a review up
func TestINBOX_035(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_035, "b926", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review {key} by {who} in lane {lane} with no questions, {minutes} minutes, found {hours} hours ago", func(s *brine.Step) {
				r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
				r.Minutes, r.Found = s.Int("minutes"), hoursAgo(s.Int("hours"))
			}).
			And("a review {key} by {who} in lane {lane} with no questions, {minutes} minutes, found {hours} hours ago", func(s *brine.Step) {
				r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
				r.Minutes, r.Found = s.Int("minutes"), hoursAgo(s.Int("hours"))
			}).
			When("the inbox is built", built(b)).
			Then("the first row is {key}", thenFirst(b)).
			And("the why line of {key} is {why}", func(s *brine.Step) {
				s.Equal(b.row(s.Str("key")).Why, s.Str("why"))
			})
	})
}

// INBOX-036: The same estimate, the oldest first
func TestINBOX_036(t *testing.T) {
	b := newInbox()
	add := func(s *brine.Step) {
		r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
		r.Minutes, r.Found = s.Int("minutes"), hoursAgo(s.Int("hours"))
	}
	brine.Scenario(t, specs.INBOX_036, "779e", brine.NewSteps().
		Given("a review {key} by {who} in lane {lane} with no questions, {minutes} minutes, found {hours} hours ago", add).
		And("a review {key} by {who} in lane {lane} with no questions, {minutes} minutes, found {hours} hours ago", add).
		When("the inbox is built", built(b)).
		Then("the rows, in order, are {keys}", thenOrder(b)))
}

// INBOX-037: Two posted reviews
func TestINBOX_037(t *testing.T) {
	b := newInbox()
	add := func(s *brine.Step) {
		r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
		r.Found = hoursAgo(s.Int("hours"))
	}
	brine.Scenario(t, specs.INBOX_037, "175c", brine.NewSteps().
		Given("a review {key} by {who} in lane {lane}, found {hours} hours ago", add).
		And("a review {key} by {who} in lane {lane}, found {hours} hour ago", add).
		When("the inbox is built", built(b)).
		Then("the rows, in order, are {keys}", thenOrder(b)))
}

// snooze puts the subject row aside as of a minute ago.
func (b *inbox) snooze(kind string) {
	var pr model.PR
	for _, r := range b.reviews {
		if r.Key == b.subject {
			pr = r.PR
		}
	}
	for _, m := range b.mine {
		if m.PR.Key() == b.subject {
			pr = m.PR
		}
	}
	sn := review.Snooze{Kind: kind, At: inboxNow.Add(-time.Minute)}
	switch kind {
	case review.SnoozeTomorrow:
		sn.Until = inboxNow.Add(20 * time.Hour)
	case review.SnoozeChange:
		sn.Head, sn.Updated = pr.HeadSHA, pr.UpdatedAt
	}
	b.snoozes[b.subject] = sn
}

// INBOX-038: A snoozed row
func TestINBOX_038(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_038, "d74e", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review by {who} in lane {lane} with {questions} question, none answered", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("who"), s.Str("lane"))
				r.Decisions = s.Int("questions")
			}).
			And("it is snoozed {kind}", func(s *brine.Step) { b.snooze(s.Str("kind")) }).
			When("the inbox is built", built(b)).
			Then("its row is in {group}", thenBand(b)).
			And("its status is {status}", thenStatus(b)).
			And("its snooze is {kind}", thenSnooze(b)).
			And("its why line is {why}", thenWhy(b))
	})
}

// INBOX-039: A snoozed pull request of mine that was ready to merge
func TestINBOX_039(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_039, "cd9a", brine.NewSteps().
		Given("a pull request of mine that is ready to merge", func(s *brine.Step) { readyToMerge(b.mineAt(me)) }).
		And("it is snoozed {kind} with nothing changed since", func(s *brine.Step) { b.snooze(s.Str("kind")) }).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its status is {status}", thenStatus(b)))
}

// INBOX-040: A posted review stays under Reviewed
func TestINBOX_040(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_040, "4b6b", brine.NewSteps().
		Given("a review by {who} in lane {lane}", func(s *brine.Step) {
			b.review("o/r#1", s.Str("who"), s.Str("lane"))
		}).
		And("it is snoozed {kind}", func(s *brine.Step) { b.snooze(s.Str("kind")) }).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its snooze is {kind}", thenSnooze(b)))
}

func clock(day time.Time, hhmm string) time.Time {
	t, err := time.Parse("15:04", hhmm)
	if err != nil {
		panic(err)
	}
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, day.Location())
}

// INBOX-041: Has it changed
func TestINBOX_041(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_041, "110a", func(row *brine.RowSpec) *brine.Steps {
		day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
		var sn review.Snooze
		var pr model.PR
		return brine.NewSteps().
			Given("a pull request at head {head} updated at {time} snoozed {kind}", func(s *brine.Step) {
				at := clock(day, s.Time("time"))
				sn = review.Snooze{Kind: s.Str("kind"), Head: s.Str("head"), Updated: at, At: at.Add(time.Second)}
			}).
			When("it is at head {head} and updated at {updated}", func(s *brine.Step) {
				pr = prFor("o/r#1")
				pr.HeadSHA, pr.UpdatedAt = s.Str("head"), clock(day, s.Time("updated"))
			}).
			Then("the snooze is over {over}", func(s *brine.Step) {
				s.Equal(yesno(sn.Awake(pr, clock(day, "16:00"))), s.Str("over"))
			})
	})
}

// The engine-backed examples: a review in the demo inbox, snoozed through
// Engine.SnoozeKey and seen through Engine.Unified.

// snoozerZone is the snoozer's time zone: away from UTC, so a "tomorrow" read
// in another zone would show.
var snoozerZone = time.FixedZone("UTC-5", -5*60*60)

type snoozeWorld struct {
	eng  *review.Engine
	home string
	key  string
}

func inboxWithReview(t *testing.T) *snoozeWorld {
	eng, home := start(t)
	w := &snoozeWorld{eng: eng, home: home}
	for i := 0; i < 500 && w.key == ""; i++ {
		if rs := eng.List().Reviews; len(rs) > 0 {
			w.key = rs[0].Key
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if w.key == "" {
		t.Fatal("no review in the inbox")
	}
	return w
}

func at(date, hhmm string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", date+" "+hhmm, snoozerZone)
	if err != nil {
		panic(err)
	}
	return t
}

func (w *snoozeWorld) snoozed(eng *review.Engine, now time.Time) bool {
	it, _ := findItem(eng.Unified(now), w.key)
	return it.Snoozed != ""
}

// INBOX-042: Tomorrow morning
func TestINBOX_042(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_042, "4c3a", func(row *brine.RowSpec) *brine.Steps {
		var w *snoozeWorld
		var now time.Time
		return brine.NewSteps().
			Given("a review in the inbox snoozed {kind} on {date} at {time}", func(s *brine.Step) {
				w = inboxWithReview(t)
				s.NoError(w.eng.SnoozeKey(w.key, s.Str("kind"), at(s.Date("date"), s.Time("time"))))
			}).
			When("the inbox is built on {date} at {time}", func(s *brine.Step) {
				now = at(s.Date("date"), s.Time("time"))
			}).
			Then("the row is snoozed {still}", func(s *brine.Step) {
				s.Equal(yesno(w.snoozed(w.eng, now)), s.Str("still"))
			})
	})
}

// INBOX-044: Waking by hand
func TestINBOX_044(t *testing.T) {
	var w *snoozeWorld
	now := time.Now().In(snoozerZone)
	brine.Scenario(t, specs.INBOX_044, "8140", brine.NewSteps().
		Given("a review in the inbox snoozed {kind}", func(s *brine.Step) {
			w = inboxWithReview(t)
			s.NoError(w.eng.SnoozeKey(w.key, s.Str("kind"), now))
		}).
		When("I wake it", func(s *brine.Step) { s.NoError(w.eng.SnoozeKey(w.key, "", now)) }).
		Then("the row is snoozed {snoozed}", func(s *brine.Step) {
			s.Equal(yesno(w.snoozed(w.eng, now)), s.Str("snoozed"))
		}))
}

// INBOX-045: A snooze survives a restart
func TestINBOX_045(t *testing.T) {
	var w *snoozeWorld
	var again *review.Engine
	now := time.Now().In(snoozerZone)
	brine.Scenario(t, specs.INBOX_045, "9ad1", brine.NewSteps().
		Given("a review in the inbox snoozed {kind}", func(s *brine.Step) {
			w = inboxWithReview(t)
			s.NoError(w.eng.SnoozeKey(w.key, s.Str("kind"), now))
		}).
		When("Docket restarts on the same home", func(s *brine.Step) {
			again = review.New(w.home, demo.GitHub{Home: w.home}, demo.Checkout{Home: w.home}, w.eng.Rules)
		}).
		Then("the row is snoozed {snoozed}", func(s *brine.Step) {
			s.Equal(yesno(w.snoozed(again, now)), s.Str("snoozed"))
		}))
}

// INBOX-046: An ended snooze is forgotten
func TestINBOX_046(t *testing.T) {
	var w *snoozeWorld
	var again time.Time
	brine.Scenario(t, specs.INBOX_046, "4184", brine.NewSteps().
		Given("a review in the inbox snoozed {kind} on {date} at {time}", func(s *brine.Step) {
			w = inboxWithReview(t)
			s.NoError(w.eng.SnoozeKey(w.key, s.Str("kind"), at(s.Date("date"), s.Time("time"))))
		}).
		When("the inbox is built on {date} at {time}", func(s *brine.Step) {
			w.eng.Unified(at(s.Date("date"), s.Time("time")))
		}).
		And("the inbox is built again on {date} at {time}", func(s *brine.Step) {
			again = at(s.Date("date"), s.Time("time"))
		}).
		Then("the row is snoozed {snoozed}", func(s *brine.Step) {
			s.Equal(yesno(w.snoozed(w.eng, again)), s.Str("snoozed"))
		}))
}

// INBOX-047: Snoozes that are refused
func TestINBOX_047(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_047, "662a", func(row *brine.RowSpec) *brine.Steps {
		var w *snoozeWorld
		var err error
		return brine.NewSteps().
			Given("a review in the inbox", func(s *brine.Step) { w = inboxWithReview(t) }).
			When("I snooze {key} {kind}", func(s *brine.Step) {
				key := s.Str("key")
				if key == "the review" {
					key = w.key
				}
				err = w.eng.SnoozeKey(key, s.Str("kind"), time.Now())
			}).
			Then("the snooze is refused with {error}", func(s *brine.Step) {
				msg := ""
				if err != nil {
					msg = err.Error()
				}
				s.Contains(msg, s.Str("error"))
			})
	})
}

// INBOX-048: Old heads and closed pull requests go
func TestINBOX_048(t *testing.T) {
	var eng *review.Engine
	var home, current, older string
	var key string
	reviewDir := func(key, head string) string {
		owner, repo, n, _ := model.ParseRef(key)
		return filepath.Join(home, "reviews", owner, repo, strconv.Itoa(n), head)
	}
	state := func(path string) string {
		if _, err := os.Stat(path); err == nil {
			return "kept"
		}
		return "removed"
	}
	brine.Scenario(t, specs.INBOX_048, "aac7", brine.NewSteps().
		Given("the review of {key} has been read", func(s *brine.Step) {
			eng, home = start(t)
			key = s.Str("key")
			current = filepath.Dir(waitReady(t, eng, key).OutDir)
		}).
		And("a checkout of {key} at the older head {head}", func(s *brine.Step) {
			older = reviewDir(s.Str("key"), s.Str("head"))
			s.NoError(os.MkdirAll(filepath.Join(older, "head"), 0o755))
		}).
		And("a checkout of {key}, which is not in the queue, at head {head}", func(s *brine.Step) {
			s.NoError(os.MkdirAll(filepath.Join(reviewDir(s.Str("key"), s.Str("head")), "head"), 0o755))
		}).
		When("the checkouts are swept", func(s *brine.Step) {
			// A read keeps its heads until it has fully finished, so give the
			// sweep a few goes before looking.
			deadline := time.Now().Add(5 * time.Second)
			for {
				eng.Sweep(context.Background())
				if state(older) == "removed" || time.Now().After(deadline) {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
		}).
		Then("the checkout at head {head} is {state}", func(s *brine.Step) {
			s.Equal(state(reviewDir(key, s.Str("head"))), s.Str("state"))
		}).
		And("the directory {dir} is {state}", func(s *brine.Step) {
			s.Equal(state(filepath.Join(home, filepath.FromSlash(s.Str("dir")))), s.Str("state"))
		}).
		And("the checkout the brief was read at is {state}", func(s *brine.Step) {
			s.Equal(state(filepath.Join(current, "out")), s.Str("state"))
		}))
}

// R22: someone else's draft, as BuildInbox places it.

// draftReview is a review by who in lane, of a pull request that is a draft.
func (b *inbox) draftReview(who, lane string) *review.Summary {
	r := b.review("o/r#1", who, lane)
	r.PR.Draft = true
	return r
}

// INBOX-051: A draft waits, wherever its read stands
func TestINBOX_051(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_051, "780d", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review by {who} in lane {lane} of a pull request that is a draft", func(s *brine.Step) {
				b.draftReview(s.Str("who"), s.Str("lane"))
			}).
			When("the inbox is built", built(b)).
			Then("its row is in {group}", thenBand(b)).
			And("its status is {status}", thenStatus(b)).
			And("its button is {action}", thenButton(b)).
			And("it is live {live}", thenLive(b)).
			And("its why line is {why}", thenWhy(b))
	})
}

// INBOX-052: A review you posted stays under Reviewed
func TestINBOX_052(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_052, "9852", brine.NewSteps().
		Given("a review by {who} in lane {lane} of a pull request that is a draft", func(s *brine.Step) {
			b.draftReview(s.Str("who"), s.Str("lane"))
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-053: A draft you added by hand is placed like any review
func TestINBOX_053(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_053, "f4e6", brine.NewSteps().
		Given("a review by {who} in lane {lane} with {questions} questions, {answered} of them answered, of a pull request that is a draft I added by hand", func(s *brine.Step) {
			r := b.draftReview(s.Str("who"), s.Str("lane"))
			r.PR.Why = []string{"added by hand"}
			r.Decisions, r.Answered = s.Int("questions"), s.Int("answered")
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its button is {action}", thenButton(b)).
		And("its why line is {why}", thenWhy(b)))
}

// R23: whether the agent reads someone else's draft. These run the real loop
// through the SIGN harness (a fake GitHub, staged briefs and the scripted
// agent), counting reads as the checkouts the engine asks for.

const draftKey = "acme/api#21"

// countingPrep is the SIGN checkout, counting the checkouts made per pull
// request: one for each read the agent starts.
type countingPrep struct {
	*signPrep
	mu sync.Mutex
	n  map[string]int
}

func (p *countingPrep) Prepare(ctx context.Context, pr model.PR) (repo.Workspace, string, error) {
	p.mu.Lock()
	p.n[pr.Key()]++
	p.mu.Unlock()
	return p.signPrep.Prepare(ctx, pr)
}

func (p *countingPrep) count(key string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.n[key]
}

type draftWorld struct {
	*signWorld
	reads *countingPrep
}

func newDraftWorld(t *testing.T) *draftWorld {
	w := &draftWorld{signWorld: newSign(t)}
	w.reads = &countingPrep{signPrep: w.prep, n: map[string]int{}}
	w.engine().Prep = w.reads
	return w
}

// twoQuestions is a brief with two questions, d1 and d2.
func twoQuestions() (*model.Brief, string) { return threeDecisions("d1", "d2") }

// list puts a pull request by who on GitHub, waiting on my review when
// waiting is true, with a brief staged for its head.
func (w *draftWorld) list(key, who, head string, draft, waiting bool) {
	b, p := twoQuestions()
	w.add(key, head, b, p)
	w.gh.mu.Lock()
	defer w.gh.mu.Unlock()
	pr := w.gh.prs[key]
	pr.Author, pr.Draft = who, draft
	w.gh.prs[key] = pr
	if !waiting {
		var order []string
		for _, k := range w.gh.order {
			if k != key {
				order = append(order, k)
			}
		}
		w.gh.order = order
	}
}

// change edits the pull request on GitHub as its author who.
func (w *draftWorld) change(key, who string, f func(*model.PR)) {
	w.t.Helper()
	w.gh.mu.Lock()
	defer w.gh.mu.Unlock()
	pr := w.gh.prs[key]
	if pr.Author != who {
		w.t.Fatalf("setup: %s is by %q, not %q", key, pr.Author, who)
	}
	f(&pr)
	pr.UpdatedAt = time.Now()
	w.gh.prs[key] = pr
}

// readsSettle is how many reads of key were started once the engine has had
// time to start any it would: a count of none after a pause, any other count
// once it is reached and a pause shows no more follow.
func (w *draftWorld) readsSettle(key string, want int) int {
	deadline := time.Now().Add(20 * time.Second)
	for want > 0 && w.reads.count(key) < want && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(time.Second)
	return w.reads.count(key)
}

// answers is how many of the review's questions have an answer, once any
// read under way has finished.
func (w *draftWorld) answers(key string) int {
	deadline := time.Now().Add(20 * time.Second)
	var v *review.View
	for time.Now().Before(deadline) {
		var ok bool
		if v, ok = w.engine().Get(key); ok && v.Status != "reading" && v.Status != "queued" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if v == nil {
		return -1
	}
	n := 0
	for _, a := range v.Answers {
		if a.Option != "" {
			n++
		}
	}
	return n
}

func thenReads(w **draftWorld, name string) func(s *brine.Step) {
	return func(s *brine.Step) {
		s.Equal((*w).readsSettle(draftKey, s.Int(name)), s.Int(name))
	}
}

// INBOX-054: A draft is read once it is ready
func TestINBOX_054(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_054, "f175", func(row *brine.RowSpec) *brine.Steps {
		var w *draftWorld
		return brine.NewSteps().
			Given("a pull request by {who} waiting on my review that {draft} a draft", func(s *brine.Step) {
				w = newDraftWorld(t)
				w.list(draftKey, s.Str("who"), "aaa111", s.Str("draft") == "is", true)
			}).
			When("Docket syncs", func(s *brine.Step) { w.start() }).
			Then("the agent has read it {before} times", thenReads(&w, "before")).
			When("{who} marks it ready for review and Docket syncs again", func(s *brine.Step) {
				w.change(draftKey, s.Str("who"), func(pr *model.PR) { pr.Draft = false })
				s.NoError(w.engine().Sync(context.Background()))
			}).
			Then("the agent has read it {after} times", thenReads(&w, "after"))
	})
}

// INBOX-055: A draft you added by hand is read at once
func TestINBOX_055(t *testing.T) {
	var w *draftWorld
	brine.Scenario(t, specs.INBOX_055, "10bb", brine.NewSteps().
		Given("a pull request by {who} that is a draft", func(s *brine.Step) {
			w = newDraftWorld(t)
			w.list(draftKey, s.Str("who"), "aaa111", true, false)
			w.start()
		}).
		When("I add it by hand", func(s *brine.Step) {
			_, err := w.engine().Add(context.Background(), draftKey)
			s.NoError(err)
		}).
		Then("the agent has read it {times} times", thenReads(&w, "times")))
}

// INBOX-056: Turned back to a draft, with answers given
func TestINBOX_056(t *testing.T) {
	var w *draftWorld
	brine.Scenario(t, specs.INBOX_056, "5155", brine.NewSteps().
		Given("a review by {who} that has been read, with {answered} of its {questions} questions answered", func(s *brine.Step) {
			w = newDraftWorld(t)
			w.list(draftKey, s.Str("who"), "aaa111", false, true)
			w.start()
			v := w.waitReady(draftKey, "aaa111")
			if len(v.Brief.Decisions) != s.Int("questions") {
				t.Fatalf("setup: the brief has %d questions", len(v.Brief.Decisions))
			}
			for i := 0; i < s.Int("answered"); i++ {
				s.NoError(w.answer(draftKey, v.Brief.Decisions[i].ID, "accept", ""))
			}
		}).
		When("{who} turns it back into a draft, pushes a new commit, and Docket syncs", func(s *brine.Step) {
			b, p := twoQuestions()
			w.stage(draftKey, "bbb222", b, p)
			w.change(draftKey, s.Str("who"), func(pr *model.PR) { pr.Draft, pr.HeadSHA = true, "bbb222" })
			w.sync()
		}).
		Then("the agent has read it {times} times", thenReads(&w, "times")).
		And("the review has {answers} answers", func(s *brine.Step) {
			s.Equal(w.answers(draftKey), s.Int("answers"))
		}).
		When("{who} marks it ready for review and Docket syncs again", func(s *brine.Step) {
			w.change(draftKey, s.Str("who"), func(pr *model.PR) { pr.Draft = false })
			s.NoError(w.engine().Sync(context.Background()))
		}).
		Then("the agent has read it {times} times", thenReads(&w, "times")).
		And("the review has {answers} answers", func(s *brine.Step) {
			s.Equal(w.answers(draftKey), s.Int("answers"))
		}))
}

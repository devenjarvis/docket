package review_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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
	snoozes map[string]review.Snooze
	subject string // the key "its row" means
	items   []review.Item
	focus   review.Item // the row a following "its why line" means
}

func newInbox() *inbox {
	return &inbox{snoozes: map[string]review.Snooze{}}
}

// inboxOf is review.BuildInbox over the reviews, my pull requests and the
// snoozes. It hands BuildInbox each input by its type and leaves any other
// parameter at its zero value, so it holds whatever else BuildInbox takes
// (it once took the self-reviews of my own pull requests).
func inboxOf(viewer string, reviews []review.Summary, mine []model.Mine, snoozes map[string]review.Snooze, now time.Time) []review.Item {
	fn := reflect.ValueOf(review.BuildInbox)
	ft := fn.Type()
	args := make([]reflect.Value, ft.NumIn())
	for i := range args {
		switch in := ft.In(i); in {
		case reflect.TypeOf(viewer):
			args[i] = reflect.ValueOf(viewer)
		case reflect.TypeOf(reviews):
			args[i] = reflect.ValueOf(reviews)
		case reflect.TypeOf(mine):
			args[i] = reflect.ValueOf(mine)
		case reflect.TypeOf(snoozes):
			args[i] = reflect.ValueOf(snoozes)
		case reflect.TypeOf(now):
			args[i] = reflect.ValueOf(now)
		default:
			args[i] = reflect.Zero(in)
		}
	}
	items, _ := fn.Call(args)[0].Interface().([]review.Item)
	return items
}

// rewriteJSON lays fields over v's JSON and reads it back into v, so a test
// can set what a row says the way Docket writes it, whatever Go fields hold
// it. A field v's type does not have is dropped on the way back.
func rewriteJSON(v any, fields map[string]any) {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		panic(err)
	}
	for k, x := range fields {
		doc[k] = x
	}
	raw, _ = json.Marshal(doc)
	if err := json.Unmarshal(raw, v); err != nil {
		panic(err)
	}
}

// withCall gives a review the agent's call and its call why, as the queue
// row carries them from the brief: "call" and "callWhy" in its JSON, the
// names the brief uses. An empty call leaves the call unset.
func withCall(r *review.Summary, call, why string) {
	fields := map[string]any{"callWhy": why}
	if call != "" {
		fields["call"] = call
	}
	rewriteJSON(r, fields)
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

func (b *inbox) build() {
	var rs []review.Summary
	for _, r := range b.reviews {
		rs = append(rs, *r)
	}
	var ms []model.Mine
	for _, m := range b.mine {
		ms = append(ms, *m)
	}
	b.items = inboxOf(viewer, rs, ms, b.snoozes, inboxNow)
	b.focus = b.row(b.subject)
}

// inboxRow is the row of key among items.
func inboxRow(items []review.Item, key string) (review.Item, bool) {
	for _, it := range items {
		if it.Key == key {
			return it, true
		}
	}
	return review.Item{}, false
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
	brine.ScenarioRows(t, specs.INBOX_001, "2a2e", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review by {who} in lane {lane} with {decisions} questions, {answered} of them answered, an estimate of {minutes} minutes and the call why {callwhy}", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("who"), s.Str("lane"))
				r.Decisions, r.Answered, r.Minutes = s.Int("decisions"), s.Int("answered"), s.Int("minutes")
				withCall(r, "", s.Str("callwhy"))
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
	brine.Scenario(t, specs.INBOX_003, "8d9c", brine.NewSteps().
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
	brine.ScenarioRows(t, specs.INBOX_004, "ac7e", func(row *brine.RowSpec) *brine.Steps {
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
	brine.ScenarioRows(t, specs.INBOX_005, "c197", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review by {who} in lane {lane} with no questions, an estimate of {minutes} minutes, the call {call} and the call why {why}", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("who"), s.Str("lane"))
				r.Minutes = s.Int("minutes")
				withCall(r, s.Str("call"), s.Str("why"))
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
	brine.ScenarioRows(t, specs.INBOX_006, "974f", func(row *brine.RowSpec) *brine.Steps {
		b := newInbox()
		return brine.NewSteps().
			Given("a review by {who} in lane {lane} with no questions, {contradicted} contradicted claims and the call why {callwhy}", func(s *brine.Step) {
				r := b.review("o/r#1", s.Str("who"), s.Str("lane"))
				r.Contra = s.Int("contradicted")
				withCall(r, "", s.Str("callwhy"))
			}).
			When("the inbox is built", built(b)).
			Then("its why line is {why}", thenWhy(b))
	})
}

// INBOX-007: Being read
func TestINBOX_007(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_007, "4742", brine.NewSteps().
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
	brine.Scenario(t, specs.INBOX_008, "e0b5", brine.NewSteps().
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
	brine.Scenario(t, specs.INBOX_009, "535a", brine.NewSteps().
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
	brine.Scenario(t, specs.INBOX_010, "b9d1", brine.NewSteps().
		Given("a review by {who} in lane {lane} with no error text", func(s *brine.Step) {
			b.review("o/r#1", s.Str("who"), s.Str("lane"))
		}).
		When("the inbox is built", built(b)).
		Then("its why line is {why}", thenWhy(b)))
}

// INBOX-011: A review you posted
func TestINBOX_011(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_011, "22d8", brine.NewSteps().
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
	brine.Scenario(t, specs.INBOX_012, "2d56", brine.NewSteps().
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
	brine.Scenario(t, specs.INBOX_013, "e4ad", brine.NewSteps().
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

// INBOX-016: The first blocker on me
func TestINBOX_016(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_016, "6415", func(row *brine.RowSpec) *brine.Steps {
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
	brine.Scenario(t, specs.INBOX_017, "60f9", brine.NewSteps().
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
	brine.Scenario(t, specs.INBOX_018, "9eda", brine.NewSteps().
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
			// The run is written the way the pull request's JSON carries it,
			// under "tend" as it was and "run" as it is to be, so this holds
			// whichever Go field keeps it.
			run := map[string]any{"status": "running", "head": m.PR.HeadSHA, "run": 1,
				"trigger": s.Str("trigger"), "at": inboxNow.Add(-time.Minute)}
			rewriteJSON(m, map[string]any{"tend": run, "run": run})
		}).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its status is {status}", thenStatus(b)).
		And("it is live {live}", thenLive(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-031: One row in each group
func TestINBOX_031(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_031, "a5a3", brine.NewSteps().
		Given("a review by {who} in lane {lane}", func(s *brine.Step) {
			b.review("o/r#1", s.Str("who"), s.Str("lane"))
		}).
		And("a review by {who} in lane {lane}", func(s *brine.Step) {
			b.review("o/r#2", s.Str("who"), s.Str("lane"))
		}).
		And("a review by {who} in lane {lane} with {questions} question, none answered", func(s *brine.Step) {
			r := b.review("o/r#3", s.Str("who"), s.Str("lane"))
			r.Decisions = s.Int("questions")
		}).
		When("the inbox is built", built(b)).
		Then("the groups of the rows, in order, are {groups}", func(s *brine.Step) {
			s.Equal(b.bands(), s.Str("groups"))
		}))
}

// INBOX-032: The mixed order of a busy inbox
func TestINBOX_032(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_032, "5d53", brine.NewSteps().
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

// INBOX-036: The same estimate, the oldest first
func TestINBOX_036(t *testing.T) {
	b := newInbox()
	add := func(s *brine.Step) {
		r := b.review(s.Str("key"), s.Str("who"), s.Str("lane"))
		r.Minutes, r.Found = s.Int("minutes"), hoursAgo(s.Int("hours"))
	}
	brine.Scenario(t, specs.INBOX_036, "2326", brine.NewSteps().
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
	brine.Scenario(t, specs.INBOX_037, "5e8f", brine.NewSteps().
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
	if kind == review.SnoozeChange {
		sn.Head, sn.Updated = pr.HeadSHA, pr.UpdatedAt
	}
	b.snoozes[b.subject] = sn
}

// INBOX-038: A snoozed row
func TestINBOX_038(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_038, "a76b", brine.NewSteps().
		Given("a review by {who} in lane {lane} with {questions} question, none answered", func(s *brine.Step) {
			r := b.review("o/r#1", s.Str("who"), s.Str("lane"))
			r.Decisions = s.Int("questions")
		}).
		And("it is snoozed {kind}", func(s *brine.Step) { b.snooze(s.Str("kind")) }).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its status is {status}", thenStatus(b)).
		And("its snooze is {kind}", thenSnooze(b)).
		And("its why line is {why}", thenWhy(b)))
}

// INBOX-039: A snoozed pull request of mine that was ready to merge
func TestINBOX_039(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_039, "44eb", brine.NewSteps().
		Given("a pull request of mine that is ready to merge", func(s *brine.Step) { readyToMerge(b.mineAt(me)) }).
		And("it is snoozed {kind} with nothing changed since", func(s *brine.Step) { b.snooze(s.Str("kind")) }).
		When("the inbox is built", built(b)).
		Then("its row is in {group}", thenBand(b)).
		And("its status is {status}", thenStatus(b)))
}

// INBOX-040: A posted review stays under Posted
func TestINBOX_040(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_040, "218b", brine.NewSteps().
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

// snoozerZone is the snoozer's time zone, away from UTC.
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

func (w *snoozeWorld) snoozed(eng *review.Engine, now time.Time) bool {
	it, _ := inboxRow(eng.Unified(now), w.key)
	return it.Snoozed != ""
}

// INBOX-044: Waking by hand
func TestINBOX_044(t *testing.T) {
	var w *snoozeWorld
	now := time.Now().In(snoozerZone)
	brine.Scenario(t, specs.INBOX_044, "aa98", brine.NewSteps().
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
	brine.Scenario(t, specs.INBOX_045, "9fbf", brine.NewSteps().
		Given("a review in the inbox snoozed {kind}", func(s *brine.Step) {
			w = inboxWithReview(t)
			s.NoError(w.eng.SnoozeKey(w.key, s.Str("kind"), now))
		}).
		When("Docket restarts on the same home", func(s *brine.Step) {
			again = newEngine(t, w.home, demo.GitHub{Home: w.home}, demo.Checkout{Home: w.home})
		}).
		Then("the row is snoozed {snoozed}", func(s *brine.Step) {
			s.Equal(yesno(w.snoozed(again, now)), s.Str("snoozed"))
		}))
}

// INBOX-046: An ended snooze is forgotten. It runs on the SIGN harness,
// whose GitHub lets a test move a pull request's head. The move to the new
// head is a push, so the pull request's update time moves too. The move back
// puts the update time back where it was when the review was snoozed as
// well: were the ended snooze still kept, the pull request would then look
// as it did when it was snoozed, and the row would be asleep again.
func TestINBOX_046(t *testing.T) {
	const key = "acme/api#46"
	var w *signWorld
	var snoozedAt time.Time
	now := time.Now()
	moveTo := func(head string, updated time.Time) {
		w.gh.mu.Lock()
		p := w.gh.prs[key]
		p.HeadSHA, p.UpdatedAt = head, updated
		w.gh.prs[key] = p
		w.gh.mu.Unlock()
		w.sync()
		w.engine().Unified(now)
	}
	brine.Scenario(t, specs.INBOX_046, "074f", brine.NewSteps().
		Given("a review in the inbox at head {head} snoozed {kind}", func(s *brine.Step) {
			w = newSign(t)
			b, p := twoQuestions()
			w.add(key, s.Str("head"), b, p)
			w.gh.mu.Lock()
			snoozedAt = w.gh.prs[key].UpdatedAt
			w.gh.mu.Unlock()
			w.start()
			w.waitReady(key, s.Str("head"))
			s.NoError(w.engine().SnoozeKey(key, s.Str("kind"), now))
		}).
		When("it moves to head {head} and the inbox is built", func(s *brine.Step) {
			b, p := twoQuestions()
			w.stage(key, s.Str("head"), b, p)
			moveTo(s.Str("head"), snoozedAt.Add(time.Minute))
		}).
		And("it moves back to head {head} and the inbox is built again", func(s *brine.Step) {
			moveTo(s.Str("head"), snoozedAt)
		}).
		Then("the row is snoozed {snoozed}", func(s *brine.Step) {
			it, _ := inboxRow(w.engine().Unified(now), key)
			s.Equal(yesno(it.Snoozed != ""), s.Str("snoozed"))
		}))
}

// INBOX-047: Snoozes that are refused
func TestINBOX_047(t *testing.T) {
	brine.ScenarioRows(t, specs.INBOX_047, "0a26", func(row *brine.RowSpec) *brine.Steps {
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
				s.Equal(msg, s.Str("error"))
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
	brine.ScenarioRows(t, specs.INBOX_051, "a3be", func(row *brine.RowSpec) *brine.Steps {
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

// INBOX-052: A review you posted stays under Posted
func TestINBOX_052(t *testing.T) {
	b := newInbox()
	brine.Scenario(t, specs.INBOX_052, "5906", brine.NewSteps().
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
	brine.Scenario(t, specs.INBOX_053, "799e", brine.NewSteps().
		Given("a review by {who} in lane {lane} with {questions} questions, {answered} of them answered and the call why {callwhy}, of a pull request that is a draft I added by hand", func(s *brine.Step) {
			r := b.draftReview(s.Str("who"), s.Str("lane"))
			r.PR.Why = []string{"added by hand"}
			r.Decisions, r.Answered = s.Int("questions"), s.Int("answered")
			withCall(r, "", s.Str("callwhy"))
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

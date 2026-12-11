package review

import (
	"strings"
	"testing"
	"time"

	"github.com/devenjarvis/docket/internal/model"
)

var inboxNow = time.Date(2026, 11, 27, 15, 0, 0, 0, time.UTC)

func rev(n int, author, lane string, minutes, decisions, answered int, found time.Duration) Summary {
	pr := model.PR{Owner: "o", Repo: "r", Number: n, Author: author, Title: "t"}
	return Summary{Key: pr.Key(), PR: pr, Status: "ready", Lane: lane, Minutes: minutes,
		Decisions: decisions, Answered: answered, Found: inboxNow.Add(-found)}
}

func own(n int, lane string, updated time.Duration, blockers ...model.Blocker) model.Mine {
	pr := model.PR{Owner: "o", Repo: "r", Number: n, Author: "me", Title: "t", BaseRef: "main", UpdatedAt: inboxNow.Add(-updated)}
	return model.Mine{PR: pr, Lane: lane, Blockers: blockers}
}

func keys(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Key)
	}
	return out
}

func find(t *testing.T, items []Item, n int) Item {
	t.Helper()
	for _, it := range items {
		if it.PR.Number == n {
			return it
		}
	}
	t.Fatalf("no row for #%d", n)
	return Item{}
}

func TestInboxBandsAndOrder(t *testing.T) {
	reviews := []Summary{
		rev(1, "ana", "judgment", 18, 3, 0, 2*time.Hour),    // review, 18 min
		rev(2, "ben", "clear", 2, 0, 0, time.Hour),          // read, 2 min
		rev(3, "chen", "judgment", 3, 2, 2, 3*time.Hour),    // only needs posting
		rev(4, "dmitri", "judgment", 6, 1, 0, 50*time.Hour), // review, 6 min, however long it waited
	}
	mine := []model.Mine{
		own(10, model.LaneReady, time.Hour), // merge
		own(11, model.LaneNeedsYou, time.Hour, model.Blocker{Kind: model.BlockConflicts, Text: "It conflicts.", OnYou: true}),
	}
	got := keys(BuildInbox("me", reviews, mine, nil, inboxNow))
	want := []string{"o/r#3", "o/r#10", "o/r#2", "o/r#4", "o/r#11", "o/r#1"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("order:\n got %v\nwant %v", got, want)
	}
	for _, it := range BuildInbox("me", reviews, mine, nil, inboxNow) {
		if it.Band != BandNeedsYou {
			t.Errorf("#%d is in %q", it.PR.Number, it.Band)
		}
	}
}

func TestInboxNoNudge(t *testing.T) {
	stale := own(31, model.LaneWaiting, 72*time.Hour, model.Blocker{Kind: model.BlockReviewRequired, Text: "x"})
	stale.State.RequestedReviewers = []string{"dmitri"}
	it := find(t, BuildInbox("me", nil, []model.Mine{stale}, nil, inboxNow), 31)
	if it.Band != BandWaiting || it.Status != "Waiting for review" || it.Why != "Asked dmitri." {
		t.Errorf("stale: %+v", it)
	}
}

func TestInboxAgentRun(t *testing.T) {
	running := own(41, model.LaneNeedsYou, time.Hour, model.Blocker{Kind: model.BlockChecksFailing, Text: "1 check failing.", OnYou: true})
	running.Run = &model.Run{Status: model.RunRunning, Trigger: "Rename it to retryLimit.", Activity: "Running the tests"}
	done := own(42, model.LaneNeedsYou, time.Hour, model.Blocker{Kind: model.BlockChecksFailing, Text: "1 check failing.", OnYou: true})
	done.Run = &model.Run{Status: model.RunDone, Trigger: "Fix it."}
	items := BuildInbox("me", nil, []model.Mine{running, done}, nil, inboxNow)
	r, d := find(t, items, 41), find(t, items, 42)
	if r.Band != BandWaiting || !r.Live || r.Activity != "Running the tests" || r.Why != "Your agent is working on it: rename it to retryLimit." {
		t.Errorf("running: %+v", r)
	}
	if d.Band != BandNeedsYou || d.Action != "Fix checks" {
		t.Errorf("a finished run leaves the row to its blockers: %+v", d)
	}
}

func TestLowerFirst(t *testing.T) {
	for in, want := range map[string]string{"Rename it": "rename it", "CI is red": "CI is red", "1 check failing": "1 check failing", "": ""} {
		if got := lowerFirst(in); got != want {
			t.Errorf("lowerFirst(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInboxReviewStates(t *testing.T) {
	posted := rev(1, "ana", "done", 0, 0, 0, time.Hour)
	failed := rev(2, "ben", "failed", 0, 0, 0, time.Hour)
	failed.Error = "agent exited\nstack"
	reading := rev(3, "chen", "reading", 0, 0, 0, time.Hour)
	reread := rev(4, "dmitri", "judgment", 9, 2, 2, time.Hour)
	reread.Reread = true
	items := BuildInbox("me", []Summary{posted, failed, reading, reread}, nil, nil, inboxNow)
	if it := find(t, items, 1); it.Band != BandDone {
		t.Errorf("posted band %q", it.Band)
	}
	if it := find(t, items, 2); it.Band != BandWaiting || it.Why != "agent exited" {
		t.Errorf("failed: %+v", it)
	}
	if it := find(t, items, 3); it.Band != BandWaiting || !it.Live {
		t.Errorf("reading: %+v", it)
	}
	if it := find(t, items, 4); it.Band != BandNeedsYou || it.Action != "Re-review" || it.Minutes != 5 {
		t.Errorf("reread: %+v", it)
	}
}

func TestInboxCallWhyAndItsFallback(t *testing.T) {
	q := rev(1, "ana", "judgment", 5, 2, 1, time.Hour)
	withWhy := q
	withWhy.Key, withWhy.PR.Number, withWhy.CallWhy = "o/r#2", 2, "Two questions on the migration"
	clear := rev(3, "ben", "clear", 2, 0, 0, time.Hour)
	clear.Call = model.CallApprove
	items := BuildInbox("me", []Summary{q, withWhy, clear}, nil, nil, inboxNow)
	if it := find(t, items, 1); it.Why != "One question for you, and you've answered one." {
		t.Errorf("no call why: %q", it.Why)
	}
	if it := find(t, items, 2); it.Why != "Two questions on the migration." {
		t.Errorf("call why: %q", it.Why)
	}
	if it := find(t, items, 3); it.Action != "Approve" || it.Why != "Nothing to decide." {
		t.Errorf("clear: %+v", it)
	}
}

func TestInboxChangesRequestedNamesReviewer(t *testing.T) {
	m := own(50, model.LaneNeedsYou, time.Hour, model.Blocker{Kind: model.BlockChangesRequested, Text: "x", OnYou: true})
	m.Conversation.Reviews = []model.ReviewEvent{
		{Author: "ana", State: "APPROVED", At: inboxNow.Add(-2 * time.Hour)},
		{Author: "ben", State: "CHANGES_REQUESTED", At: inboxNow.Add(-time.Hour)},
	}
	it := find(t, BuildInbox("me", nil, []model.Mine{m}, nil, inboxNow), 50)
	if it.Action != "Respond" || it.Waiter != "ben" || it.Why != "ben asked for changes." {
		t.Errorf("%+v", it)
	}
}

func TestSnoozeWakes(t *testing.T) {
	pr := model.PR{HeadSHA: "a", UpdatedAt: inboxNow}
	change := Snooze{Kind: SnoozeChange, Head: "a", Updated: inboxNow}
	if change.Awake(pr, inboxNow.Add(time.Hour)) {
		t.Error("a change snooze woke with nothing changed")
	}
	if !change.Awake(model.PR{HeadSHA: "b", UpdatedAt: inboxNow}, inboxNow) {
		t.Error("a change snooze slept through a push")
	}
	if !change.Awake(model.PR{HeadSHA: "a", UpdatedAt: inboxNow.Add(time.Minute)}, inboxNow) {
		t.Error("a change snooze slept through a comment")
	}
	// An earlier Docket's "tomorrow" snooze is over.
	if !(Snooze{Kind: "tomorrow", Head: "a", Updated: inboxNow}).Awake(pr, inboxNow) {
		t.Error("a snooze of a kind Docket no longer has is still asleep")
	}
}

func TestInboxSnoozedRowsWait(t *testing.T) {
	r := rev(1, "ana", "judgment", 5, 1, 0, time.Hour)
	m := own(2, model.LaneReady, time.Hour)
	snoozes := map[string]Snooze{
		r.Key:      {Kind: SnoozeChange, Updated: r.PR.UpdatedAt},
		m.PR.Key(): {Kind: SnoozeChange, Updated: m.PR.UpdatedAt},
	}
	items := BuildInbox("me", []Summary{r}, []model.Mine{m}, snoozes, inboxNow)
	for _, it := range items {
		if it.Band != BandWaiting || it.Status != "Snoozed" || it.Snoozed == "" {
			t.Errorf("#%d: %+v", it.PR.Number, it)
		}
	}
	// Once it changes, the review is back where it was.
	r.PR.UpdatedAt = inboxNow
	items = BuildInbox("me", []Summary{r}, nil, snoozes, inboxNow)
	if items[0].Band != BandNeedsYou || items[0].Snoozed != "" {
		t.Errorf("after the snooze: %+v", items[0])
	}
}

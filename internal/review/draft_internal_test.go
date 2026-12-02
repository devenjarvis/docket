package review

import (
	"testing"

	"github.com/devenjarvis/docket/internal/model"
)

func TestDraftHeld(t *testing.T) {
	pr := model.PR{Owner: "o", Repo: "r", Number: 1, Author: "ana", Draft: true, Why: []string{"review requested"}}
	if !draftHeld(pr, false) {
		t.Error("someone else's draft should be held")
	}
	if draftHeld(pr, true) {
		t.Error("the user's own draft is never held")
	}
	byHand := pr
	byHand.Why = []string{"review requested", "added by hand"}
	if draftHeld(byHand, false) {
		t.Error("a draft added by hand should not be held")
	}
	ready := pr
	ready.Draft = false
	if draftHeld(ready, false) {
		t.Error("a pull request marked ready is not held")
	}
}

// A sync replaces how a pull request reached the user, but keeps that the
// user added it by hand, so a draft they asked for stays theirs to read.
func TestUpsertKeepsAddedByHand(t *testing.T) {
	e := New(t.TempDir(), nil, nil, nil)
	pr := model.PR{Owner: "o", Repo: "r", Number: 1, Author: "ana", HeadSHA: "a", Why: []string{"added by hand"}}
	e.upsert(pr)
	found := []string{"review requested"}
	pr.Why, pr.Draft = found, true
	e.upsert(pr)
	r := e.reviews[pr.Key()]
	if !contains(r.PR.Why, "added by hand") || !contains(r.PR.Why, "review requested") {
		t.Errorf("why = %v", r.PR.Why)
	}
	if len(found) != 1 {
		t.Errorf("the synced list was changed: %v", found)
	}
	if heldDraft(r) {
		t.Error("a draft added by hand should not be held")
	}
}

// Someone else's draft is recorded but not queued for a read; once marked
// ready, it is.
func TestUpsertHoldsDraftUntilReady(t *testing.T) {
	e := New(t.TempDir(), nil, nil, nil)
	pr := model.PR{Owner: "o", Repo: "r", Number: 1, Author: "ana", HeadSHA: "a", Draft: true, Why: []string{"review requested"}}
	e.upsert(pr)
	if e.queued[pr.Key()] {
		t.Fatal("a held draft was queued for a read")
	}
	e.requeueWaiting()
	if e.queued[pr.Key()] {
		t.Fatal("a held draft was queued again")
	}
	pr.Draft = false
	e.upsert(pr)
	if !e.queued[pr.Key()] {
		t.Error("a draft marked ready was not queued")
	}
}

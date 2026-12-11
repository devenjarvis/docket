package review_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/review"
)

func waitRun(t *testing.T, eng *review.Engine, key string) *model.Run {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if m, ok := eng.MineOne(key); ok && m.Run != nil && m.Run.Status != model.RunRunning {
			return m.Run
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the run on %s never ended", key)
	return nil
}

// The scripted agent, handed the demo's blocked pull request, commits a fix
// that Docket pushes; the checks then run again on the new head.
func TestTheDemoAgentFixesAHandedPullRequest(t *testing.T) {
	eng, _ := start(t, func(e *review.Engine, home string) { e.Branches = demo.Checkout{Home: home} })
	if err := eng.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := eng.HandToAgent(demo.BlockedKey, "  Fix the failing test.  "); err != nil {
		t.Fatal(err)
	}
	r := waitRun(t, eng, demo.BlockedKey)
	if r.Status != model.RunDone || !r.Pushed || len(r.Commits) != 1 || r.Error != "" {
		t.Fatalf("run = %+v", r)
	}
	if r.Note != "Fix the failing test." || r.Trigger != r.Note || r.Agent != "test agent" {
		t.Errorf("note %q trigger %q agent %q", r.Note, r.Trigger, r.Agent)
	}
	if !strings.Contains(r.Summary, "currencyMeta") || !strings.Contains(r.Patch, "+var currencyMeta") {
		t.Errorf("summary %q, patch %q", r.Summary, r.Patch)
	}
	m, _ := eng.MineOne(demo.BlockedKey)
	if m.PR.HeadSHA != r.Tip || r.Tip == r.Head {
		t.Errorf("head %s, run %s → %s", m.PR.HeadSHA, r.Head, r.Tip)
	}
}

// A pull request with nothing to change ends done, with no commits.
func TestARunThatCommitsNothing(t *testing.T) {
	eng, _ := start(t, func(e *review.Engine, home string) { e.Branches = demo.Checkout{Home: home} })
	if err := eng.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := eng.HandToAgent(demo.ReadyKey, ""); err != nil {
		t.Fatal(err)
	}
	r := waitRun(t, eng, demo.ReadyKey)
	if r.Status != model.RunDone || r.Pushed || len(r.Commits) != 0 {
		t.Fatalf("run = %+v", r)
	}
}

func TestHandToAgentRefusals(t *testing.T) {
	eng, _ := start(t)
	if err := eng.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := eng.HandToAgent(demo.BlockedKey, ""); err == nil || !strings.Contains(err.Error(), "cannot work on pull requests") {
		t.Errorf("no branches: %v", err)
	}
	eng.Branches = demo.Checkout{Home: t.TempDir()}
	if err := eng.HandToAgent("acme/payments-api#4127", ""); err == nil || err.Error() != "no such pull request of yours" {
		t.Errorf("someone else's: %v", err)
	}
	if err := eng.HandToAgent(demo.BlockedKey, strings.Repeat("x", 4001)); err == nil {
		t.Error("took a note over the limit")
	}
}

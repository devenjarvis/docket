package review_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/acp/acptest"
	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/gh"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/internal/rules"
	"github.com/devenjarvis/docket/internal/tend"
	"github.com/devenjarvis/docket/specs"
)

// Two worlds drive these examples.
//
// The demo world is the demo's own pull requests and its scripted agent
// (start, startTend in the other review_test files): acme/ledger#318 and
// its plan a1..a5, acme/web-app#2230 and its merge of the base.
//
// The spec world is one pull request of the user's, acme/tools#7, on a fake
// GitHub and a fake branch checkout, tended by a scripted agent that writes
// whatever plan the test sets and whose classifier says "auto" unless a
// step's why carries holdMarker.

// holdMarker in a step's why makes the scripted classifier answer "ask".
const holdMarker = "HOLD-FOR-AUTHOR"

const (
	specOwner, specRepo, specNumber = "acme", "tools", 7
	specKey                         = "acme/tools#7"
	me                              = "me"
	reviewer                        = "sam-t"
)

// The test binary doubles as the spec world's agent when started with
// TEND_SPEC_AGENT set. init runs before the package's TestMain.
func init() {
	if os.Getenv("TEND_SPEC_AGENT") == "" {
		return
	}
	ctl := os.Getenv("TEND_SPEC_CTL")
	a := &acptest.Agent{Model: "spec small model", Reply: func(p string) string { return specAgentReply(ctl, p) }}
	_ = a.Serve(os.Stdin, os.Stdout)
	os.Exit(0)
}

var planOut = regexp.MustCompile("Write your result to `([^`]+)`")

func specAgentReply(ctl, prompt string) string {
	switch {
	case strings.Contains(prompt, tend.GatePrefix):
		if strings.Contains(prompt, holdMarker) {
			return `{"decision": "ask", "reason": "Scripted: worth a look."}`
		}
		return `{"decision": "auto", "reason": "Scripted: small and asked for."}`
	case strings.Contains(prompt, tend.PromptPrefix):
		m := planOut.FindStringSubmatch(prompt)
		if m == nil {
			return "No plan path in the prompt."
		}
		b, err := os.ReadFile(filepath.Join(ctl, "plan.json"))
		if err != nil {
			b = []byte(`{"summary": "Nothing to do.", "actions": []}`)
		}
		if err := os.WriteFile(m[1], b, 0o644); err != nil {
			return "Could not write the plan: " + err.Error()
		}
		return "The plan is written."
	}
	_ = os.WriteFile(filepath.Join(ctl, "other-prompt.txt"), []byte(prompt), 0o644)
	return "OK."
}

// fakeGitHub is GitHub for the spec world's one pull request.
type fakeGitHub struct {
	mu     sync.Mutex
	pr     model.PR
	st     model.MergeState
	checks []model.Check
	conv   model.Conversation
	n      int
	reruns []int64
}

func newFakeGitHub() *fakeGitHub {
	return &fakeGitHub{
		pr: model.PR{Owner: specOwner, Repo: specRepo, Number: specNumber, Title: "Count retries", Author: me,
			URL: "https://github.com/acme/tools/pull/7", HeadSHA: "head0", BaseSHA: "base0", BaseRef: "main", HeadRef: "me/retries",
			Additions: 10, Deletions: 2, Files: 1, UpdatedAt: time.Now().Add(-time.Hour), Why: []string{"yours"}},
		st: model.MergeState{NodeID: "PR_7", Mergeable: "MERGEABLE", MergeStateStatus: "BLOCKED", ReviewDecision: "CHANGES_REQUESTED",
			Methods: []string{"MERGE", "SQUASH"}, HeadRepo: "acme/tools"},
		checks: []model.Check{{ID: "CK_test", Name: "test", Workflow: "CI", Status: "COMPLETED", Conclusion: "SUCCESS", Required: true, RunID: 71, JobID: 91}},
	}
}

func (g *fakeGitHub) lock() func() { g.mu.Lock(); return g.mu.Unlock }

// thread adds a new review thread whose one comment is by author.
func (g *fakeGitHub) thread(id, author string) {
	defer g.lock()()
	g.n++
	g.conv.Threads = append(g.conv.Threads, model.Thread{ID: id, Path: "src/retry.go", Line: g.n,
		Comments: []model.Comment{{ID: fmt.Sprintf("C_%s_%d", id, g.n), Author: author, Body: "Please call this retryCount.", At: time.Now()}}})
	g.pr.UpdatedAt = time.Now()
}

func (g *fakeGitHub) failCheck() {
	defer g.lock()()
	g.checks[0].Conclusion = "FAILURE"
	g.pr.UpdatedAt = time.Now()
}

func (g *fakeGitHub) conflict() {
	defer g.lock()()
	g.st.Mergeable, g.st.MergeStateStatus = "CONFLICTING", "DIRTY"
	g.pr.UpdatedAt = time.Now()
}

func (g *fakeGitHub) head() string { defer g.lock()(); return g.pr.HeadSHA }

func (g *fakeGitHub) setHead(sha string) { defer g.lock()(); g.pr.HeadSHA = sha }

func (g *fakeGitHub) Viewer(context.Context) (string, error)       { return me, nil }
func (g *fakeGitHub) Assigned(context.Context) ([]model.PR, error) { return nil, nil }
func (g *fakeGitHub) PR(_ context.Context, owner, name string, n int) (model.PR, error) {
	defer g.lock()()
	if owner != specOwner || name != specRepo || n != specNumber {
		return model.PR{}, fmt.Errorf("no pull request %s/%s#%d", owner, name, n)
	}
	return g.pr, nil
}
func (g *fakeGitHub) PostReview(context.Context, model.PR, gh.ReviewInput) (string, error) {
	return "", nil
}
func (g *fakeGitHub) Mine(context.Context) ([]model.PR, error) {
	defer g.lock()()
	return []model.PR{g.pr}, nil
}
func (g *fakeGitHub) Detail(context.Context, string, string, int) (model.MergeState, []model.Check, model.Conversation, error) {
	defer g.lock()()
	b, _ := json.Marshal(g.conv)
	var conv model.Conversation
	_ = json.Unmarshal(b, &conv)
	return g.st, slices.Clone(g.checks), conv, nil
}
func (g *fakeGitHub) Reply(_ context.Context, _ model.PR, threadID, body string) (string, error) {
	defer g.lock()()
	for i := range g.conv.Threads {
		if g.conv.Threads[i].ID == threadID {
			g.n++
			id := fmt.Sprintf("C_reply_%d", g.n)
			g.conv.Threads[i].Comments = append(g.conv.Threads[i].Comments, model.Comment{ID: id, Author: me, Body: body, At: time.Now()})
			return id, nil
		}
	}
	return "", fmt.Errorf("no thread %s", threadID)
}
func (g *fakeGitHub) DeleteComment(_ context.Context, _ model.PR, commentID string) error {
	defer g.lock()()
	for i := range g.conv.Threads {
		g.conv.Threads[i].Comments = slices.DeleteFunc(g.conv.Threads[i].Comments, func(c model.Comment) bool { return c.ID == commentID })
	}
	return nil
}
func (g *fakeGitHub) Resolve(_ context.Context, _ model.PR, threadID string, resolved bool) error {
	defer g.lock()()
	for i := range g.conv.Threads {
		if g.conv.Threads[i].ID == threadID {
			g.conv.Threads[i].Resolved = resolved
		}
	}
	return nil
}
func (g *fakeGitHub) Comment(context.Context, model.PR, string) error                 { return nil }
func (g *fakeGitHub) Merge(context.Context, model.PR, string, string) error           { return nil }
func (g *fakeGitHub) AutoMerge(context.Context, model.PR, string, string, bool) error { return nil }
func (g *fakeGitHub) UpdateBranch(context.Context, model.PR) error                    { return nil }
func (g *fakeGitHub) MarkReady(context.Context, model.PR, string) error               { return nil }
func (g *fakeGitHub) RequestReview(context.Context, model.PR, []string) error         { return nil }
func (g *fakeGitHub) Rerun(_ context.Context, _ model.PR, runID int64) error {
	defer g.lock()()
	g.reruns = append(g.reruns, runID)
	return nil
}
func (g *fakeGitHub) FailedLog(context.Context, model.PR, int64) (string, error) {
	return "--- FAIL: TestRetry (0.00s)\n    retry_test.go:12: got 2 retries, want 3", nil
}

// fakeBranches is the spec world's git: commits are names, a push moves the
// fake GitHub's head, and only as a fast-forward from the head it began at.
type fakeBranches struct {
	home string
	gh   *fakeGitHub
	mu   sync.Mutex
	n    int
	// pushedMeanwhile, when set, is a commit someone else pushes to the
	// branch right after Docket checks it out.
	pushedMeanwhile string
}

func (f *fakeBranches) PrepareBranch(_ context.Context, pr model.PR, _ model.MergeState) (repo.Branch, error) {
	f.mu.Lock()
	f.n++
	dir := filepath.Join(f.home, "spec-branches", fmt.Sprint(f.n))
	other := f.pushedMeanwhile
	f.mu.Unlock()
	b := repo.Branch{Dir: dir, Work: filepath.Join(dir, "work"), Scratch: filepath.Join(dir, "scratch"), Out: filepath.Join(dir, "out"),
		Start: f.gh.head(), Remote: "https://github.com/acme/tools.git"}
	for _, d := range []string{b.Work, b.Scratch, b.Out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return repo.Branch{}, err
		}
	}
	if other != "" {
		f.gh.setHead(other)
	}
	return b, nil
}
func (f *fakeBranches) OnTop(context.Context, repo.Branch, string) bool { return true }
func (f *fakeBranches) Patch(_ context.Context, _ repo.Branch, _, to string) (string, error) {
	return "diff --git a/src/retry.go b/src/retry.go\n--- a/src/retry.go\n+++ b/src/retry.go\n@@ -3,1 +3,1 @@\n-\tn := 0 // " + to + "\n+\tretryCount := 0 // " + to + "\n", nil
}
func (f *fakeBranches) Push(_ context.Context, _ repo.Branch, _ model.PR, from, to string) error {
	defer f.gh.lock()()
	// Nothing Docket commits builds on a commit someone else pushed after
	// the checkout, so a push onto one is never a fast-forward: the branch
	// moved since Start.
	if f.gh.pr.HeadSHA != from || (f.pushedMeanwhile != "" && from == f.pushedMeanwhile) {
		return repo.ErrMoved
	}
	f.gh.pr.HeadSHA = to
	return nil
}
func (f *fakeBranches) Revert(_ context.Context, _ repo.Branch, _, sha string) (string, error) {
	return "revert-" + sha, nil
}
func (f *fakeBranches) Resolve(_ context.Context, _ repo.Branch, ref string) (string, error) {
	return ref, nil
}
func (f *fakeBranches) ReleaseBranch(context.Context, model.PR, repo.Branch) {}

// specWorld is one engine over the spec world.
type specWorld struct {
	t      *testing.T
	eng    *review.Engine
	gh     *fakeGitHub
	br     *fakeBranches
	ctl    string
	mu     sync.Mutex
	mode   string
	thread int
}

// newSpecWorld starts an engine whose one own pull request has reviewer
// threads T1 and T2. Docket has not read it yet.
func newSpecWorld(t *testing.T) *specWorld {
	t.Helper()
	home := t.TempDir()
	t.Setenv("DOCKET_HOME", home)
	w := &specWorld{t: t, gh: newFakeGitHub(), ctl: filepath.Join(home, "spec-agent"), mode: review.TendAuto}
	w.gh.thread("T1", reviewer)
	w.gh.thread("T2", reviewer)
	w.br = &fakeBranches{home: home, gh: w.gh}
	if err := os.MkdirAll(w.ctl, 0o755); err != nil {
		t.Fatal(err)
	}
	rs, err := rules.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	eng := review.New(home, w.gh, demo.Checkout{Home: home}, rs)
	self, _ := os.Executable()
	eng.Agent = func() (string, string) {
		return fmt.Sprintf("TEND_SPEC_AGENT=1 TEND_SPEC_CTL=%q %q", w.ctl, self), "spec agent"
	}
	eng.Inbox = w.gh
	eng.Branches = w.br
	eng.TendMode = func(string) string { w.mu.Lock(); defer w.mu.Unlock(); return w.mode }
	eng.Logf = func(format string, args ...any) { t.Logf(format, args...) }
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); eng.Wait() })
	eng.Start(ctx, 2, time.Hour)
	w.eng = eng
	return w
}

func (w *specWorld) setMode(mode string) { w.mu.Lock(); w.mode = mode; w.mu.Unlock() }

// plan sets the plan the scripted agent writes on its next run.
func (w *specWorld) plan(actions ...model.TendAction) error {
	b, err := json.Marshal(model.TendPlan{Summary: "What the scripted agent did.", Actions: actions})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(w.ctl, "plan.json"), b, 0o644)
}

// read is Docket reading the user's pull requests again.
func (w *specWorld) read() error { return w.eng.Sync(context.Background()) }

func (w *specWorld) mine() (model.Mine, bool) { return w.eng.MineOne(specKey) }

func (w *specWorld) runs() int {
	if m, ok := w.mine(); ok && m.Tend != nil {
		return m.Tend.Run
	}
	return 0
}

// newThread is a reviewer (or the user) commenting in a new thread; it
// returns the thread's id.
func (w *specWorld) newThread(author string) string {
	w.thread++
	id := fmt.Sprintf("T_new_%d", w.thread)
	w.gh.thread(id, author)
	return id
}

// runByHand starts a run as the user and waits for it to finish.
func (w *specWorld) runByHand() (model.Mine, error) {
	before := w.runs()
	if err := w.eng.Tend(specKey); err != nil {
		return model.Mine{}, err
	}
	return settle(w.eng, specKey, before+1)
}

// readAndSee reads the pull request again and reports whether a run started
// on its own, waiting for it to finish when one did.
func (w *specWorld) readAndSee() (bool, error) {
	before := w.runs()
	if err := w.read(); err != nil {
		return false, err
	}
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if m, ok := w.mine(); ok && m.Tend != nil && (m.Tend.Run > before) {
			_, err := settle(w.eng, specKey, before+1)
			return true, err
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false, nil
}

// autoRuns has a reviewer comment in a new thread n times, each starting a
// run on its own; last, when set, is the plan of the final one.
func (w *specWorld) autoRuns(n int, last func(thread string) []model.TendAction) error {
	for i := 0; i < n; i++ {
		id := w.newThread(reviewer)
		var acts []model.TendAction
		if i == n-1 && last != nil {
			acts = last(id)
		}
		if err := w.plan(acts...); err != nil {
			return err
		}
		started, err := w.readAndSee()
		if err != nil {
			return err
		}
		if !started {
			return fmt.Errorf("auto run %d of %d did not start", i+1, n)
		}
	}
	return w.plan()
}

// readBefore has Docket read the pull request once, then once more, so
// what it sees after this is news.
func (w *specWorld) readBefore() error {
	if err := w.read(); err != nil {
		return err
	}
	if _, ok := w.mine(); !ok {
		return fmt.Errorf("%s is not among the user's pull requests", specKey)
	}
	time.Sleep(100 * time.Millisecond)
	return w.read()
}

// readWithFirstRun is "Docket has read before and has had one run I
// started", with no step left waiting.
func (w *specWorld) readWithFirstRun() error {
	if err := w.readBefore(); err != nil {
		return err
	}
	if err := w.plan(); err != nil {
		return err
	}
	_, err := w.runByHand()
	return err
}

// settle waits until run n on key has finished.
func settle(eng *review.Engine, key string, n int) (model.Mine, error) {
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if m, ok := eng.MineOne(key); ok && m.Tend != nil && m.Tend.Run >= n {
			switch m.Tend.Status {
			case "ready":
				return m, nil
			case "failed":
				return m, fmt.Errorf("run %d failed: %s", m.Tend.Run, m.Tend.Error)
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	return model.Mine{}, fmt.Errorf("run %d on %s never finished", n, key)
}

// step finds a step of the latest run, or of an earlier one by its
// prefixed id ("1.a4").
func step(m model.Mine, id string) (model.TendAction, bool) {
	if m.Tend == nil {
		return model.TendAction{}, false
	}
	for _, list := range [][]model.TendAction{m.Tend.Actions, m.Tend.Earlier} {
		for _, a := range list {
			if a.ID == id {
				return a, true
			}
		}
	}
	return model.TendAction{}, false
}

func stepNow(eng *review.Engine, key, id string) (model.TendAction, bool) {
	m, ok := eng.MineOne(key)
	if !ok {
		return model.TendAction{}, false
	}
	return step(m, id)
}

func threadOf(m model.Mine, id string) (model.Thread, bool) {
	for _, th := range m.Conversation.Threads {
		if th.ID == id {
			return th, true
		}
	}
	return model.Thread{}, false
}

func yes(s *brine.Step, key string) bool { return s.Str(key) == "yes" }

func fixFor(id, thread string, held bool) model.TendAction {
	why := "Renames n to retryCount, as asked."
	if held {
		why += " " + holdMarker
	}
	return model.TendAction{ID: id, Kind: model.ActFix, Commit: "commit-" + id, Threads: []string{thread}, Why: why}
}

func replyOn(id, thread, stance string) model.TendAction {
	return model.TendAction{ID: id, Kind: model.ActReply, Thread: thread, Body: "Renamed to retryCount.", Stance: stance, Why: "Says what was done."}
}

func resolveOn(id, thread string) model.TendAction {
	return model.TendAction{ID: id, Kind: model.ActResolve, Thread: thread, Why: "The thread is answered."}
}

// demoRun starts the demo world in mode, runs the agent on key by hand and
// waits for it.
func demoRun(t *testing.T, mode, key string) (*review.Engine, model.Mine, error) {
	eng, _ := startTend(t, mode)
	if err := eng.Sync(context.Background()); err != nil {
		return eng, model.Mine{}, err
	}
	if err := eng.Tend(key); err != nil {
		return eng, model.Mine{}, err
	}
	m, err := settle(eng, key, 1)
	return eng, m, err
}

// TEND-016: Replies and resolves with no fix that runs alone
func TestTEND_016(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_016, "4c88", func(row *brine.RowSpec) *brine.Steps {
		var (
			w *specWorld
			a model.TendAction
		)
		return brine.NewSteps().
			Given("a plan whose only step is a {kind} on thread {thread}", func(s *brine.Step) {
				w = newSpecWorld(t)
				var act model.TendAction
				switch s.Str("kind") {
				case "resolve":
					act = resolveOn("a1", s.Str("thread"))
				case "reply with stance agrees":
					act = replyOn("a1", s.Str("thread"), "agrees")
				default:
					s.Assert(false, "a step for "+s.Str("kind"))
				}
				s.NoError(w.readBefore())
				s.NoError(w.plan(act))
			}).
			When("the gate judges the step in mode {mode}", func(s *brine.Step) {
				w.setMode(s.Str("mode"))
				m, err := w.runByHand()
				s.NoError(err)
				var ok bool
				a, ok = step(m, "a1")
				s.Assert(ok && a.Verdict != nil, "the step was judged")
			}).
			Then("the verdict is {text}", func(s *brine.Step) { s.Equal(a.Verdict.Decision, s.Str("text")) }).
			And("the reason is {text}", func(s *brine.Step) { s.Equal(a.Verdict.Reason, s.Str("text")) })
	})
}

// TEND-017: A fix for another thread does not let a resolve through
func TestTEND_017(t *testing.T) {
	var (
		w    *specWorld
		acts []model.TendAction
		a    model.TendAction
	)
	brine.Scenario(t, specs.TEND_017, "b857", brine.NewSteps().
		Given("a plan with fix {fix} for thread {thread} that goes ahead alone", func(s *brine.Step) {
			w = newSpecWorld(t)
			s.NoError(w.readBefore())
			acts = append(acts, fixFor(s.Str("fix"), s.Str("thread"), false))
		}).
		And("then a resolve on thread {thread}", func(s *brine.Step) {
			acts = append(acts, resolveOn("a1", s.Str("thread")))
			s.NoError(w.plan(acts...))
		}).
		When("the gate judges the resolve in mode {mode}", func(s *brine.Step) {
			w.setMode(s.Str("mode"))
			m, err := w.runByHand()
			s.NoError(err)
			f, _ := step(m, acts[0].ID)
			s.Assert(f.Verdict != nil && f.Verdict.Decision == model.GateAuto, fmt.Sprintf("the fix goes ahead alone: %+v", f))
			var ok bool
			a, ok = step(m, "a1")
			s.Assert(ok && a.Verdict != nil, "the resolve was judged")
		}).
		Then("the verdict is {text}", func(s *brine.Step) { s.Equal(a.Verdict.Decision, s.Str("text")) }))
}

// TEND-018: A reply about a held fix waits with it
func TestTEND_018(t *testing.T) {
	var (
		w    *specWorld
		acts []model.TendAction
		a    model.TendAction
	)
	brine.Scenario(t, specs.TEND_018, "7f42", brine.NewSteps().
		Given("a plan with fix {fix} for thread {thread} that waits for you", func(s *brine.Step) {
			w = newSpecWorld(t)
			s.NoError(w.readBefore())
			acts = append(acts, fixFor(s.Str("fix"), s.Str("thread"), true))
		}).
		And("then a reply on thread {thread} with stance {stance}", func(s *brine.Step) {
			acts = append(acts, replyOn("r1", s.Str("thread"), s.Str("stance")))
			s.NoError(w.plan(acts...))
		}).
		When("the gate judges the reply in mode {mode}", func(s *brine.Step) {
			w.setMode(s.Str("mode"))
			m, err := w.runByHand()
			s.NoError(err)
			f, _ := step(m, acts[0].ID)
			s.Assert(f.State == model.StateWaiting, fmt.Sprintf("the fix waits for you: %+v", f))
			var ok bool
			a, ok = step(m, "r1")
			s.Assert(ok && a.Verdict != nil, "the reply was judged")
		}).
		Then("the verdict is {text}", func(s *brine.Step) { s.Equal(a.Verdict.Decision, s.Str("text")) }).
		And("the reason is {text}", func(s *brine.Step) { s.Equal(a.Verdict.Reason, s.Str("text")) }))
}

// TEND-019: A fix built on a held fix waits with it
func TestTEND_019(t *testing.T) {
	var (
		w    *specWorld
		acts []model.TendAction
		m    model.Mine
	)
	brine.Scenario(t, specs.TEND_019, "cc19", brine.NewSteps().
		Given("a plan whose fix {fix} waits for you", func(s *brine.Step) {
			w = newSpecWorld(t)
			s.NoError(w.readBefore())
			acts = append(acts, fixFor(s.Str("fix"), "T1", true))
		}).
		And("then a second fix {fix}", func(s *brine.Step) {
			acts = append(acts, fixFor(s.Str("fix"), "T2", false))
			s.NoError(w.plan(acts...))
		}).
		When("the gate judges {id} in mode {mode}", func(s *brine.Step) {
			w.setMode(s.Str("mode"))
			var err error
			m, err = w.runByHand()
			s.NoError(err)
			f, _ := step(m, acts[0].ID)
			s.Assert(f.State == model.StateWaiting, fmt.Sprintf("the first fix waits for you: %+v", f))
			a, ok := step(m, s.Str("id"))
			s.Assert(ok && a.Verdict != nil, "the second fix was judged")
		}).
		Then("the verdict is {text}", func(s *brine.Step) {
			a, _ := step(m, acts[1].ID)
			s.Equal(a.Verdict.Decision, s.Str("text"))
		}).
		And("the reason is {text}", func(s *brine.Step) {
			a, _ := step(m, acts[1].ID)
			s.Equal(a.Verdict.Reason, s.Str("text"))
		}))
}

// TEND-022: A rename a reviewer asked for goes ahead; a change to how something starts up waits
func TestTEND_022(t *testing.T) {
	var (
		key, mode string
		eng       *review.Engine
		m         model.Mine
	)
	stepIs := func(s *brine.Step) {
		a, ok := step(m, s.Str("step"))
		s.Assert(ok && a.Verdict != nil, "step "+s.Str("step")+" was judged")
		if ok && a.Verdict != nil {
			s.Equal(a.Verdict.Decision, s.Str("verdict"))
			s.Equal(a.State, s.Str("state"))
		}
	}
	brine.Scenario(t, specs.TEND_022, "4f6c", brine.NewSteps().
		Given("my pull request {request} in mode {mode}", func(s *brine.Step) {
			key, mode = s.Str("request"), s.Str("mode")
		}).
		And("the agent plans fix {fix}, a rename in thread {thread}, and fix {fix2}, which makes a nil map at startup", func(s *brine.Step) {
			// The demo's scripted agent plans these; the When checks it did.
		}).
		When("I start a run and it finishes", func(s *brine.Step) {
			var err error
			eng, m, err = demoRun(t, mode, key)
			s.NoError(err)
			_ = eng
		}).
		Then("step {step} has verdict {verdict} and state {state}", stepIs).
		And("step {step} has verdict {verdict} and state {state}", stepIs).
		And("step {step} is marked as a floor {floor}", func(s *brine.Step) {
			a, ok := step(m, s.Str("step"))
			s.Assert(ok && a.Verdict != nil, "step "+s.Str("step")+" was judged")
			if ok && a.Verdict != nil {
				s.Equal(a.Verdict.Floor, s.Str("floor") == "true")
			}
		}).
		And("the reason for {step} is {reason}", func(s *brine.Step) {
			a, ok := step(m, s.Str("step"))
			s.Assert(ok && a.Verdict != nil, "step "+s.Str("step")+" was judged")
			if ok && a.Verdict != nil {
				s.Equal(a.Verdict.Reason, s.Str("reason"))
			}
		}))
}

// TEND-023: Ask mode holds every step
func TestTEND_023(t *testing.T) {
	var (
		key, mode string
		m         model.Mine
	)
	brine.Scenario(t, specs.TEND_023, "77b0", brine.NewSteps().
		Given("my pull request {request} in mode {mode}", func(s *brine.Step) { key, mode = s.Str("request"), s.Str("mode") }).
		When("I start a run and it finishes", func(s *brine.Step) {
			var err error
			_, m, err = demoRun(t, mode, key)
			s.NoError(err)
		}).
		Then("every step has state {state}", func(s *brine.Step) {
			s.Assert(len(m.Tend.Actions) > 0, "the run has steps")
			for _, a := range m.Tend.Actions {
				s.Equal(a.ID+": "+a.State, a.ID+": "+s.Str("state"))
			}
		}).
		And("step {step} has reason {reason}", func(s *brine.Step) {
			a, ok := step(m, s.Str("step"))
			s.Assert(ok && a.Verdict != nil, "step "+s.Str("step")+" was judged")
			if ok && a.Verdict != nil {
				s.Equal(a.Verdict.Reason, s.Str("reason"))
			}
		}))
}

// TEND-024: Off mode starts no run
func TestTEND_024(t *testing.T) {
	var (
		key string
		eng *review.Engine
		err error
	)
	brine.Scenario(t, specs.TEND_024, "a43c", brine.NewSteps().
		Given("my pull request {request} in mode {mode}", func(s *brine.Step) {
			key = s.Str("request")
			eng, _ = startTend(t, s.Str("mode"))
			s.NoError(eng.Sync(context.Background()))
		}).
		When("I start a run", func(s *brine.Step) { err = eng.Tend(key) }).
		Then("the run is refused with {text}", func(s *brine.Step) {
			s.Assert(err != nil, "the run is refused")
			if err != nil {
				s.Equal(err.Error(), s.Str("text"))
			}
		}))
}

// events are what TEND-026 says happens between two reads.
var events = map[string]func(w *specWorld){
	"a reviewer comments in a new thread":      func(w *specWorld) { w.newThread(reviewer) },
	"a check fails":                            func(w *specWorld) { w.gh.failCheck() },
	"the branch has conflicts":                 func(w *specWorld) { w.gh.conflict() },
	"nothing new happened":                     func(*specWorld) {},
	"I am the last to comment in a new thread": func(w *specWorld) { w.newThread(me) },
}

// readAgain is the shared "When Docket reads it again in mode" step.
func readAgain(w **specWorld, started *bool) brine.StepFunc {
	return func(s *brine.Step) {
		(*w).setMode(s.Str("mode"))
		var err error
		*started, err = (*w).readAndSee()
		s.NoError(err)
	}
}

func runStarts(started *bool, key string) brine.StepFunc {
	return func(s *brine.Step) { s.Equal(*started, yes(s, key)) }
}

// TEND-026: What starts a run on its own
func TestTEND_026(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_026, "a76b", func(row *brine.RowSpec) *brine.Steps {
		var (
			w       *specWorld
			started bool
		)
		return brine.NewSteps().
			Given("my pull request that Docket has read before and that has had one run I started", func(s *brine.Step) {
				w = newSpecWorld(t)
				s.NoError(w.readWithFirstRun())
			}).
			And("now {event}", func(s *brine.Step) {
				ev, ok := events[s.Str("event")]
				s.Assert(ok, "an event for "+s.Str("event"))
				if ok {
					ev(w)
				}
			}).
			When("Docket reads it again in mode {mode}", readAgain(&w, &started)).
			Then("a run starts on its own: {starts}", runStarts(&started, "starts"))
	})
}

// TEND-027: A pull request seen for the first time
func TestTEND_027(t *testing.T) {
	var (
		w       *specWorld
		started bool
	)
	brine.Scenario(t, specs.TEND_027, "a30b", brine.NewSteps().
		Given("my pull request that Docket reads for the first time with a reviewer comment in thread {thread}", func(s *brine.Step) {
			w = newSpecWorld(t)
			_, ok := threadOf(model.Mine{Conversation: w.gh.conv}, s.Str("thread"))
			s.Assert(ok, "the pull request has a reviewer comment in thread "+s.Str("thread"))
		}).
		When("Docket reads it", func(s *brine.Step) {
			var err error
			started, err = w.readAndSee()
			s.NoError(err)
		}).
		Then("a run starts on its own: {starts}", runStarts(&started, "starts")))
}

// TEND-028: No run of mine yet
func TestTEND_028(t *testing.T) {
	var (
		w       *specWorld
		started bool
	)
	brine.Scenario(t, specs.TEND_028, "1cb6", brine.NewSteps().
		Given("my pull request that Docket has read before and that has never had a run", func(s *brine.Step) {
			w = newSpecWorld(t)
			s.NoError(w.readBefore())
		}).
		And("now a reviewer comments in a new thread", func(s *brine.Step) { w.newThread(reviewer) }).
		When("Docket reads it again in mode {mode}", readAgain(&w, &started)).
		Then("a run starts on its own: {starts}", runStarts(&started, "starts")))
}

// TEND-029: Steps still wait
func TestTEND_029(t *testing.T) {
	var (
		w       *specWorld
		started bool
	)
	brine.Scenario(t, specs.TEND_029, "878c", brine.NewSteps().
		Given("my pull request whose last run has {count} step waiting for me", func(s *brine.Step) {
			w = newSpecWorld(t)
			s.NoError(w.readBefore())
			var acts []model.TendAction
			for i := 0; i < s.Int("count"); i++ {
				acts = append(acts, replyOn(fmt.Sprintf("a%d", i+1), "T1", "asks"))
			}
			s.NoError(w.plan(acts...))
			m, err := w.runByHand()
			s.NoError(err)
			waiting := 0
			for _, a := range m.Tend.Actions {
				if a.State == model.StateWaiting {
					waiting++
				}
			}
			s.Equal(waiting, s.Int("count"))
			s.NoError(w.plan())
		}).
		And("now a reviewer comments in a new thread", func(s *brine.Step) { w.newThread(reviewer) }).
		When("Docket reads it again in mode {mode}", readAgain(&w, &started)).
		Then("a run starts on its own: {starts}", runStarts(&started, "starts")))
}

// TEND-030: Starting a run by hand while steps wait
func TestTEND_030(t *testing.T) {
	var (
		key string
		eng *review.Engine
		err error
	)
	brine.Scenario(t, specs.TEND_030, "3b3e", brine.NewSteps().
		Given("my pull request {request} whose last run has steps {first} and {second} waiting for me", func(s *brine.Step) {
			key = s.Str("request")
			var m model.Mine
			eng, m, err = demoRun(t, review.TendAuto, key)
			s.NoError(err)
			for _, id := range []string{s.Str("first"), s.Str("second")} {
				a, _ := step(m, id)
				s.Equal(id+": "+a.State, id+": "+model.StateWaiting)
			}
		}).
		When("I start a run", func(s *brine.Step) { err = eng.Tend(key) }).
		Then("the run is refused with {text}", func(s *brine.Step) {
			s.Assert(err != nil, "the run is refused")
			if err != nil {
				s.Equal(err.Error(), s.Str("text"))
			}
		}))
}

// TEND-031: The run cap
func TestTEND_031(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_031, "fd6b", func(row *brine.RowSpec) *brine.Steps {
		var (
			w       *specWorld
			started bool
		)
		return brine.NewSteps().
			Given("my pull request that has had {runs} auto runs in a row", func(s *brine.Step) {
				w = newSpecWorld(t)
				s.NoError(w.readWithFirstRun())
				s.NoError(w.autoRuns(s.Int("runs"), nil))
			}).
			And("now a reviewer comments in a new thread", func(s *brine.Step) { w.newThread(reviewer) }).
			When("Docket reads it again in mode {mode}", readAgain(&w, &started)).
			Then("a run starts on its own: {starts}", runStarts(&started, "starts"))
	})
}

// waitingReply is a last auto run that leaves a reply waiting for the user.
func waitingReply(thread string) []model.TendAction {
	return []model.TendAction{replyOn("q1", thread, "asks")}
}

// doneFix is a last auto run that pushes a fix on its own.
func doneFix(thread string) []model.TendAction {
	return []model.TendAction{fixFor("f1", thread, false)}
}

// TEND-032: What lifts the cap
func TestTEND_032(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_032, "676c", func(row *brine.RowSpec) *brine.Steps {
		var (
			w       *specWorld
			started bool
		)
		ctx := context.Background()
		return brine.NewSteps().
			Given("my pull request that has had {runs} auto runs in a row", func(s *brine.Step) {
				w = newSpecWorld(t)
				s.NoError(w.readWithFirstRun())
				// The last auto run leaves what the act needs: a waiting
				// step to approve or send back, a carried-out step to undo,
				// or nothing waiting, so a run can start by hand.
				var last func(string) []model.TendAction
				switch row.Str("act") {
				case "approve a waiting step", "send back a waiting step":
					last = waitingReply
				case "undo a step":
					last = doneFix
				}
				s.NoError(w.autoRuns(s.Int("runs"), last))
			}).
			And("then I {act}", func(s *brine.Step) {
				switch s.Str("act") {
				case "approve a waiting step":
					s.NoError(w.eng.Decide(ctx, specKey, "q1", "approve", "", ""))
				case "send back a waiting step":
					before := w.runs()
					s.NoError(w.eng.Decide(ctx, specKey, "q1", "send-back", "", "Not like this."))
					// Sending back the last waiting step starts the next run.
					_, err := settle(w.eng, specKey, before+1)
					s.NoError(err)
				case "undo a step":
					s.NoError(w.eng.Undo(ctx, specKey, "f1"))
				case "start a run myself":
					_, err := w.runByHand()
					s.NoError(err)
				default:
					s.Assert(false, "an act for "+s.Str("act"))
				}
			}).
			And("now a reviewer comments in a new thread", func(s *brine.Step) { w.newThread(reviewer) }).
			When("Docket reads it again in mode {mode}", readAgain(&w, &started)).
			Then("a run starts on its own: {starts}", runStarts(&started, "starts"))
	})
}

// TEND-033: A comment that came in while capped counts once the cap lifts
func TestTEND_033(t *testing.T) {
	var (
		w       *specWorld
		started bool
	)
	brine.Scenario(t, specs.TEND_033, "73ab", brine.NewSteps().
		Given("my pull request that has had {runs} auto runs in a row", func(s *brine.Step) {
			w = newSpecWorld(t)
			s.NoError(w.readWithFirstRun())
			s.NoError(w.autoRuns(s.Int("runs"), waitingReply))
		}).
		And("a reviewer comments in a new thread, which starts no run", func(s *brine.Step) {
			w.newThread(reviewer)
			capped, err := w.readAndSee()
			s.NoError(err)
			s.Assert(!capped, "the comment starts no run")
		}).
		When("I approve a waiting step and Docket reads it again in mode {mode}", func(s *brine.Step) {
			s.NoError(w.eng.Decide(context.Background(), specKey, "q1", "approve", "", ""))
			readAgain(&w, &started)(s)
		}).
		Then("a run starts on its own: {starts}", runStarts(&started, "starts")))
}

// TEND-034: A pushed fix moves the branch to its commit
func TestTEND_034(t *testing.T) {
	var (
		key, mode string
		m         model.Mine
	)
	brine.Scenario(t, specs.TEND_034, "f5f8", brine.NewSteps().
		Given("my pull request {request} in mode {mode}", func(s *brine.Step) { key, mode = s.Str("request"), s.Str("mode") }).
		When("I start a run and it finishes", func(s *brine.Step) {
			var err error
			_, m, err = demoRun(t, mode, key)
			s.NoError(err)
		}).
		Then("step {step} has result {result}", func(s *brine.Step) {
			a, ok := step(m, s.Str("step"))
			s.Assert(ok, "step "+s.Str("step")+" is in the run")
			s.Equal(a.Result, s.Str("result"))
		}).
		And("the pull request's head is {head}", func(s *brine.Step) { s.Equal(m.PR.HeadSHA, s.Str("head")) }))
}

// branchStates names TEND-035's commits.
const someoneElses = "someone-elses-commit"

var branchStates = map[string]string{"the commit someone else pushed": someoneElses}

// TEND-035: A push after someone else pushed
func TestTEND_035(t *testing.T) {
	var (
		w *specWorld
		a model.TendAction
	)
	brine.Scenario(t, specs.TEND_035, "1fdb", brine.NewSteps().
		Given("a fix that goes ahead alone on a branch someone pushed to after the run began", func(s *brine.Step) {
			w = newSpecWorld(t)
			s.NoError(w.readBefore())
			s.NoError(w.plan(fixFor("a1", "T1", false)))
			w.br.pushedMeanwhile = someoneElses
		}).
		When("Docket pushes it", func(s *brine.Step) {
			m, err := w.runByHand()
			s.NoError(err)
			var ok bool
			a, ok = step(m, "a1")
			s.Assert(ok && a.Verdict != nil && a.Verdict.Decision == model.GateAuto, fmt.Sprintf("the fix goes ahead alone: %+v", a))
		}).
		Then("the step has state {state}", func(s *brine.Step) { s.Equal(a.State, s.Str("state")) }).
		And("its result is {result}", func(s *brine.Step) { s.Equal(a.Result, s.Str("result")) }).
		And("the branch on GitHub is unchanged at {commit}", func(s *brine.Step) {
			want, ok := branchStates[s.Str("commit")]
			s.Assert(ok, "a commit for "+s.Str("commit"))
			s.Equal(w.gh.head(), want)
		}))
}

// TEND-036: Approving an edited reply
func TestTEND_036(t *testing.T) {
	var (
		key, id string
		eng     *review.Engine
	)
	brine.Scenario(t, specs.TEND_036, "76e0", brine.NewSteps().
		Given("my pull request {request} whose last run has reply {reply} waiting for me", func(s *brine.Step) {
			key = s.Str("request")
			var (
				m   model.Mine
				err error
			)
			eng, m, err = demoRun(t, review.TendAuto, key)
			s.NoError(err)
			a, _ := step(m, s.Str("reply"))
			s.Equal(a.Kind+" "+a.State, model.ActReply+" "+model.StateWaiting)
		}).
		When("I approve {id} with the text {body}", func(s *brine.Step) {
			id = s.Str("id")
			s.NoError(eng.Decide(context.Background(), key, id, "approve", s.Str("body"), ""))
		}).
		Then("step {step} has state {state}", func(s *brine.Step) {
			a, _ := stepNow(eng, key, s.Str("step"))
			s.Equal(a.State, s.Str("state"))
		}).
		And("its body is {body}", func(s *brine.Step) {
			a, _ := stepNow(eng, key, id)
			s.Equal(a.Body, s.Str("body"))
		}))
}

// TEND-037: An unknown choice
func TestTEND_037(t *testing.T) {
	var (
		key, choice string
		eng         *review.Engine
		err         error
	)
	brine.Scenario(t, specs.TEND_037, "be73", brine.NewSteps().
		Given("my pull request {request} whose last run has step {step} waiting for me", func(s *brine.Step) {
			key = s.Str("request")
			var m model.Mine
			eng, m, err = demoRun(t, review.TendAuto, key)
			s.NoError(err)
			a, _ := step(m, s.Str("step"))
			s.Equal(a.State, model.StateWaiting)
		}).
		When("I answer {id} with the choice {choice}", func(s *brine.Step) {
			choice = s.Str("choice")
			err = eng.Decide(context.Background(), key, s.Str("id"), choice, "", "")
		}).
		// Brine reads `"unknown choice \"explode\""` as `unknown choice \`,
		// the word explode, and an empty string; this puts it back together.
		Then("the answer is refused with {before}explode\\{after}", func(s *brine.Step) {
			want := strings.TrimSuffix(s.Str("before"), `\`) + `"` + choice + `"` + s.Str("after")
			s.Assert(err != nil, "the answer is refused")
			if err != nil {
				s.Equal(err.Error(), want)
			}
		}))
}

// TEND-038: Sending back the last waiting step
func TestTEND_038(t *testing.T) {
	var (
		key string
		eng *review.Engine
		m   model.Mine
	)
	ctx := context.Background()
	brine.Scenario(t, specs.TEND_038, "f0ae", brine.NewSteps().
		Given("my pull request {request} whose last run has only fix {fix} waiting for me", func(s *brine.Step) {
			key = s.Str("request")
			var err error
			eng, m, err = demoRun(t, review.TendAuto, key)
			s.NoError(err)
			for _, a := range m.Tend.Actions {
				if a.State == model.StateWaiting && a.ID != s.Str("fix") {
					s.NoError(eng.Decide(ctx, key, a.ID, "approve", "", ""))
				}
			}
			a, _ := stepNow(eng, key, s.Str("fix"))
			s.Equal(a.Kind+" "+a.State, model.ActFix+" "+model.StateWaiting)
		}).
		When("I send back {id} with the note {note}", func(s *brine.Step) {
			s.NoError(eng.Decide(ctx, key, s.Str("id"), "send-back", "", s.Str("note")))
			var err error
			m, err = settle(eng, key, 2)
			s.NoError(err)
		}).
		Then("step {step} has state {state}", func(s *brine.Step) {
			a, ok := step(m, s.Str("step"))
			s.Assert(ok, "step "+s.Str("step")+" is in the log")
			s.Equal(a.State, s.Str("state"))
		}).
		And("a second run starts with the note {note}", func(s *brine.Step) {
			s.Equal(m.Tend.Run, 2)
			s.Contains(strings.Join(m.Tend.Notes, "\n"), s.Str("note"))
		}))
}

// TEND-039: Sending back a step that is not waiting
func TestTEND_039(t *testing.T) {
	var (
		key string
		eng *review.Engine
		err error
	)
	brine.Scenario(t, specs.TEND_039, "a320", brine.NewSteps().
		Given("my pull request {request} whose step {step} is {state}", func(s *brine.Step) {
			key = s.Str("request")
			var m model.Mine
			eng, m, err = demoRun(t, review.TendAuto, key)
			s.NoError(err)
			a, _ := step(m, s.Str("step"))
			s.Equal(a.State, s.Str("state"))
		}).
		When("I send back {id} with the note {note}", func(s *brine.Step) {
			err = eng.Decide(context.Background(), key, s.Str("id"), "send-back", "", s.Str("note"))
		}).
		Then("the answer is refused with {text}", func(s *brine.Step) {
			s.Assert(err != nil, "the answer is refused")
			if err != nil {
				s.Equal(err.Error(), s.Str("text"))
			}
		}))
}

// undoCase is a demo step that Docket carried out, by kind.
type undoCase struct {
	key, id string
	approve bool
}

var undoCases = map[string]undoCase{
	"fix":        {key: demo.BlockedKey, id: "a1"},
	"merge-base": {key: demo.ConflictKey, id: "a1", approve: true},
	"reply":      {key: demo.BlockedKey, id: "a2"},
	"resolve":    {key: demo.BlockedKey, id: "a3"},
}

// TEND-040: Undo by kind
func TestTEND_040(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_040, "69ce", func(row *brine.RowSpec) *brine.Steps {
		var (
			c      undoCase
			eng    *review.Engine
			before model.TendAction
			m      model.Mine
		)
		ctx := context.Background()
		effects := map[string]func(s *brine.Step){
			"the branch head is a new revert commit on top of the fix":   func(s *brine.Step) { revertOnTop(s, m, before) },
			"the branch head is a new revert commit on top of the merge": func(s *brine.Step) { revertOnTop(s, m, before) },
			"the posted reply is deleted": func(s *brine.Step) {
				th, ok := threadOf(m, before.Thread)
				s.Assert(ok, "thread "+before.Thread+" is still there")
				for _, cm := range th.Comments {
					s.Assert(cm.ID != before.Undo && cm.Body != before.Body, fmt.Sprintf("the reply is gone: %+v", cm))
				}
			},
			"the thread is open again": func(s *brine.Step) {
				th, ok := threadOf(m, before.Thread)
				s.Assert(ok && !th.Resolved, fmt.Sprintf("thread %s is open: %+v", before.Thread, th))
			},
		}
		return brine.NewSteps().
			Given("my pull request with a {kind} step that Docket carried out", func(s *brine.Step) {
				var ok bool
				c, ok = undoCases[s.Str("kind")]
				s.Assert(ok, "a carried-out step of kind "+s.Str("kind"))
				var err error
				eng, _, err = demoRun(t, review.TendAuto, c.key)
				s.NoError(err)
				if c.approve {
					s.NoError(eng.Decide(ctx, c.key, c.id, "approve", "", ""))
				}
				before, _ = stepNow(eng, c.key, c.id)
				s.Equal(before.Kind+" "+before.State, s.Str("kind")+" "+model.StateDone)
			}).
			When("I undo it", func(s *brine.Step) {
				s.NoError(eng.Undo(ctx, c.key, c.id))
				m, _ = eng.MineOne(c.key)
			}).
			Then("the step has state {state}", func(s *brine.Step) {
				a, _ := step(m, c.id)
				s.Equal(a.State, s.Str("state"))
			}).
			And("{effect}", func(s *brine.Step) {
				check, ok := effects[s.Str("effect")]
				s.Assert(ok, "a check for "+s.Str("effect"))
				if ok {
					check(s)
				}
			})
	})
}

// revertOnTop checks the branch moved past the commit to a revert of it.
// The demo names its reverts demo-revert-*.
func revertOnTop(s *brine.Step, m model.Mine, carried model.TendAction) {
	s.NotEqual(m.PR.HeadSHA, carried.Commit)
	s.Assert(strings.HasPrefix(m.PR.HeadSHA, "demo-revert"), "the head is a revert commit: "+m.PR.HeadSHA)
}

// TEND-041: Steps that cannot be undone
func TestTEND_041(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_041, "031f", func(row *brine.RowSpec) *brine.Steps {
		var (
			w   *specWorld
			err error
		)
		ctx := context.Background()
		return brine.NewSteps().
			Given("my pull request with a {kind} step in state {state}", func(s *brine.Step) {
				w = newSpecWorld(t)
				kind, state := s.Str("kind"), s.Str("state")
				var act model.TendAction
				switch kind {
				case model.ActRerun:
					w.gh.failCheck()
					act = model.TendAction{ID: "a1", Kind: model.ActRerun, Checks: []string{"CK_test"}, Why: "The runner died while setting up."}
				case model.ActUpdateBranch:
					w.gh.mu.Lock()
					w.gh.st.MergeStateStatus = "BEHIND"
					w.gh.mu.Unlock()
					act = model.TendAction{ID: "a1", Kind: model.ActUpdateBranch, Why: "The branch is behind main."}
				case model.ActFix:
					act = fixFor("a1", "T1", state == model.StateWaiting)
				}
				s.NoError(w.readBefore())
				s.NoError(w.plan(act))
				_, err = w.runByHand()
				s.NoError(err)
				if state == model.StateUndone {
					s.NoError(w.eng.Undo(ctx, specKey, "a1"))
				}
				a, _ := stepNow(w.eng, specKey, "a1")
				s.Equal(a.Kind+" "+a.State, kind+" "+state)
			}).
			When("I undo it", func(s *brine.Step) { err = w.eng.Undo(ctx, specKey, "a1") }).
			Then("the undo is refused with {message}", func(s *brine.Step) {
				s.Assert(err != nil, "the undo is refused")
				if err != nil {
					s.Equal(err.Error(), s.Str("message"))
				}
			})
	})
}

// TEND-042: A step from an earlier run can still be undone
func TestTEND_042(t *testing.T) {
	var (
		key string
		eng *review.Engine
	)
	ctx := context.Background()
	brine.Scenario(t, specs.TEND_042, "bd56", brine.NewSteps().
		Given("my pull request {request} on its second run, whose first run pushed fix {fix}", func(s *brine.Step) {
			key = s.Str("request")
			var (
				m   model.Mine
				err error
			)
			eng, m, err = demoRun(t, review.TendAuto, key)
			s.NoError(err)
			a, _ := step(m, s.Str("fix"))
			s.Equal(a.Kind+" "+a.State, model.ActFix+" "+model.StateDone)
			// Answer every waiting step; sending back the last one starts
			// the second run.
			var waiting []string
			for _, a := range m.Tend.Actions {
				if a.State == model.StateWaiting {
					waiting = append(waiting, a.ID)
				}
			}
			for i, id := range waiting {
				choice := "approve"
				if i == len(waiting)-1 {
					choice = "send-back"
				}
				s.NoError(eng.Decide(ctx, key, id, choice, "", "Not now."))
			}
			m, err = settle(eng, key, 2)
			s.NoError(err)
			s.Equal(m.Tend.Run, 2)
		}).
		When("I undo {id}", func(s *brine.Step) { s.NoError(eng.Undo(ctx, key, s.Str("id"))) }).
		Then("step {step} has state {state}", func(s *brine.Step) {
			a, ok := stepNow(eng, key, s.Str("step"))
			s.Assert(ok, "step "+s.Str("step")+" is in the log")
			s.Equal(a.State, s.Str("state"))
		}))
}

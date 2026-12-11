package review_test

// Helpers for the MINE examples. Every name here starts with "mine" so it
// stays clear of the other test files in this package.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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
	"github.com/devenjarvis/docket/specs"
)

// mineGH is an in-memory GitHub: a gh.Client and a gh.Inbox over the pull
// requests a test puts in it.
type mineGH struct {
	mu       sync.Mutex
	viewer   string
	prs      map[string]*model.PR
	state    map[string]*model.MergeState
	checks   map[string][]model.Check
	conv     map[string]*model.Conversation
	own      []string // open pull requests the viewer wrote, by key
	assigned []string // pull requests waiting on the viewer's review

	merged  map[string]string // key → method
	autos   []string          // "key method on"
	posted  []gh.ReviewInput
	readies []string
	n       int
}

func newMineGH(viewer string) *mineGH {
	return &mineGH{viewer: viewer, prs: map[string]*model.PR{}, state: map[string]*model.MergeState{},
		checks: map[string][]model.Check{}, conv: map[string]*model.Conversation{}, merged: map[string]string{}}
}

// ready is a merge state with nothing in the way.
func mineClean(methods ...string) model.MergeState {
	if len(methods) == 0 {
		methods = []string{"SQUASH", "MERGE", "REBASE"}
	}
	return model.MergeState{Mergeable: "MERGEABLE", MergeStateStatus: "CLEAN", ReviewDecision: "APPROVED",
		Methods: methods, AutoMergeAllowed: true}
}

// addOwn puts one of the viewer's open pull requests in, clean and approved.
func (g *mineGH) addOwn(key string) *model.PR {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.put(key, g.viewer)
	g.own = append(g.own, key)
	return p
}

// addAssigned puts in someone else's pull request that waits on the viewer.
func (g *mineGH) addAssigned(key, author string) *model.PR {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.put(key, author)
	p.Why = []string{"review requested"}
	g.assigned = append(g.assigned, key)
	return p
}

func (g *mineGH) put(key, author string) *model.PR {
	owner, repo, n, ok := model.ParseRef(key)
	if !ok {
		panic("bad key " + key)
	}
	p := &model.PR{Owner: owner, Repo: repo, Number: n, Title: "Change " + key, Body: "A change.",
		Author: author, URL: "https://github.com/" + owner + "/" + repo + "/pull/" + fmt.Sprint(n),
		HeadSHA: "head-" + fmt.Sprint(n), BaseSHA: "base-" + fmt.Sprint(n), BaseRef: "main", HeadRef: "topic-" + fmt.Sprint(n),
		Additions: 10, Deletions: 2, Files: 2, UpdatedAt: time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)}
	g.prs[key] = p
	st := mineClean()
	st.NodeID = "PR_" + fmt.Sprint(n)
	st.HeadRepo = owner + "/" + repo
	g.state[key] = &st
	g.checks[key] = []model.Check{{ID: "ok", Name: "build", Status: "COMPLETED", Conclusion: "SUCCESS"}}
	g.conv[key] = &model.Conversation{}
	return p
}

// edit changes a pull request under the lock.
func (g *mineGH) edit(key string, f func(p *model.PR, st *model.MergeState, c *[]model.Check, conv *model.Conversation)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	cs := g.checks[key]
	f(g.prs[key], g.state[key], &cs, g.conv[key])
	g.checks[key] = cs
	g.prs[key].UpdatedAt = g.prs[key].UpdatedAt.Add(time.Minute)
}

// close takes a pull request out of the viewer's open ones.
func (g *mineGH) close(key, state string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.prs[key].State = state
	var keep []string
	for _, k := range g.own {
		if k != key {
			keep = append(keep, k)
		}
	}
	g.own = keep
}

func (g *mineGH) Viewer(context.Context) (string, error) { return g.viewer, nil }

func (g *mineGH) list(keys []string) []model.PR {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []model.PR
	for _, k := range keys {
		out = append(out, *g.prs[k])
	}
	return out
}

func (g *mineGH) Assigned(context.Context) ([]model.PR, error) { return g.list(g.assigned), nil }
func (g *mineGH) Mine(context.Context) ([]model.PR, error)     { return g.list(g.own), nil }

func (g *mineGH) PR(_ context.Context, owner, repo string, n int) (model.PR, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.prs[model.Key(owner, repo, n)]
	if !ok {
		return model.PR{}, errors.New("not found")
	}
	return *p, nil
}

func (g *mineGH) PostReview(_ context.Context, pr model.PR, in gh.ReviewInput) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.posted = append(g.posted, in)
	return pr.URL + "#review", nil
}

func (g *mineGH) Detail(_ context.Context, owner, repo string, n int) (model.MergeState, []model.Check, model.Conversation, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	k := model.Key(owner, repo, n)
	st, ok := g.state[k]
	if !ok {
		return model.MergeState{}, nil, model.Conversation{}, errors.New("not found")
	}
	c := *g.conv[k]
	c.Reviews = append([]model.ReviewEvent(nil), c.Reviews...)
	c.Comments = append([]model.Comment(nil), c.Comments...)
	c.Threads = nil
	for _, t := range g.conv[k].Threads {
		t.Comments = append([]model.Comment(nil), t.Comments...)
		c.Threads = append(c.Threads, t)
	}
	return *st, append([]model.Check(nil), g.checks[k]...), c, nil
}

func (g *mineGH) Reply(_ context.Context, pr model.PR, threadID, body string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	c := g.conv[pr.Key()]
	for i := range c.Threads {
		if c.Threads[i].ID == threadID {
			g.n++
			id := fmt.Sprintf("reply-%d", g.n)
			c.Threads[i].Comments = append(c.Threads[i].Comments, model.Comment{ID: id, Author: g.viewer, Body: body, At: time.Now()})
			return id, nil
		}
	}
	return "", errors.New("no such thread")
}

func (g *mineGH) DeleteComment(context.Context, model.PR, string) error { return nil }

func (g *mineGH) Resolve(_ context.Context, pr model.PR, threadID string, resolved bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	c := g.conv[pr.Key()]
	for i := range c.Threads {
		if c.Threads[i].ID == threadID {
			c.Threads[i].Resolved = resolved
			return nil
		}
	}
	return errors.New("no such thread")
}

func (g *mineGH) Comment(_ context.Context, pr model.PR, body string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.n++
	c := g.conv[pr.Key()]
	c.Comments = append(c.Comments, model.Comment{ID: fmt.Sprintf("ic-%d", g.n), Author: g.viewer, Body: body, At: time.Now()})
	return nil
}

func (g *mineGH) Merge(_ context.Context, pr model.PR, method, _ string) error {
	g.mu.Lock()
	g.merged[pr.Key()] = method
	g.mu.Unlock()
	g.close(pr.Key(), "merged")
	return nil
}

func (g *mineGH) AutoMerge(_ context.Context, pr model.PR, _, method string, on bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.autos = append(g.autos, fmt.Sprintf("%s %s %v", pr.Key(), method, on))
	if on {
		g.state[pr.Key()].AutoMerge = method
	} else {
		g.state[pr.Key()].AutoMerge = ""
	}
	return nil
}

func (g *mineGH) UpdateBranch(context.Context, model.PR) error { return nil }

func (g *mineGH) MarkReady(_ context.Context, pr model.PR, _ string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.readies = append(g.readies, pr.Key())
	g.prs[pr.Key()].Draft = false
	if g.state[pr.Key()].MergeStateStatus == "DRAFT" {
		g.state[pr.Key()].MergeStateStatus = "CLEAN"
	}
	return nil
}

func (g *mineGH) RequestReview(context.Context, model.PR, []string) error { return nil }
func (g *mineGH) Rerun(context.Context, model.PR, int64) error            { return nil }

func (g *mineGH) FailedLog(context.Context, model.PR, int64) (string, error) {
	return "the log", nil
}

// mineNotes records every notification.
type mineNotes struct {
	mu   sync.Mutex
	list [][3]string // title, body, key
}

func (n *mineNotes) add(title, body, key string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.list = append(n.list, [3]string{title, body, key})
}

func (n *mineNotes) all() [][3]string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([][3]string(nil), n.list...)
}

func (n *mineNotes) reset() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.list = nil
}

// mineWorld is one engine over a mineGH.
type mineWorld struct {
	t     *testing.T
	gh    *mineGH
	eng   *review.Engine
	home  string
	notes mineNotes

	mu       sync.Mutex
	idle     bool
	notifOff map[string]bool
	repoOff  map[string]bool
}

func newMineWorld(t *testing.T, viewer string) *mineWorld {
	return &mineWorld{t: t, gh: newMineGH(viewer), notifOff: map[string]bool{}, repoOff: map[string]bool{}}
}

// start builds and starts the engine. No agent works on the user's own
// pull requests unless a test hands one over (ownWork, which is not
// sealed, turns off whatever the engine would otherwise start on its own).
func (w *mineWorld) start() {
	t := w.t
	t.Helper()
	home := t.TempDir()
	w.home = home
	t.Setenv("DOCKET_HOME", home)
	t.Setenv("DOCKET_DEMO_STEP_MS", "1")
	eng := newSeededEngine(t, home, w.gh, demo.Checkout{Home: home})
	self, _ := os.Executable()
	eng.Agent = func() (string, string) { return fmt.Sprintf("DOCKET_TEST_AGENT=1 %q", self), "test agent" }
	eng.Inbox = w.gh
	ownWork(eng, nil)
	eng.RepoOff = func(repo string) bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.repoOff[repo]
	}
	eng.Notify = w.notes.add
	eng.Notifies = func(kind string) bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return !w.notifOff[kind]
	}
	w.eng = eng
	if w.idle {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); eng.Wait() })
	eng.Start(ctx, 2, time.Hour)
	// Start looks once on its own; let that look finish, so the looks the
	// steps take are the only ones after it.
	mineWaitFor(t, "the first look", func() bool { return !eng.List().LastSync.IsZero() })
	time.Sleep(100 * time.Millisecond)
}

// mineWaitFor waits up to 20 seconds for ok, failing the test if it never
// holds.
func mineWaitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// startIdle builds the engine without starting its poller and readers, for
// examples that read nothing: every look is one a step takes.
func (w *mineWorld) startIdle() {
	w.t.Helper()
	w.idle = true
	w.start()
}

// look is one pass of Docket over the user's pull requests.
func (w *mineWorld) look() {
	w.t.Helper()
	if err := w.eng.Sync(context.Background()); err != nil {
		w.t.Fatalf("look: %v", err)
	}
}

func (w *mineWorld) listed(key string) int {
	n := 0
	for _, m := range w.eng.Mine() {
		if m.PR.Key() == key {
			n++
		}
	}
	return n
}

func mineErr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func mineList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	out := strings.Split(s, ",")
	for i := range out {
		out[i] = strings.TrimSpace(out[i])
	}
	return out
}

// setLane puts a pull request in a lane: ready has nothing in the way,
// waiting has a check still running, needs-you has a check failing. onMe is
// the first blocker on the user it must show, or "".
func (w *mineWorld) setLane(key, lane, onMe string) {
	w.t.Helper()
	ok := model.Check{ID: "ok", Name: "build", Status: "COMPLETED", Conclusion: "SUCCESS"}
	var cs []model.Check
	switch lane {
	case model.LaneReady:
		cs = []model.Check{ok}
	case model.LaneWaiting:
		cs = []model.Check{ok, {ID: "run", Name: "e2e", Status: "IN_PROGRESS"}}
	case model.LaneNeedsYou:
		cs = []model.Check{ok, {ID: "fail", Name: "test", Status: "COMPLETED", Conclusion: "FAILURE", RunID: 5, JobID: 55}}
		if onMe != "" && onMe != "1 check failing." {
			w.t.Fatalf("no setup gives the blocker %q", onMe)
		}
	default:
		w.t.Fatalf("no setup for lane %q", lane)
	}
	if lane != model.LaneNeedsYou && onMe != "" {
		w.t.Fatalf("lane %q has no blocker on the user, not %q", lane, onMe)
	}
	w.gh.edit(key, func(_ *model.PR, st *model.MergeState, c *[]model.Check, _ *model.Conversation) {
		*c = cs
		if lane == model.LaneNeedsYou {
			st.MergeStateStatus = "UNSTABLE"
		} else {
			st.MergeStateStatus = "CLEAN"
		}
	})
}

// laneOf is the lane Docket lists key in.
func (w *mineWorld) laneOf(key string) string {
	m, ok := w.eng.MineOne(key)
	if !ok {
		return ""
	}
	return m.Lane
}

// noteBodies joins the bodies of the notifications about key; "" is none.
func (w *mineWorld) noteBodies(key string) string {
	var out []string
	for _, n := range w.notes.all() {
		if n[2] == key {
			out = append(out, n[1])
		}
	}
	return strings.Join(out, " | ")
}

func (w *mineWorld) noteTitles(key string) string {
	var out []string
	for _, n := range w.notes.all() {
		if n[2] == key {
			out = append(out, n[0])
		}
	}
	return strings.Join(out, " | ")
}

// say adds something someone said on a pull request: "APPROVED review" (or
// any review state), "thread reply" (on thread t1) or "comment".
func (w *mineWorld) say(key, what, who string) {
	w.t.Helper()
	at := time.Now()
	w.gh.edit(key, func(_ *model.PR, _ *model.MergeState, _ *[]model.Check, conv *model.Conversation) {
		w.gh.n++
		id := fmt.Sprintf("said-%d", w.gh.n)
		switch {
		case strings.HasSuffix(what, " review"):
			conv.Reviews = append(conv.Reviews, model.ReviewEvent{ID: id, Author: who, State: strings.TrimSuffix(what, " review"), Body: "Review.", At: at})
		case what == "thread reply":
			for i := range conv.Threads {
				if conv.Threads[i].ID == "t1" {
					conv.Threads[i].Comments = append(conv.Threads[i].Comments, model.Comment{ID: id, Author: who, Body: "And another thing.", At: at})
					return
				}
			}
			w.t.Errorf("no thread t1 on %s", key)
		case what == "comment":
			conv.Comments = append(conv.Comments, model.Comment{ID: id, Author: who, Body: "A comment.", At: at})
		default:
			w.t.Errorf("no way to say %q", what)
		}
	})
}

// addThread opens thread t1 on key, last answered by who.
func (w *mineWorld) addThread(key, who string) {
	w.gh.edit(key, func(_ *model.PR, _ *model.MergeState, _ *[]model.Check, conv *model.Conversation) {
		conv.Threads = append(conv.Threads, model.Thread{ID: "t1", Path: "src/refunds/client.ts", Line: 13, Comments: []model.Comment{
			{ID: "t1-c1", Author: who, Body: "Rename this.", At: time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)},
		}})
	})
}

// mineSettle reads a count: a count of none after a pause, so something
// still on its way is not missed; any other count once it is reached.
func mineSettle(f func() int, want int) int {
	if want == 0 {
		time.Sleep(300 * time.Millisecond)
		return f()
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := f()
		if got == want || time.Now().After(deadline) {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func mineDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatal(err)
	}
	return d.Add(9 * time.Hour)
}

func mineKinds(m model.Mine) []string {
	var out []string
	for _, b := range m.Blockers {
		out = append(out, b.Kind)
	}
	return out
}

func mineCount(xs []string, x string) int {
	n := 0
	for _, y := range xs {
		if y == x {
			n++
		}
	}
	return n
}

// MINE-006: The list is sorted by lane, then by last update
func TestMINE_006(t *testing.T) {
	w := newMineWorld(t, "me")
	var order []string
	brine.Scenario(t, specs.MINE_006, "f577", brine.NewSteps().
		Given("my open pull requests {requests} in {text}, {text2} in {text3}, {text4} in {text5} updated {date} and {text6} in {text7} updated {date2}", func(s *brine.Step) {
			// The two without a date were updated after both with one, so
			// only the lane can put them last.
			late := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
			for _, pl := range []struct {
				key, lane string
				at        time.Time
			}{
				{s.Str("requests"), s.Str("text"), late},
				{s.Str("text2"), s.Str("text3"), late.Add(time.Hour)},
				{s.Str("text4"), s.Str("text5"), mineDate(t, s.Date("date"))},
				{s.Str("text6"), s.Str("text7"), mineDate(t, s.Date("date2"))},
			} {
				w.gh.addOwn(pl.key)
				w.setLane(pl.key, pl.lane, "")
				w.gh.mu.Lock()
				w.gh.prs[pl.key].UpdatedAt = pl.at
				w.gh.mu.Unlock()
			}
			w.startIdle()
		}).
		When("Docket looks at them and lists them", func(s *brine.Step) {
			w.look()
			for _, m := range w.eng.Mine() {
				order = append(order, m.PR.Key())
			}
		}).
		Then("they are in the order {order}", func(s *brine.Step) {
			s.Equal(strings.Join(order, ", "), strings.Join(mineList(s.Str("order")), ", "))
		}))
}

// MINE-007: A closed pull request leaves the list
func TestMINE_007(t *testing.T) {
	w := newMineWorld(t, "me")
	var key string
	brine.Scenario(t, specs.MINE_007, "a272", brine.NewSteps().
		Given("Docket has listed my open pull request {request}", func(s *brine.Step) {
			key = s.Str("request")
			w.gh.addOwn(key)
			w.startIdle()
			w.look()
			if w.listed(key) != 1 {
				t.Fatalf("%s was not listed after the first look", key)
			}
		}).
		When("the next look no longer finds it open", func(s *brine.Step) {
			w.gh.close(key, "closed")
			w.look()
		}).
		Then("{text} is listed {times} times", func(s *brine.Step) {
			s.Equal(w.listed(s.Str("text")), s.Int("times"))
		}))
}

// MINE-008: A repository turned off is left alone
func TestMINE_008(t *testing.T) {
	w := newMineWorld(t, "me")
	brine.Scenario(t, specs.MINE_008, "aaba", brine.NewSteps().
		Given("my open pull request {request} and Docket turned off for {text}", func(s *brine.Step) {
			w.gh.addOwn(s.Str("request"))
			w.repoOff[s.Str("text")] = true
			w.startIdle()
		}).
		When("Docket looks at my pull requests", func(s *brine.Step) {
			w.look()
		}).
		Then("{text} is listed {times} times", func(s *brine.Step) {
			s.Equal(w.listed(s.Str("text")), s.Int("times"))
		}))
}

// MINE-009: Merge methods
func TestMINE_009(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_009, "0af0", func(row *brine.RowSpec) *brine.Steps {
		w := newMineWorld(t, "me")
		var key string
		var err error
		return brine.NewSteps().
			Given("my pull request {request} in a repository that allows {allows}", func(s *brine.Step) {
				key = s.Str("request")
				w.gh.addOwn(key)
				methods := mineList(s.Str("allows"))
				w.gh.edit(key, func(_ *model.PR, st *model.MergeState, _ *[]model.Check, _ *model.Conversation) { st.Methods = methods })
				w.startIdle()
				w.look()
			}).
			When("I merge it with method {method}", func(s *brine.Step) {
				err = w.eng.Act(context.Background(), key, review.Action{Kind: "merge", Method: s.Str("method")})
			}).
			Then("the result is {result}", func(s *brine.Step) {
				got := mineErr(err)
				w.gh.mu.Lock()
				_, merged := w.gh.merged[key]
				w.gh.mu.Unlock()
				if err == nil && merged {
					got = "merged"
				}
				s.Equal(got, s.Str("result"))
			})
	})
}

// MINE-010: A merged pull request leaves the list
func TestMINE_010(t *testing.T) {
	w := newMineWorld(t, "devenjarvis")
	var key string
	brine.Scenario(t, specs.MINE_010, "f79d", brine.NewSteps().
		Given("my pull request {request} in a repository that allows {allows}", func(s *brine.Step) {
			key = s.Str("request")
			w.gh.addOwn(key)
			methods := mineList(s.Str("allows"))
			w.gh.edit(key, func(_ *model.PR, st *model.MergeState, _ *[]model.Check, _ *model.Conversation) { st.Methods = methods })
			w.startIdle()
			w.look()
		}).
		When("I merge it with method {method}", func(s *brine.Step) {
			if err := w.eng.Act(context.Background(), key, review.Action{Kind: "merge", Method: s.Str("method")}); err != nil {
				t.Fatalf("merge: %v", err)
			}
		}).
		Then("{text} is listed {times} times", func(s *brine.Step) {
			s.Equal(w.listed(s.Str("text")), s.Int("times"))
		}))
}

// MINE-011: Auto-merge
func TestMINE_011(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_011, "bc03", func(row *brine.RowSpec) *brine.Steps {
		w := newMineWorld(t, "me")
		var key string
		var err error
		return brine.NewSteps().
			Given("my pull request {request} in a repository that allows {allows}", func(s *brine.Step) {
				key = s.Str("request")
				w.gh.addOwn(key)
				methods := mineList(s.Str("allows"))
				w.gh.edit(key, func(_ *model.PR, st *model.MergeState, _ *[]model.Check, _ *model.Conversation) {
					st.Methods = methods
					st.AutoMergeAllowed = true
				})
				w.startIdle()
				w.look()
			}).
			When("I set auto-merge {on} with method {method}", func(s *brine.Step) {
				err = w.eng.Act(context.Background(), key, review.Action{Kind: "auto-merge", On: s.Str("on") == "on", Method: s.Str("method")})
			}).
			Then("the result is {result}", func(s *brine.Step) {
				got := mineErr(err)
				w.gh.mu.Lock()
				called := len(w.gh.autos) == 1
				w.gh.mu.Unlock()
				if err == nil && called {
					got = "done"
				}
				s.Equal(got, s.Str("result"))
			})
	})
}

// MINE-012: Own-only actions on someone else's pull request
func TestMINE_012(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_012, "cc6d", func(row *brine.RowSpec) *brine.Steps {
		w := newMineWorld(t, "devenjarvis")
		var key string
		var err error
		return brine.NewSteps().
			Given("a pull request {request} I was asked to review", func(s *brine.Step) {
				key = s.Str("request")
				w.gh.addAssigned(key, "lee-k")
				w.startIdle()
				w.look()
			}).
			When("I do {kind} on it", func(s *brine.Step) {
				err = w.eng.Act(context.Background(), key, review.Action{Kind: s.Str("kind"), Method: "SQUASH", On: true, Logins: []string{"maya"}, Run: 5})
			}).
			Then("the error is {text}", func(s *brine.Step) {
				s.Equal(mineErr(err), s.Str("text"))
			})
	})
}

// MINE-013: Marking a draft ready is read back at once
func TestMINE_013(t *testing.T) {
	w := newMineWorld(t, "devenjarvis")
	var key string
	brine.Scenario(t, specs.MINE_013, "05fc", brine.NewSteps().
		Given("my draft pull request {request} with blocker {blocker}", func(s *brine.Step) {
			key = s.Str("request")
			w.gh.addOwn(key)
			w.gh.edit(key, func(p *model.PR, st *model.MergeState, _ *[]model.Check, _ *model.Conversation) {
				p.Draft = true
				st.MergeStateStatus = "DRAFT"
			})
			w.startIdle()
			w.look()
			m, _ := w.eng.MineOne(key)
			if k := mineKinds(m); strings.Join(k, ",") != s.Str("blocker") {
				t.Fatalf("%s has blockers %v, want only %q", key, k, s.Str("blocker"))
			}
		}).
		When("I do {text} on it and GitHub marks it ready", func(s *brine.Step) {
			if err := w.eng.Act(context.Background(), key, review.Action{Kind: s.Str("text")}); err != nil {
				t.Fatalf("ready: %v", err)
			}
			w.gh.mu.Lock()
			marked := len(w.gh.readies) == 1
			w.gh.mu.Unlock()
			if !marked {
				t.Fatal("GitHub was never asked to mark it ready")
			}
		}).
		Then("its blocker kinds include {include} {times} times", func(s *brine.Step) {
			m, ok := w.eng.MineOne(key)
			s.Assert(ok, key+" is listed")
			s.Equal(mineCount(mineKinds(m), s.Str("include")), s.Int("times"))
		}))
}

// MINE-014: Actions that need text or a thread
func TestMINE_014(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_014, "39e4", func(row *brine.RowSpec) *brine.Steps {
		w := newMineWorld(t, "me")
		var key string
		var err error
		return brine.NewSteps().
			Given("my pull request {request}", func(s *brine.Step) {
				key = s.Str("request")
				w.gh.addOwn(key)
				w.addThread(key, "maya")
				w.startIdle()
				w.look()
			}).
			When("I do {kind} with thread {thread} and body {body}", func(s *brine.Step) {
				err = w.eng.Act(context.Background(), key, review.Action{Kind: s.Str("kind"), Thread: s.Str("thread"), Body: s.Str("body")})
			}).
			Then("the error is {error}", func(s *brine.Step) {
				s.Equal(mineErr(err), s.Str("error"))
			})
	})
}

// MINE-015: An unknown action is refused
func TestMINE_015(t *testing.T) {
	w := newMineWorld(t, "me")
	var key string
	var err error
	brine.Scenario(t, specs.MINE_015, "9a4d", brine.NewSteps().
		Given("my pull request {request}", func(s *brine.Step) {
			key = s.Str("request")
			w.gh.addOwn(key)
			w.startIdle()
			w.look()
		}).
		When("I do {text} on it", func(s *brine.Step) {
			err = w.eng.Act(context.Background(), key, review.Action{Kind: s.Str("text")})
		}).
		Then("the error contains {contains}", func(s *brine.Step) {
			s.Contains(mineErr(err), s.Str("contains"))
		}))
}

// MINE-016: Failed logs
func TestMINE_016(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_016, "1485", func(row *brine.RowSpec) *brine.Steps {
		w := newMineWorld(t, "me")
		var key, log string
		var err error
		return brine.NewSteps().
			Given("my pull request {request} with a check whose job is {n}", func(s *brine.Step) {
				key = s.Str("request")
				w.gh.addOwn(key)
				job := int64(s.Int("n"))
				w.gh.edit(key, func(_ *model.PR, st *model.MergeState, c *[]model.Check, _ *model.Conversation) {
					*c = []model.Check{{ID: "fail", Name: "test", Workflow: "CI", Status: "COMPLETED", Conclusion: "FAILURE", RunID: 500, JobID: job}}
					st.MergeStateStatus = "UNSTABLE"
				})
				w.startIdle()
				w.look()
			}).
			When("I ask for the log of job {job}", func(s *brine.Step) {
				log, err = w.eng.FailedLog(context.Background(), key, int64(s.Int("job")))
			}).
			Then("the result is {result}", func(s *brine.Step) {
				got := mineErr(err)
				if err == nil {
					got = log
				}
				s.Equal(got, s.Str("result"))
			})
	})
}

// MINE-017: Lane changes
func TestMINE_017(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_017, "ce6e", func(row *brine.RowSpec) *brine.Steps {
		w := newMineWorld(t, "me")
		var key string
		return brine.NewSteps().
			Given("Docket has looked at my pull request {request} in lane {before}", func(s *brine.Step) {
				key = s.Str("request")
				w.gh.addOwn(key)
				w.setLane(key, s.Str("before"), "")
				w.startIdle()
				w.look()
				if got := w.laneOf(key); got != s.Str("before") {
					t.Fatalf("%s is in lane %q, want %q", key, got, s.Str("before"))
				}
				w.notes.reset()
			}).
			When("the next look finds it in lane {after} with first blocker on me {text}", func(s *brine.Step) {
				w.setLane(key, s.Str("after"), s.Str("text"))
				w.look()
				if got := w.laneOf(key); got != s.Str("after") {
					t.Fatalf("%s is in lane %q, want %q", key, got, s.Str("after"))
				}
			}).
			Then("the notification body is {body}", func(s *brine.Step) {
				s.Equal(w.noteBodies(key), s.Str("body"))
			})
	})
}

// MINE-018: What others said
func TestMINE_018(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_018, "3c7f", func(row *brine.RowSpec) *brine.Steps {
		var w *mineWorld
		var key string
		return brine.NewSteps().
			Given("my login is {text} and Docket has looked at my pull request {request}", func(s *brine.Step) {
				w = newMineWorld(t, s.Str("text"))
				key = s.Str("request")
				w.gh.addOwn(key)
				// A thread maya is waiting on keeps it in "needs-you"
				// whatever is said next, so only what was said is news.
				w.addThread(key, "maya")
				w.startIdle()
				w.look()
				w.notes.reset()
			}).
			When("the next look finds a new {what} by {who}", func(s *brine.Step) {
				w.say(key, s.Str("what"), s.Str("who"))
				w.look()
			}).
			Then("the notification body is {body}", func(s *brine.Step) {
				s.Equal(w.noteBodies(key), s.Str("body"))
			})
	})
}

// MINE-019: Lane news and activity go in one notification, each person once
func TestMINE_019(t *testing.T) {
	var w *mineWorld
	var key string
	brine.Scenario(t, specs.MINE_019, "bb99", brine.NewSteps().
		Given("my login is {text} and Docket has looked at my pull request {request} in lane {lane}", func(s *brine.Step) {
			w = newMineWorld(t, s.Str("text"))
			key = s.Str("request")
			w.gh.addOwn(key)
			w.setLane(key, s.Str("lane"), "")
			w.startIdle()
			w.look()
			w.notes.reset()
		}).
		When("the next look finds it in lane {lane} with a new {text} by {text2} and {n} new comments by {text3}", func(s *brine.Step) {
			w.setLane(key, s.Str("lane"), "")
			w.say(key, s.Str("text"), s.Str("text2"))
			for i := 0; i < s.Int("n"); i++ {
				w.say(key, "comment", s.Str("text3"))
			}
			w.look()
		}).
		Then("the notification title is {text}", func(s *brine.Step) {
			s.Equal(w.noteTitles(key), s.Str("text"))
		}).
		And("the notification body is {text}", func(s *brine.Step) {
			s.Equal(w.noteBodies(key), s.Str("text"))
		}))
}

// MINE-020: The first look notifies nobody
func TestMINE_020(t *testing.T) {
	w := newMineWorld(t, "me")
	brine.Scenario(t, specs.MINE_020, "b935", brine.NewSteps().
		Given("my open pull requests {requests} in {text} and {text2} in {text3}", func(s *brine.Step) {
			w.gh.addOwn(s.Str("requests"))
			w.setLane(s.Str("requests"), s.Str("text"), "")
			w.gh.addOwn(s.Str("text2"))
			w.setLane(s.Str("text2"), s.Str("text3"), "")
		}).
		When("Docket looks at them for the first time", func(s *brine.Step) {
			w.startIdle()
			w.look()
		}).
		Then("{notifications} notifications are sent", func(s *brine.Step) {
			s.Equal(mineSettle(func() int { return len(w.notes.all()) }, s.Int("notifications")), s.Int("notifications"))
		}))
}

// MINE-021: My own action is not news
func TestMINE_021(t *testing.T) {
	w := newMineWorld(t, "me")
	var key string
	brine.Scenario(t, specs.MINE_021, "74ea", brine.NewSteps().
		Given("Docket has looked at my pull request {request} in lane {lane}", func(s *brine.Step) {
			key = s.Str("request")
			w.gh.addOwn(key)
			// The thread waiting on the user's reply is what puts it there.
			w.addThread(key, "maya")
			w.startIdle()
			w.look()
			if got := w.laneOf(key); got != s.Str("lane") {
				t.Fatalf("%s is in lane %q, want %q", key, got, s.Str("lane"))
			}
			w.notes.reset()
		}).
		When("I reply {reply} on its thread {thread}", func(s *brine.Step) {
			if err := w.eng.Act(context.Background(), key, review.Action{Kind: "reply", Thread: s.Str("thread"), Body: s.Str("reply")}); err != nil {
				t.Fatalf("reply: %v", err)
			}
			// The reply is in the conversation on the next look too.
			w.look()
		}).
		Then("{notifications} notifications are sent", func(s *brine.Step) {
			s.Equal(len(w.notes.all()), s.Int("notifications"))
		}).
		And("the last comment of thread {thread} is {text}", func(s *brine.Step) {
			m, _ := w.eng.MineOne(key)
			thread := s.Str("thread")
			last := ""
			for _, th := range m.Conversation.Threads {
				if th.ID == thread {
					last = th.Last().Body
				}
			}
			s.Equal(last, s.Str("text"))
		}))
}

// MINE-022: Notification kinds turned off
func TestMINE_022(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_022, "21a8", func(row *brine.RowSpec) *brine.Steps {
		w := newMineWorld(t, "me")
		var key string
		return brine.NewSteps().
			Given("notifications of kind {off} are turned off", func(s *brine.Step) {
				if off := s.Str("off"); off != "" {
					w.notifOff[off] = true
				}
			}).
			And("Docket has looked at my pull request {request} in lane {lane}", func(s *brine.Step) {
				key = s.Str("request")
				w.gh.addOwn(key)
				w.setLane(key, s.Str("lane"), "")
				w.startIdle()
				w.look()
				w.notes.reset()
			}).
			When("the next look finds it in lane {lane} with a new {text} by {text2}", func(s *brine.Step) {
				w.setLane(key, s.Str("lane"), "")
				w.say(key, s.Str("text"), s.Str("text2"))
				w.look()
			}).
			Then("the notification body is {body}", func(s *brine.Step) {
				s.Equal(w.noteBodies(key), s.Str("body"))
			})
	})
}

// --- MINE R18: handing a pull request of mine to the agent ---
//
// The hand-off world is one pull request of mine, acme/ledger#318, on the
// fake GitHub, whose branch lives in a real git repository: origin, a bare
// repository Docket checks the branch out from and pushes to (repo.Git with
// origin as its remote), and src, a working copy someone else pushes from.
// GitHub's head for the pull request is origin's branch tip, whenever it is
// asked.
//
// The agent is the test binary started with HAND_SPEC_AGENT=1. It logs every
// prompt to the control directory, and does what the control directory's
// "mode" file says: "commit" commits one change in the checkout it was
// started in, "race" does that and then has someone else push to the branch
// on origin, "hold" waits for a "release" file before answering.
//
// Docket starts the hand-off through Engine.HandToAgent(key, note string)
// error, called by name, and the run shows on the pull request's JSON (as
// Engine.MineOne gives it) under "run": its "status" (running, done or
// failed) and its "error".

const handKey = "acme/ledger#318"

func init() {
	if os.Getenv("HAND_SPEC_AGENT") != "1" {
		return
	}
	ctl := os.Getenv("HAND_SPEC_CTL")
	var a *acptest.Agent
	a = &acptest.Agent{Reply: func(prompt string) string {
		handLog(filepath.Join(ctl, "prompts.jsonl"), prompt)
		cwd, _ := os.Getwd()
		if n := len(a.Cwds); n > 0 && a.Cwds[n-1] != "" {
			cwd = a.Cwds[n-1]
		}
		mode, _ := os.ReadFile(filepath.Join(ctl, "mode"))
		switch strings.TrimSpace(string(mode)) {
		case "commit":
			return handCommit(cwd)
		case "race":
			out := handCommit(cwd)
			src, _ := os.ReadFile(filepath.Join(ctl, "src"))
			origin, _ := os.ReadFile(filepath.Join(ctl, "origin"))
			if err := handRace(string(src), string(origin)); err != nil {
				return out + " The race failed: " + err.Error()
			}
			return out
		case "hold":
			for i := 0; i < 600; i++ {
				if _, err := os.Stat(filepath.Join(ctl, "release")); err == nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			return "Done."
		}
		return "Nothing to do."
	}}
	_ = a.Serve(os.Stdin, os.Stdout)
	os.Exit(0)
}

func handLog(path, prompt string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(prompt)
	_, _ = f.Write(append(b, '\n'))
}

// handBranch is the pull request's branch name, and the agent's commits say
// handAgentMark in their message.
const (
	handBranch    = "topic-318"
	handAgentMark = "agent:"
)

// handGitCmd runs git in dir as a test author.
func handGitCmd(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Spec", "GIT_AUTHOR_EMAIL=spec@example.com",
		"GIT_COMMITTER_NAME=Spec", "GIT_COMMITTER_EMAIL=spec@example.com",
		"GIT_CONFIG_NOSYSTEM=1",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

// handCommit is the agent committing one change in the checkout at cwd (or
// its "work" directory, when cwd holds the checkout's directories).
func handCommit(cwd string) string {
	dir := cwd
	if _, err := handGitCmd(dir, "rev-parse", "--show-toplevel"); err != nil {
		dir = filepath.Join(cwd, "work")
	}
	if err := os.WriteFile(filepath.Join(dir, "retry_limit.txt"), []byte("retryLimit = 3\n"), 0o644); err != nil {
		return "Could not write the change: " + err.Error()
	}
	if _, err := handGitCmd(dir, "add", "-A"); err != nil {
		return "Could not stage the change: " + err.Error()
	}
	if _, err := handGitCmd(dir, "commit", "-q", "-m", handAgentMark+" rename the flag to retryLimit"); err != nil {
		return "Could not commit the change: " + err.Error()
	}
	return "I committed one change."
}

// handRace is someone else pushing a commit to the branch on origin.
func handRace(src, origin string) error {
	steps := [][]string{
		{"checkout", "-q", handBranch},
		{"commit", "-q", "--allow-empty", "-m", "someone else pushed"},
		{"push", "-q", origin, "HEAD:refs/heads/" + handBranch, "HEAD:refs/pull/318/head"},
	}
	for _, args := range steps {
		if _, err := handGitCmd(src, args...); err != nil {
			return err
		}
	}
	return nil
}

// handGH is the fake GitHub, with the pull request's head read from origin.
type handGH struct {
	*mineGH
	w *handWorld
}

func (g handGH) refresh() {
	head, err := handGitCmd(g.w.origin, "rev-parse", "refs/heads/"+handBranch)
	if err != nil {
		return
	}
	g.mineGH.mu.Lock()
	if p := g.mineGH.prs[handKey]; p != nil && p.HeadSHA != head {
		p.HeadSHA = head
		p.UpdatedAt = time.Now()
	}
	g.mineGH.mu.Unlock()
}

func (g handGH) PR(ctx context.Context, owner, repo string, n int) (model.PR, error) {
	g.refresh()
	return g.mineGH.PR(ctx, owner, repo, n)
}

func (g handGH) Mine(ctx context.Context) ([]model.PR, error) {
	g.refresh()
	return g.mineGH.Mine(ctx)
}

type handWorld struct {
	t           *testing.T
	gh          *mineGH
	eng         *review.Engine
	ctl         string
	src, origin string
	start       string // the branch's head before any hand-off
}

// newHandWorld lists my pull request acme/ledger#318, with its branch on
// origin, and starts the engine with the agent doing mode.
func newHandWorld(t *testing.T, key, mode string) *handWorld {
	t.Helper()
	if key != handKey {
		t.Fatalf("setup: the hand-off world's pull request is %s, not %s", handKey, key)
	}
	home := t.TempDir()
	t.Setenv("DOCKET_HOME", home)
	t.Setenv("DOCKET_DEMO_STEP_MS", "1")
	root := t.TempDir()
	w := &handWorld{t: t, gh: newMineGH("me"), ctl: filepath.Join(root, "ctl"),
		src: filepath.Join(root, "src"), origin: filepath.Join(root, "origin.git")}
	must := func(_ string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	for _, d := range []string{w.ctl, w.src} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w.setMode(mode)
	for name, v := range map[string]string{"src": w.src, "origin": w.origin} {
		if err := os.WriteFile(filepath.Join(w.ctl, name), []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// main, then the pull request's branch one commit ahead of it.
	must(handGitCmd(w.src, "init", "-q", "-b", "main"))
	if err := os.WriteFile(filepath.Join(w.src, "flags.txt"), []byte("retries = 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	must(handGitCmd(w.src, "add", "-A"))
	must(handGitCmd(w.src, "commit", "-q", "-m", "base"))
	base, err := handGitCmd(w.src, "rev-parse", "HEAD")
	must(base, err)
	must(handGitCmd(w.src, "checkout", "-q", "-b", handBranch))
	if err := os.WriteFile(filepath.Join(w.src, "flags.txt"), []byte("retries = 3\nflag = on\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	must(handGitCmd(w.src, "commit", "-q", "-am", "add the flag"))
	w.start, err = handGitCmd(w.src, "rev-parse", "HEAD")
	must(w.start, err)
	must(handGitCmd(w.src, "update-ref", "refs/pull/318/head", w.start))
	must(handGitCmd(w.src, "checkout", "-q", "main"))
	must(handGitCmd(root, "init", "-q", "--bare", w.origin))
	must(handGitCmd(w.origin, "config", "uploadpack.allowAnySHA1InWant", "true"))
	must(handGitCmd(w.src, "push", "-q", w.origin, "refs/heads/*:refs/heads/*", "refs/pull/*:refs/pull/*"))

	w.gh.addOwn(key)
	w.gh.edit(key, func(p *model.PR, _ *model.MergeState, _ *[]model.Check, _ *model.Conversation) {
		p.HeadSHA, p.HeadRef, p.BaseSHA, p.BaseRef = w.start, handBranch, base, "main"
	})

	eng := newEngine(t, home, handGH{mineGH: w.gh, w: w}, demo.Checkout{Home: home})
	self, _ := os.Executable()
	eng.Agent = func() (string, string) {
		return fmt.Sprintf("HAND_SPEC_AGENT=1 HAND_SPEC_CTL=%q %q", w.ctl, self), "test agent"
	}
	eng.Inbox = handGH{mineGH: w.gh, w: w}
	ownWork(eng, repo.Git{Home: home, Remote: func(model.PR) string { return w.origin }})
	eng.RunCode = func(string) bool { return true }
	eng.Logf = func(format string, args ...any) { t.Logf(format, args...) }
	w.eng = eng
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(w.ctl, "release"), nil, 0o644)
		cancel()
		eng.Wait()
	})
	eng.Start(ctx, 2, time.Hour)
	mineWaitFor(t, "the first look", func() bool { return !eng.List().LastSync.IsZero() })
	return w
}

func (w *handWorld) setMode(mode string) {
	if err := os.WriteFile(filepath.Join(w.ctl, "mode"), []byte(mode), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// look is one pass of Docket over my pull requests.
func (w *handWorld) look() {
	w.t.Helper()
	if err := w.eng.Sync(context.Background()); err != nil {
		w.t.Fatalf("look: %v", err)
	}
}

// hand calls Engine.HandToAgent(key, note) by name, so this file compiles
// before the method exists; until it does, the hand-off fails saying so.
func (w *handWorld) hand(key, note string) error {
	m := reflect.ValueOf(w.eng).MethodByName("HandToAgent")
	if !m.IsValid() {
		return errors.New("review.Engine has no HandToAgent method")
	}
	mt := m.Type()
	args := make([]reflect.Value, mt.NumIn())
	strs := []string{key, note}
	for i := range args {
		in := mt.In(i)
		switch {
		case in.Kind() == reflect.String && len(strs) > 0:
			args[i] = reflect.ValueOf(strs[0]).Convert(in)
			strs = strs[1:]
		case in == reflect.TypeOf((*context.Context)(nil)).Elem():
			args[i] = reflect.ValueOf(context.Background())
		default:
			args[i] = reflect.Zero(in)
		}
	}
	if len(strs) > 0 {
		return fmt.Errorf("HandToAgent takes %s, not a key and a note", mt)
	}
	outs := m.Call(args)
	if len(outs) > 0 {
		if err, ok := outs[len(outs)-1].Interface().(error); ok {
			return err
		}
	}
	return nil
}

// run is the pull request's run as its JSON says: "status" and "error"
// under "run". Both are "" when there is none.
func (w *handWorld) run() (status, errText string) {
	m, ok := w.eng.MineOne(handKey)
	if !ok {
		return "", ""
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return "", ""
	}
	var doc struct {
		Run *struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		} `json:"run"`
	}
	_ = json.Unmarshal(raw, &doc)
	if doc.Run == nil {
		return "", ""
	}
	return doc.Run.Status, doc.Run.Error
}

// waitRun waits up to a minute for the run to reach a status in want, and
// returns the status it has then.
func (w *handWorld) waitRun(want ...string) string {
	deadline := time.Now().Add(60 * time.Second)
	for {
		st, _ := w.run()
		if slices.Contains(want, st) || time.Now().After(deadline) {
			return st
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// handOff hands the pull request over and, once the hand-off is taken,
// waits for its run to end.
func (w *handWorld) handOff(key, note string) error {
	err := w.hand(key, note)
	if err == nil {
		w.waitRun("done", "failed")
	}
	return err
}

// prompts is every prompt the agent was sent, in order.
func (w *handWorld) prompts() []string {
	b, err := os.ReadFile(filepath.Join(w.ctl, "prompts.jsonl"))
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var p string
		if json.Unmarshal([]byte(line), &p) == nil {
			out = append(out, p)
		}
	}
	return out
}

// newCommits counts the commits on the branch on origin since the hand-off
// began; with agentOnly, only the agent's.
func (w *handWorld) newCommits(agentOnly bool) int {
	args := []string{"log", "--format=%s", w.start + "..refs/heads/" + handBranch}
	out, err := handGitCmd(w.origin, args...)
	if err != nil {
		return -1
	}
	n := 0
	for _, subject := range strings.Split(out, "\n") {
		if subject == "" || (agentOnly && !strings.HasPrefix(subject, handAgentMark)) {
			continue
		}
		n++
	}
	return n
}

// addThread opens an unresolved thread by a reviewer whose comment is body.
func (w *handWorld) addThread(key, body string) {
	w.gh.edit(key, func(_ *model.PR, _ *model.MergeState, _ *[]model.Check, conv *model.Conversation) {
		conv.Threads = append(conv.Threads, model.Thread{ID: "t1", Path: "flags.txt", Line: 2, Comments: []model.Comment{
			{ID: "t1-c1", Author: "sam", Body: body, At: time.Now().Add(-time.Hour)},
		}})
	})
}

func thenPromptContains(w **handWorld) func(s *brine.Step) {
	return func(s *brine.Step) {
		s.Contains(strings.Join((*w).prompts(), "\n---\n"), s.Str("text"))
	}
}

// MINE-023: A run that commits a fix
func TestMINE_023(t *testing.T) {
	var w *handWorld
	var key string
	var err error
	brine.Scenario(t, specs.MINE_023, "906f", brine.NewSteps().
		Given("my pull request {request} with an unresolved thread {thread} and an agent that commits one change", func(s *brine.Step) {
			key = s.Str("request")
			w = newHandWorld(t, key, "commit")
			w.addThread(key, s.Str("thread"))
			w.look()
		}).
		When("I hand it to the agent with the note {note}", func(s *brine.Step) {
			err = w.handOff(key, s.Str("note"))
		}).
		Then("the agent's prompt contains {text}", func(s *brine.Step) {
			s.NoError(err)
			thenPromptContains(&w)(s)
		}).
		And("the agent's prompt contains {text}", thenPromptContains(&w)).
		And("the branch has {n} new commit", func(s *brine.Step) {
			s.Equal(w.newCommits(false), s.Int("n"))
		}).
		And("the run's status is {status}", func(s *brine.Step) {
			st, _ := w.run()
			s.Equal(st, s.Str("status"))
		}))
}

// MINE-024: The branch moved while the agent worked
func TestMINE_024(t *testing.T) {
	var w *handWorld
	var key string
	var err error
	brine.Scenario(t, specs.MINE_024, "f3d7", brine.NewSteps().
		Given("my pull request {request} and an agent that commits one change while someone pushes to the branch", func(s *brine.Step) {
			key = s.Str("request")
			w = newHandWorld(t, key, "race")
			w.look()
		}).
		When("I hand it to the agent with the note {note}", func(s *brine.Step) {
			err = w.handOff(key, s.Str("note"))
		}).
		Then("the branch has {n} new commits from the agent", func(s *brine.Step) {
			s.NoError(err)
			s.Equal(w.newCommits(true), s.Int("n"))
		}).
		And("the run's status is {status}", func(s *brine.Step) {
			st, _ := w.run()
			s.Equal(st, s.Str("status"))
		}).
		And("the run's error is {error}", func(s *brine.Step) {
			_, e := w.run()
			s.Equal(e, s.Str("error"))
		}))
}

// MINE-025: One run at a time
func TestMINE_025(t *testing.T) {
	var w *handWorld
	var key string
	var first, err error
	brine.Scenario(t, specs.MINE_025, "de6b", brine.NewSteps().
		Given("my pull request {request} with a run under way", func(s *brine.Step) {
			key = s.Str("request")
			w = newHandWorld(t, key, "hold")
			w.look()
			first = w.hand(key, "Fix the failing test.")
			if first == nil {
				w.waitRun("running")
			}
		}).
		When("I hand it to the agent with the note {note}", func(s *brine.Step) {
			err = w.hand(key, s.Str("note"))
		}).
		Then("the hand-off is refused with {error}", func(s *brine.Step) {
			s.NoError(first)
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			s.Equal(msg, s.Str("error"))
		}))
}

// MINE-026: New activity starts no run
func TestMINE_026(t *testing.T) {
	var w *handWorld
	var key string
	var setup error
	var before int
	brine.Scenario(t, specs.MINE_026, "c85b", brine.NewSteps().
		Given("my pull request {request} that I have handed to the agent before, and whose run is done", func(s *brine.Step) {
			key = s.Str("request")
			w = newHandWorld(t, key, "commit")
			w.look()
			setup = w.handOff(key, "Tidy the flag.")
			if st, _ := w.run(); setup == nil && st != "done" {
				setup = fmt.Errorf("the run that was handed over ended %q, not done", st)
			}
			w.setMode("")
			before = len(w.prompts())
		}).
		When("a reviewer comments and a check fails, and Docket looks again", func(s *brine.Step) {
			w.gh.edit(key, func(_ *model.PR, st *model.MergeState, c *[]model.Check, conv *model.Conversation) {
				conv.Comments = append(conv.Comments, model.Comment{ID: "sam-1", Author: "sam", Body: "One more thing.", At: time.Now()})
				*c = append(*c, model.Check{ID: "fail", Name: "test", Status: "COMPLETED", Conclusion: "FAILURE", RunID: 5, JobID: 55})
				st.MergeStateStatus = "UNSTABLE"
			})
			w.look()
		}).
		Then("the number of runs started is {n}", func(s *brine.Step) {
			s.NoError(setup)
			// Give a run Docket might start time to reach the agent.
			time.Sleep(2 * time.Second)
			s.Equal(len(w.prompts())-before, s.Int("n"))
		}))
}

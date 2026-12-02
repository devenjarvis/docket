package review_test

// Helpers for the MINE examples. Every name here starts with "mine" so it
// stays clear of the other test files in this package.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/acp/acptest"
	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/gh"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/internal/rules"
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
	selfMode map[string]string // by repo; "" key is the default
	agentOff bool
	idle     bool
	notifOff map[string]bool
	repoOff  map[string]bool
}

func newMineWorld(t *testing.T, viewer string) *mineWorld {
	return &mineWorld{t: t, gh: newMineGH(viewer), selfMode: map[string]string{"": review.SelfOff},
		notifOff: map[string]bool{}, repoOff: map[string]bool{}}
}

func (w *mineWorld) setSelf(mode string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.selfMode[""] = mode
}

func (w *mineWorld) breakAgent(off bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.agentOff = off
}

// start builds and starts the engine. Tend is off throughout, so no run
// starts unless a test hands one off.
func (w *mineWorld) start(branches bool) {
	t := w.t
	t.Helper()
	home := t.TempDir()
	w.home = home
	t.Setenv("DOCKET_HOME", home)
	t.Setenv("DOCKET_DEMO_STEP_MS", "1")
	rs, err := rules.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	demo.Seed(home, rs)
	eng := review.New(home, w.gh, demo.Checkout{Home: home}, rs)
	self, _ := os.Executable()
	eng.Agent = func() (string, string) {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.agentOff {
			return "false", "broken agent"
		}
		return fmt.Sprintf("DOCKET_TEST_AGENT=1 %q", self), "test agent"
	}
	eng.Inbox = w.gh
	if branches {
		eng.Branches = demo.Checkout{Home: home}
		eng.TendMode = func(string) string { return review.TendAsk }
	} else {
		eng.TendMode = func(string) string { return review.TendOff }
	}
	eng.SelfMode = func(repo string) string {
		w.mu.Lock()
		defer w.mu.Unlock()
		if m, ok := w.selfMode[repo]; ok {
			return m
		}
		return w.selfMode[""]
	}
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
	waitFor(t, "the first look", func() bool { return !eng.List().LastSync.IsZero() })
	time.Sleep(100 * time.Millisecond)
}

// startIdle builds the engine without starting its poller and readers, for
// examples that read nothing: every look is one a step takes.
func (w *mineWorld) startIdle() {
	w.t.Helper()
	w.idle = true
	w.start(false)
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

func (w *mineWorld) selfFound(key string) int {
	if v, ok := w.eng.Get(key); ok && v.Self {
		return 1
	}
	return 0
}

// readySelf waits for the self-review of key to be read.
func (w *mineWorld) readySelf(key string) *review.View {
	w.t.Helper()
	return waitReady(w.t, w.eng, key)
}

// option is the id of the option with effect on decision d.
func (w *mineWorld) option(key, d, effect string) string {
	w.t.Helper()
	v, ok := w.eng.Get(key)
	if !ok || v.Brief == nil {
		w.t.Fatalf("no brief for %s", key)
	}
	for _, dec := range v.Brief.Decisions {
		if dec.ID != d {
			continue
		}
		for _, o := range dec.Options {
			if o.Effect == effect {
				return o.ID
			}
		}
		w.t.Fatalf("%s has no %s option: %+v", d, effect, dec.Options)
	}
	w.t.Fatalf("%s has no finding %s", key, d)
	return ""
}

func (w *mineWorld) answer(key, d, effect, comment string) {
	w.t.Helper()
	if err := w.eng.SetAnswer(key, d, model.Answer{Option: w.option(key, d, effect), Comment: comment}); err != nil {
		w.t.Fatalf("answer %s: %v", d, err)
	}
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

func mineYes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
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

func (w *mineWorld) setHead(key, sha string) {
	w.gh.edit(key, func(p *model.PR, _ *model.MergeState, _ *[]model.Check, _ *model.Conversation) { p.HeadSHA = sha })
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

// readAt is when key was last read; zero when it never was.
func (w *mineWorld) readAt(key string) time.Time {
	if v, ok := w.eng.Get(key); ok {
		return v.ReadAt
	}
	return time.Time{}
}

// queued says whether a read of key at head was queued after the read
// finished at before: it is queued or under way, or a new one is done.
func (w *mineWorld) queued(key, head string, before time.Time) bool {
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if v, ok := w.eng.Get(key); ok {
			switch {
			case v.Status == "queued", v.Status == "reading":
				return true
			case v.Status == "ready" && v.ReadSHA == head && !v.ReadAt.Equal(before):
				return true
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func (w *mineWorld) waitStatus(key, status string) {
	w.t.Helper()
	waitFor(w.t, key+" "+status, func() bool {
		v, ok := w.eng.Get(key)
		return ok && v.Status == status
	})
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

// MINE-010: A merged pull request leaves the list and takes its self-review with it
func TestMINE_010(t *testing.T) {
	w := newMineWorld(t, "devenjarvis")
	var key string
	brine.Scenario(t, specs.MINE_010, "1d92", brine.NewSteps().
		Given("my pull request {request} with a self-review, in a repository that allows {allows}", func(s *brine.Step) {
			key = s.Str("request")
			w.gh.addOwn(key)
			methods := mineList(s.Str("allows"))
			w.gh.edit(key, func(_ *model.PR, st *model.MergeState, _ *[]model.Check, _ *model.Conversation) { st.Methods = methods })
			w.setSelf(review.SelfAuto)
			w.start(false)
			w.look()
			w.readySelf(key)
		}).
		When("I merge it with method {method}", func(s *brine.Step) {
			if err := w.eng.Act(context.Background(), key, review.Action{Kind: "merge", Method: s.Str("method")}); err != nil {
				t.Fatalf("merge: %v", err)
			}
		}).
		Then("{text} is listed {times} times", func(s *brine.Step) {
			s.Equal(w.listed(s.Str("text")), s.Int("times"))
		}).
		And("the self-review of {text} is found {times} times", func(s *brine.Step) {
			s.Equal(w.selfFound(s.Str("text")), s.Int("times"))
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

// MINE-024: What the first look does
func TestMINE_024(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_024, "1a86", func(row *brine.RowSpec) *brine.Steps {
		w := newMineWorld(t, "devenjarvis")
		return brine.NewSteps().
			Given("self-review mode {mode} and my open pull request {request}", func(s *brine.Step) {
				w.setSelf(s.Str("mode"))
				w.gh.addOwn(s.Str("request"))
				w.start(false)
			}).
			When("Docket looks at my pull requests", func(s *brine.Step) {
				w.look()
			}).
			Then("a self-review of {text} is found {found} times", func(s *brine.Step) {
				k := s.Str("text")
				s.Equal(mineSettle(func() int { return w.selfFound(k) }, s.Int("found")), s.Int("found"))
			})
	})
}

// MINE-025: In ask mode the user starts it
func TestMINE_025(t *testing.T) {
	w := newMineWorld(t, "devenjarvis")
	var key string
	var err error
	brine.Scenario(t, specs.MINE_025, "c542", brine.NewSteps().
		Given("self-review mode {mode} and my open pull request {request} after a look", func(s *brine.Step) {
			w.setSelf(s.Str("mode"))
			key = s.Str("request")
			w.gh.addOwn(key)
			w.start(false)
			w.look()
		}).
		When("I ask for its self-review", func(s *brine.Step) {
			err = w.eng.SelfReview(key)
		}).
		Then("a self-review of {text} is found {time} time", func(s *brine.Step) {
			s.NoError(err)
			k := s.Str("text")
			s.Equal(mineSettle(func() int { return w.selfFound(k) }, s.Int("time")), s.Int("time"))
		}).
		And("a new read is queued {queued}", func(s *brine.Step) {
			p, _ := w.gh.PR(context.Background(), "acme", "payments-api", 4140)
			s.Equal(mineYes(w.queued(key, p.HeadSHA, time.Time{})), s.Str("queued"))
		}))
}

// MINE-026: Turning it off removes the self-review on the next look
func TestMINE_026(t *testing.T) {
	w := newMineWorld(t, "devenjarvis")
	brine.Scenario(t, specs.MINE_026, "3c61", brine.NewSteps().
		Given("self-review mode {mode} and a self-review of my pull request {request}", func(s *brine.Step) {
			w.setSelf(s.Str("mode"))
			w.gh.addOwn(s.Str("request"))
			w.start(false)
			w.look()
			w.readySelf(s.Str("request"))
		}).
		When("the mode becomes {becomes} and Docket looks again", func(s *brine.Step) {
			w.setSelf(s.Str("becomes"))
			w.look()
		}).
		Then("a self-review of {text} is found {times} times", func(s *brine.Step) {
			s.Equal(w.selfFound(s.Str("text")), s.Int("times"))
		}))
}

// MINE-027: Asking for a self-review it cannot start
func TestMINE_027(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_027, "3562", func(row *brine.RowSpec) *brine.Steps {
		w := newMineWorld(t, "devenjarvis")
		var err error
		return brine.NewSteps().
			Given("{setup}", func(s *brine.Step) {
				switch setup := s.Str("setup"); setup {
				case "self-review mode off":
					w.setSelf(review.SelfOff)
					w.gh.addOwn("acme/payments-api#4140")
				case "no own pull request acme/payments-api#4140 listed":
					w.setSelf(review.SelfAuto)
				default:
					t.Fatalf("no setup for %q", setup)
				}
				w.start(false)
				w.look()
			}).
			When("I ask for the self-review of {text}", func(s *brine.Step) {
				err = w.eng.SelfReview(s.Str("text"))
			}).
			Then("the error is {error}", func(s *brine.Step) {
				s.Equal(mineErr(err), s.Str("error"))
			})
	})
}

// MINE-028: A new head is read again in auto mode
func TestMINE_028(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_028, "3c71", func(row *brine.RowSpec) *brine.Steps {
		w := newMineWorld(t, "devenjarvis")
		var key, head string
		var before time.Time
		return brine.NewSteps().
			Given("self-review mode {mode} and a self-review of {text} read at head {head}, now with status {status} and last seen at head {known}", func(s *brine.Step) {
				w.setSelf(s.Str("mode"))
				key = s.Str("text")
				w.gh.addOwn(key)
				w.setHead(key, s.Str("head"))
				w.start(false)
				w.look()
				if v := w.readySelf(key); v.ReadSHA != s.Str("head") {
					t.Fatalf("read at %q, want %q", v.ReadSHA, s.Str("head"))
				}
				switch s.Str("status") {
				case "ready":
					if s.Str("known") != s.Str("head") {
						t.Fatalf("a ready self-review last seen at %q is not read at %q", s.Str("known"), s.Str("head"))
					}
				case "failed":
					// The read of the head last seen fails.
					w.breakAgent(true)
					w.setHead(key, s.Str("known"))
					w.look()
					w.waitStatus(key, "failed")
					w.breakAgent(false)
				default:
					t.Fatalf("no setup for status %q", s.Str("status"))
				}
			}).
			When("the next look finds head {head}", func(s *brine.Step) {
				head = s.Str("head")
				before = w.readAt(key)
				w.setHead(key, head)
				w.look()
			}).
			Then("a new read is queued {queued}", func(s *brine.Step) {
				s.Equal(mineYes(w.queued(key, head, before)), s.Str("queued"))
			})
	})
}

// MINE-029: A self-review is not listed as a review
func TestMINE_029(t *testing.T) {
	w := newMineWorld(t, "devenjarvis")
	var reviews []review.Summary
	brine.Scenario(t, specs.MINE_029, "a88e", brine.NewSteps().
		Given("self-review mode {mode} and a self-review of my pull request {request}", func(s *brine.Step) {
			w.setSelf(s.Str("mode"))
			w.gh.addOwn(s.Str("request"))
			w.start(false)
			w.look()
			w.readySelf(s.Str("request"))
		}).
		When("the review queue is listed", func(s *brine.Step) {
			reviews = w.eng.List().Reviews
		}).
		Then("{text} is in it {times} times", func(s *brine.Step) {
			key := s.Str("text")
			n := 0
			for _, r := range reviews {
				if r.Key == key {
					n++
				}
			}
			s.Equal(n, s.Int("times"))
		}))
}

// MINE-030: Pasting my own pull request starts a self-review
func TestMINE_030(t *testing.T) {
	var w *mineWorld
	var key string
	var err error
	brine.Scenario(t, specs.MINE_030, "ed7e", brine.NewSteps().
		Given("my login is {text} and self-review mode {mode}", func(s *brine.Step) {
			w = newMineWorld(t, s.Str("text"))
			w.setSelf(s.Str("mode"))
			// Docket is running and has looked once, so it knows the login.
			w.start(false)
			w.look()
		}).
		When("I add {add}, which I wrote", func(s *brine.Step) {
			// Opened since that look, so Docket has not listed it yet.
			w.gh.addOwn(s.Str("add"))
			key, err = w.eng.Add(context.Background(), s.Str("add"))
			if err != nil {
				t.Fatalf("add: %v", err)
			}
		}).
		Then("the key returned is {text}", func(s *brine.Step) {
			s.Equal(key, s.Str("text"))
		}).
		And("the review of {text} is a self-review {selfreview}", func(s *brine.Step) {
			v, ok := w.eng.Get(s.Str("text"))
			s.Equal(mineYes(ok && v.Self), s.Str("selfreview"))
		}))
}

// mineSelfReady starts a world with a ready self-review of key, in auto mode,
// read by the demo agent: acme/payments-api#4140 reads with two findings and
// no risk. (The demo's #4127 is rated high risk with a way to lower it, so it
// would also get a risk finding; mineSelfStaged gives a set of findings
// exactly.)
func mineSelfReady(t *testing.T, key string, branches bool) *mineWorld {
	t.Helper()
	w := newMineWorld(t, "devenjarvis")
	w.setSelf(review.SelfAuto)
	w.gh.addOwn(key)
	w.start(branches)
	w.look()
	w.readySelf(key)
	return w
}

// mineSelfStaged starts a world with a ready self-review of key whose brief
// has exactly the findings ids, each offering Fix first, Note for reviewers
// and Fine as is, and no risk. It is read through the staged agent of the
// risk examples; the world it returns has no poller of its own to drive.
func mineSelfStaged(t *testing.T, key string, ids ...string) *mineWorld {
	t.Helper()
	rw := newMineRiskWorld(t, false)
	rw.gh.addOwn(key)
	rw.setHead(key, "h1")
	var decs []model.Decision
	for i, id := range ids {
		decs = append(decs, mineFinding(t, id, 5+5*i, []string{"a", "b", "c"}))
	}
	rw.stage(key, "h1", mineBrief(decs...))
	if v := rw.read(key, "h1"); !v.Self {
		t.Fatalf("%s is not a self-review", key)
	}
	return &mineWorld{t: t, gh: rw.gh, eng: rw.eng, home: rw.prep.home}
}

func mineFindings(t *testing.T, w *mineWorld, key string, want []string) {
	t.Helper()
	v, _ := w.eng.Get(key)
	var ids []string
	for _, d := range v.Brief.Decisions {
		ids = append(ids, d.ID)
	}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("the self-review has findings %v, want %v", ids, want)
	}
}

func mineWarnings(d *review.Draft) []string {
	var out []string
	for _, r := range d.Warnings {
		out = append(out, r.Text)
	}
	return out
}

// MINE-031: The answers decide what wraps up
func TestMINE_031(t *testing.T) {
	const key = "acme/payments-api#4127"
	var w *mineWorld
	var d *review.Draft
	brine.Scenario(t, specs.MINE_031, "3727", brine.NewSteps().
		Given("a ready self-review with findings {findings}, {text} and {text2}", func(s *brine.Step) {
			w = mineSelfStaged(t, key, s.Str("findings"), s.Str("text"), s.Str("text2"))
			mineFindings(t, w, key, []string{s.Str("findings"), s.Str("text"), s.Str("text2")})
		}).
		When("I answer {answer} Fix first, {first} Note for reviewers with {text} and {text2} Fine as is", func(s *brine.Step) {
			w.answer(key, s.Str("answer"), model.Blocking, "")
			w.answer(key, s.Str("first"), model.Ask, s.Str("text"))
			w.answer(key, s.Str("text2"), model.Accept, "")
			var err error
			if d, err = w.eng.Compose(key, true); err != nil {
				t.Fatalf("compose: %v", err)
			}
		}).
		Then("the draft's event is {text}", func(s *brine.Step) {
			s.Equal(d.Event, s.Str("text"))
		}).
		And("the draft has {comment} comment, for finding {finding}, labelled {labelled}", func(s *brine.Step) {
			s.Equal(len(d.Comments), s.Int("comment"))
			var found []string
			for _, c := range d.Comments {
				found = append(found, c.Decision+" "+c.Label)
			}
			s.Equal(strings.Join(found, ", "), s.Str("finding")+" "+s.Str("labelled"))
		}).
		And("the draft has {locks} locks", func(s *brine.Step) {
			s.Equal(len(d.Locks), s.Int("locks"))
		}).
		And("the draft includes the receipt {receipt}", func(s *brine.Step) {
			s.Equal(mineYes(d.IncludeReceipt || d.ReceiptMarkdown != ""), s.Str("receipt"))
		}).
		And("the queue row counts {fix} fix and {note} note", func(s *brine.Step) {
			v, _ := w.eng.Get(key)
			s.Equal(v.Summary.Fixes, s.Int("fix"))
			s.Equal(v.Summary.Notes, s.Int("note"))
		}))
}

// MINE-032: Unsettled findings and fixes not handed off are warnings
func TestMINE_032(t *testing.T) {
	const key = "acme/payments-api#4127"
	var w *mineWorld
	var d *review.Draft
	brine.Scenario(t, specs.MINE_032, "c7ab", brine.NewSteps().
		Given("a ready self-review with findings {findings}, {text} and {text2}", func(s *brine.Step) {
			w = mineSelfStaged(t, key, s.Str("findings"), s.Str("text"), s.Str("text2"))
			mineFindings(t, w, key, []string{s.Str("findings"), s.Str("text"), s.Str("text2")})
		}).
		When("I answer only {only} Fix first", func(s *brine.Step) {
			w.answer(key, s.Str("only"), model.Blocking, "")
			var err error
			if d, err = w.eng.Compose(key, true); err != nil {
				t.Fatalf("compose: %v", err)
			}
		}).
		Then("the draft warnings are {are}", func(s *brine.Step) {
			s.Equal(strings.Join(mineWarnings(d), "; "), s.Str("are"))
		}))
}

// MINE-033: A push since the read is a warning
func TestMINE_033(t *testing.T) {
	const key = "acme/payments-api#4140"
	w := newMineWorld(t, "devenjarvis")
	var d *review.Draft
	brine.Scenario(t, specs.MINE_033, "e35b", brine.NewSteps().
		Given("a ready self-review read at head {head} whose pull request is now at head {head2}", func(s *brine.Step) {
			// In ask mode the new head is not read again on its own.
			w.setSelf(review.SelfAsk)
			w.gh.addOwn(key)
			w.setHead(key, s.Str("head"))
			w.start(false)
			w.look()
			if err := w.eng.SelfReview(key); err != nil {
				t.Fatalf("self-review: %v", err)
			}
			if v := w.readySelf(key); v.ReadSHA != s.Str("head") {
				t.Fatalf("read at %q, want %q", v.ReadSHA, s.Str("head"))
			}
			w.setHead(key, s.Str("head2"))
			w.look()
		}).
		When("its draft is composed", func(s *brine.Step) {
			var err error
			if d, err = w.eng.Compose(key, true); err != nil {
				t.Fatalf("compose: %v", err)
			}
		}).
		Then("the draft warnings include {include}", func(s *brine.Step) {
			s.Equal(mineCount(mineWarnings(d), s.Str("include")), 1)
		}))
}

// MINE-034: Verdicts on a self-review
func TestMINE_034(t *testing.T) {
	const key = "acme/payments-api#4140"
	brine.ScenarioRows(t, specs.MINE_034, "1a08", func(row *brine.RowSpec) *brine.Steps {
		var w *mineWorld
		var err error
		return brine.NewSteps().
			Given("a ready self-review with {text} answered Note for reviewers", func(s *brine.Step) {
				w = mineSelfReady(t, key, false)
				w.answer(key, s.Str("text"), model.Ask, "")
			}).
			When("I post it with event {event}", func(s *brine.Step) {
				d, cerr := w.eng.Compose(key, true)
				if cerr != nil {
					t.Fatalf("compose: %v", cerr)
				}
				_, err = w.eng.Post(context.Background(), key, review.PostInput{Event: s.Str("event"), Body: d.Body, Comments: d.Comments})
			}).
			Then("the result is {result}", func(s *brine.Step) {
				got := mineErr(err)
				if err == nil {
					got = "posted"
				}
				s.Equal(got, s.Str("result"))
			})
	})
}

// MINE-035: The note posts as written
func TestMINE_035(t *testing.T) {
	const key = "acme/payments-api#4140"
	var w *mineWorld
	var posted gh.ReviewInput
	var text string
	brine.Scenario(t, specs.MINE_035, "558f", brine.NewSteps().
		Given("a ready self-review with {text} answered Note for reviewers with {text2}", func(s *brine.Step) {
			w = mineSelfReady(t, key, false)
			w.answer(key, s.Str("text"), model.Ask, s.Str("text2"))
		}).
		When("I post it with event {event} and the receipt asked for", func(s *brine.Step) {
			d, err := w.eng.Compose(key, true)
			if err != nil {
				t.Fatalf("compose: %v", err)
			}
			if _, err := w.eng.Post(context.Background(), key, review.PostInput{Event: s.Str("event"), Body: d.Body, Comments: d.Comments, Receipt: true}); err != nil {
				t.Fatalf("post: %v", err)
			}
			w.gh.mu.Lock()
			defer w.gh.mu.Unlock()
			if len(w.gh.posted) != 1 {
				t.Fatalf("%d reviews posted, want 1", len(w.gh.posted))
			}
			posted = w.gh.posted[0]
			parts := []string{posted.Body}
			for _, c := range posted.Comments {
				parts = append(parts, c.Body)
			}
			text = strings.Join(parts, "\n")
		}).
		Then("the posted review's event is {text}", func(s *brine.Step) {
			s.Equal(posted.Event, s.Str("text"))
		}).
		And("its text contains {contains}", func(s *brine.Step) {
			s.Contains(text, s.Str("contains"))
		}).
		And("its text contains {contains} {times} times", func(s *brine.Step) {
			s.Equal(strings.Count(text, s.Str("contains")), s.Int("times"))
		}).
		And("its text contains {contains} {times} times", func(s *brine.Step) {
			s.Equal(strings.Count(text, s.Str("contains")), s.Int("times"))
		}))
}

// MINE-036: Handing two fixes to the agent
func TestMINE_036(t *testing.T) {
	const key = "acme/payments-api#4140"
	var w *mineWorld
	var run *model.Tend
	brine.Scenario(t, specs.MINE_036, "dede", brine.NewSteps().
		Given("a ready self-review with {text} and {text2} answered Fix first", func(s *brine.Step) {
			w = mineSelfReady(t, key, true)
			w.answer(key, s.Str("text"), model.Blocking, "")
			w.answer(key, s.Str("text2"), model.Blocking, "")
		}).
		When("I hand the fixes to {text}", func(s *brine.Step) {
			if err := w.eng.HandOff(key, s.Str("text")); err != nil {
				t.Fatalf("hand off: %v", err)
			}
			waitFor(t, "a run on "+key, func() bool {
				m, ok := w.eng.MineOne(key)
				return ok && m.Tend != nil
			})
			m, _ := w.eng.MineOne(key)
			run = m.Tend
		}).
		Then("the run's trigger is {text}", func(s *brine.Step) {
			s.Equal(run.Trigger, s.Str("text"))
		}).
		And("the run's tasks are {are}", func(s *brine.Step) {
			var ids []string
			for _, task := range run.Tasks {
				ids = append(ids, task.ID)
			}
			s.Equal(strings.Join(ids, ", "), strings.Join(mineList(s.Str("are")), ", "))
		}))
}

// MINE-037: Handing the fixes to myself
func TestMINE_037(t *testing.T) {
	const key = "acme/payments-api#4140"
	var w *mineWorld
	brine.Scenario(t, specs.MINE_037, "aba6", brine.NewSteps().
		Given("a ready self-review with {text} answered Fix first", func(s *brine.Step) {
			w = mineSelfReady(t, key, true)
			w.answer(key, s.Str("text"), model.Blocking, "")
		}).
		When("I hand the fixes to {text}", func(s *brine.Step) {
			if err := w.eng.HandOff(key, s.Str("text")); err != nil {
				t.Fatalf("hand off: %v", err)
			}
		}).
		Then("the self-review's fixes are handed by {text} for {text2}", func(s *brine.Step) {
			v, _ := w.eng.Get(key)
			by, for_ := "", ""
			if v.Handed != nil {
				by, for_ = v.Handed.By, strings.Join(v.Handed.Decisions, ", ")
			}
			s.Equal(by, s.Str("text"))
			s.Equal(for_, s.Str("text2"))
		}).
		And("{runs} runs are started", func(s *brine.Step) {
			runs := func() int {
				if m, ok := w.eng.MineOne(key); ok && m.Tend != nil {
					return 1
				}
				return 0
			}
			s.Equal(mineSettle(runs, s.Int("runs")), s.Int("runs"))
		}))
}

// MINE-038: Hand-offs that cannot happen
func TestMINE_038(t *testing.T) {
	const key = "acme/payments-api#4140"
	brine.ScenarioRows(t, specs.MINE_038, "d989", func(row *brine.RowSpec) *brine.Steps {
		var w *mineWorld
		var err error
		return brine.NewSteps().
			Given("{setup}", func(s *brine.Step) {
				switch setup := s.Str("setup"); setup {
				case "a ready self-review with d1 answered Fix first":
					w = mineSelfReady(t, key, true)
					w.answer(key, "d1", model.Blocking, "")
				case "a ready self-review with d1 answered Fine as is":
					w = mineSelfReady(t, key, true)
					w.answer(key, "d1", model.Accept, "")
				case "a self-review with no read yet":
					// The agent cannot start, so the self-review is never read.
					w = newMineWorld(t, "devenjarvis")
					w.setSelf(review.SelfAuto)
					w.breakAgent(true)
					w.gh.addOwn(key)
					w.start(true)
					w.look()
					waitFor(t, "a self-review of "+key, func() bool { return w.selfFound(key) == 1 })
				default:
					t.Fatalf("no setup for %q", setup)
				}
			}).
			When("I hand the fixes to {by}", func(s *brine.Step) {
				err = w.eng.HandOff(key, s.Str("by"))
			}).
			Then("the error is {error}", func(s *brine.Step) {
				s.Equal(mineErr(err), s.Str("error"))
			})
	})
}

// mineRow builds the inbox row of one own pull request with a self-review.
func mineRow(t *testing.T, m model.Mine, self review.Summary) review.Item {
	t.Helper()
	key := m.PR.Key()
	self.Key, self.PR, self.Self = key, m.PR, true
	items := review.BuildInbox("devenjarvis", nil, []model.Mine{m}, map[string]review.Summary{key: self}, nil, time.Now())
	for _, it := range items {
		if it.Key == key {
			return it
		}
	}
	t.Fatalf("%s has no row in %+v", key, items)
	return review.Item{}
}

// mineOwn is an own pull request whose only blocker is kind ("none" for no
// blocker), with failing checks failing.
func mineOwn(t *testing.T, kind string, failing int) model.Mine {
	t.Helper()
	pr := model.PR{Owner: "acme", Repo: "payments-api", Number: 4140, Title: "Retry refunds", Author: "devenjarvis",
		HeadSHA: "abc", BaseRef: "main", HeadRef: "retry", UpdatedAt: time.Now().Add(-time.Hour), Additions: 40, Deletions: 3, Files: 3}
	st := model.MergeState{Mergeable: "MERGEABLE", MergeStateStatus: "CLEAN", ReviewDecision: "APPROVED", Methods: []string{"SQUASH"}}
	cs := []model.Check{{ID: "ok", Name: "build", Status: "COMPLETED", Conclusion: "SUCCESS"}}
	for i := 0; i < failing; i++ {
		cs = append(cs, model.Check{ID: fmt.Sprintf("f%d", i), Name: "test", Status: "COMPLETED", Conclusion: "FAILURE"})
	}
	switch kind {
	case model.BlockDraft:
		pr.Draft = true
		st.MergeStateStatus = "DRAFT"
	case model.BlockReviewRequired:
		st.ReviewDecision = "REVIEW_REQUIRED"
		st.MergeStateStatus = "BLOCKED"
	case model.BlockChecksFailing:
		st.MergeStateStatus = "UNSTABLE"
	case "none":
	default:
		t.Fatalf("no setup for blocker %q", kind)
	}
	bs := model.Blockers("devenjarvis", pr.Draft, st, cs, model.Conversation{})
	want := kind
	if kind == "none" {
		want = ""
	}
	if got := strings.Join(mineKinds(model.Mine{Blockers: bs}), ","); got != want {
		t.Fatalf("setup has blockers %q, want only %q", got, want)
	}
	return model.Mine{PR: pr, State: st, Checks: cs, Blockers: bs, Lane: model.LaneOf(bs), FetchedAt: time.Now()}
}

// MINE-039: Self-review rows
func TestMINE_039(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_039, "de5e", func(row *brine.RowSpec) *brine.Steps {
		var m model.Mine
		var self review.Summary
		var it review.Item
		return brine.NewSteps().
			Given("my pull request whose only blocker is {blocker}, with {failing} failing checks, and a ready self-review with {findings} findings of which {answered} are answered, {fixes} to fix and {notes} to note", func(s *brine.Step) {
				m = mineOwn(t, s.Str("blocker"), s.Int("failing"))
				self = review.Summary{Status: "ready", Decisions: s.Int("findings"), Answered: s.Int("answered"), Fixes: s.Int("fixes"), Notes: s.Int("notes")}
			}).
			When("the inbox is built", func(s *brine.Step) {
				it = mineRow(t, m, self)
			}).
			Then("the row's band is {band}", func(s *brine.Step) {
				s.Equal(it.Band, s.Str("band"))
			}).
			And("the row's action is {action}", func(s *brine.Step) {
				s.Equal(it.Action, s.Str("action"))
			}).
			And("the row's reason is {why}", func(s *brine.Step) {
				s.Equal(it.Why, s.Str("why"))
			})
	})
}

// MINE-040: A draft being self-reviewed waits instead of offering Mark ready
func TestMINE_040(t *testing.T) {
	var m model.Mine
	var self review.Summary
	var it review.Item
	brine.Scenario(t, specs.MINE_040, "1128", brine.NewSteps().
		Given("my draft pull request whose only blocker is {text} and a self-review with status {status}", func(s *brine.Step) {
			m = mineOwn(t, s.Str("text"), 0)
			self = review.Summary{Status: s.Str("status")}
		}).
		When("the inbox is built", func(s *brine.Step) {
			it = mineRow(t, m, self)
		}).
		Then("the row's band is {text}", func(s *brine.Step) {
			s.Equal(it.Band, s.Str("text"))
		}).
		And("the row's status is {text}", func(s *brine.Step) {
			s.Equal(it.Status, s.Str("text"))
		}).
		And("the row's reason is {text}", func(s *brine.Step) {
			s.Equal(it.Why, s.Str("text"))
		}))
}

// --- MINE-041: a reading agent that writes the brief the test staged ---

const mineStaged = "mine-staged-brief.json"

// The test binary, started with MINE_TEST_AGENT=1, is a reading agent that
// copies the brief staged beside the workspace to the out/brief.json path
// the reading prompt names.
func init() {
	if os.Getenv("MINE_TEST_AGENT") != "1" {
		return
	}
	a := &acptest.Agent{Reply: mineAgentReply}
	_ = a.Serve(os.Stdin, os.Stdout)
	os.Exit(0)
}

var mineOutRe = regexp.MustCompile("`([^`]*brief\\.json)`")

func mineAgentReply(prompt string) string {
	m := mineOutRe.FindStringSubmatch(prompt)
	if m == nil {
		return "ok"
	}
	out := m[1]
	b, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(out)), mineStaged))
	if err != nil {
		return "no staged brief: " + err.Error()
	}
	_ = os.MkdirAll(filepath.Dir(out), 0o755)
	_ = os.WriteFile(out, b, 0o644)
	return "done"
}

type mineStage struct {
	brief *model.Brief
	patch string
}

// mineStagePrep is the checkout: the staged diff for each head, with the
// staged brief left beside the workspace for the agent.
type mineStagePrep struct {
	home   string
	mu     sync.Mutex
	stages map[string]mineStage // key@head
}

func (p *mineStagePrep) Prepare(_ context.Context, pr model.PR) (repo.Workspace, string, error) {
	id := pr.Key() + "@" + pr.HeadSHA
	p.mu.Lock()
	st, ok := p.stages[id]
	p.mu.Unlock()
	if !ok {
		return repo.Workspace{}, "", fmt.Errorf("no brief staged for %s", id)
	}
	ws := repo.Layout(p.home, pr)
	for _, d := range []string{ws.Dir, ws.Head, ws.Base, ws.Scratch, ws.Out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return repo.Workspace{}, "", err
		}
	}
	raw, _ := json.Marshal(st.brief)
	if err := os.WriteFile(filepath.Join(filepath.Dir(ws.Out), mineStaged), raw, 0o644); err != nil {
		return repo.Workspace{}, "", err
	}
	return ws, st.patch, nil
}

func (p *mineStagePrep) Release(context.Context, model.PR, repo.Workspace) {}

const minePatch = "diff --git a/src/a.go b/src/a.go\nnew file mode 100644\nindex 0000000..2222222\n--- /dev/null\n+++ b/src/a.go\n@@ -0,0 +1,20 @@\n" +
	"+line 1\n+line 2\n+line 3\n+line 4\n+line 5\n+line 6\n+line 7\n+line 8\n+line 9\n+line 10\n" +
	"+line 11\n+line 12\n+line 13\n+line 14\n+line 15\n+line 16\n+line 17\n+line 18\n+line 19\n+line 20\n"

// mineEffects gives each option id its effect: a fixes first, b is a note
// for reviewers, c is fine as is.
var mineEffects = map[string]string{"a": model.Blocking, "b": model.Ask, "c": model.Accept}

// mineFinding is a finding offering the options named.
func mineFinding(t *testing.T, id string, line int, options []string) model.Decision {
	t.Helper()
	d := model.Decision{ID: id, Section: "s1", Title: "Finding " + id + " holds.", Headline: "Finding " + id,
		Detail: "The code does something worth a look.", Question: "What do you do about it?",
		Anchor:   model.Anchor{Path: "src/a.go", Line: line},
		Hot:      []model.FileRange{{Path: "src/a.go", Ranges: [][2]int{{line, line}}}},
		Evidence: []model.Evidence{{Kind: "read", Title: "Read the code"}}}
	for _, o := range options {
		eff, ok := mineEffects[o]
		if !ok {
			t.Fatalf("no effect for option %q", o)
		}
		c := ""
		if eff != model.Accept {
			c = "About " + id + "."
		}
		d.Options = append(d.Options, model.Option{ID: o, Label: "Option " + o, Detail: "Do " + o + ".", Effect: eff, Comment: c})
	}
	return d
}

func mineBrief(decs ...model.Decision) *model.Brief {
	return &model.Brief{
		Summary:   "The change.",
		Claims:    []model.Claim{{ID: "c1", Text: "It does what it says.", Status: model.Proved, Evidence: "Ran the tests."}},
		Sections:  []model.Section{{ID: "s1", Title: "The change", Kind: model.Judgment, Why: "It changes behaviour.", Minutes: 1, Files: []model.FileRange{{Path: "src/a.go"}}}},
		Decisions: decs,
		RuleHits:  []model.RuleHit{},
		Uncovered: []string{},
		Work:      []model.WorkItem{{Did: "Ran the tests", Result: "pass"}},
	}
}

// stageRead sets the brief the agent writes for key at head, checking first
// that Docket would accept it.
func (p *mineStagePrep) stageRead(t *testing.T, key, head string, b *model.Brief) {
	t.Helper()
	cp := *b
	if probs := brief.Validate(&cp, diff.Parse(minePatch), map[string]bool{}); len(probs) > 0 {
		t.Fatalf("setup: the staged brief for %s@%s would be refused: %q", key, head, probs)
	}
	p.mu.Lock()
	p.stages[key+"@"+head] = mineStage{brief: b, patch: minePatch}
	p.mu.Unlock()
}

// MINE-041: Answers carry over after a push
func TestMINE_041(t *testing.T) {
	const key = "acme/api#41"
	home := t.TempDir()
	t.Setenv("DOCKET_HOME", home)
	rs, err := rules.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	fake := newMineGH("me")
	prep := &mineStagePrep{home: home, stages: map[string]mineStage{}}
	eng := review.New(home, fake, prep, rs)
	self, _ := os.Executable()
	eng.Agent = func() (string, string) { return fmt.Sprintf("MINE_TEST_AGENT=1 %q", self), "test agent" }
	eng.Inbox = fake
	eng.TendMode = func(string) string { return review.TendOff }
	eng.SelfMode = func(string) string { return review.SelfAuto }
	eng.RunCode = func(string) bool { return false }
	look := func() {
		t.Helper()
		if err := eng.Sync(context.Background()); err != nil {
			t.Fatalf("look: %v", err)
		}
	}
	readAt := func(head string) *review.View {
		t.Helper()
		var v *review.View
		waitFor(t, "a read of "+key+" at "+head, func() bool {
			got, ok := eng.Get(key)
			if ok && got.Status == "failed" {
				t.Fatalf("%s failed: %s", key, got.Error)
			}
			v = got
			return ok && got.Status == "ready" && got.ReadSHA == head
		})
		return v
	}
	var v *review.View
	brine.Scenario(t, specs.MINE_041, "96f5", brine.NewSteps().
		Given("a self-review with {text} answered {answered} and {text2} answered {answered2}", func(s *brine.Step) {
			fake.addOwn(key)
			fake.edit(key, func(p *model.PR, _ *model.MergeState, _ *[]model.Check, _ *model.Conversation) { p.HeadSHA = "h1" })
			all := []string{"a", "b", "c"}
			prep.stageRead(t, key, "h1", mineBrief(mineFinding(t, s.Str("text"), 5, all), mineFinding(t, s.Str("text2"), 10, all)))
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(func() { cancel(); eng.Wait() })
			eng.Start(ctx, 2, time.Hour)
			look()
			if v := readAt("h1"); !v.Self {
				t.Fatalf("%s is not a self-review", key)
			}
			for _, a := range [][2]string{{s.Str("text"), s.Str("answered")}, {s.Str("text2"), s.Str("answered2")}} {
				if err := eng.SetAnswer(key, a[0], model.Answer{Option: a[1]}); err != nil {
					t.Fatalf("answer %s: %v", a[0], err)
				}
			}
		}).
		When("the next read has {has} with options {options} and {text} with options {options2}", func(s *brine.Step) {
			prep.stageRead(t, key, "h2", mineBrief(
				mineFinding(t, s.Str("has"), 5, mineList(s.Str("options"))),
				mineFinding(t, s.Str("text"), 10, mineList(s.Str("options2")))))
			fake.edit(key, func(p *model.PR, _ *model.MergeState, _ *[]model.Check, _ *model.Conversation) { p.HeadSHA = "h2" })
			look()
			v = readAt("h2")
		}).
		Then("{text} is answered {answered}", func(s *brine.Step) {
			s.Equal(v.Answers[s.Str("text")].Option, s.Str("answered"))
		}).
		And("{text} has {answers} answers", func(s *brine.Step) {
			n := 0
			if _, ok := v.Answers[s.Str("text")]; ok {
				n = 1
			}
			s.Equal(n, s.Int("answers"))
		}))
}

// --- MINE R18: risk findings. The staged agent of MINE-041, logging every
// prompt it gets so a test can count them. ---

func init() {
	if os.Getenv("MINE_RISK_AGENT") != "1" {
		return
	}
	logPath := os.Getenv("MINE_RISK_LOG")
	a := &acptest.Agent{Reply: func(prompt string) string {
		if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			b, _ := json.Marshal(prompt)
			_, _ = f.Write(append(b, '\n'))
			_ = f.Close()
		}
		return mineAgentReply(prompt)
	}}
	_ = a.Serve(os.Stdin, os.Stdout)
	os.Exit(0)
}

// mineRiskWorld is one engine whose reads write the briefs a test stages.
type mineRiskWorld struct {
	t    *testing.T
	gh   *mineGH
	prep *mineStagePrep
	eng  *review.Engine
	log  string
}

// newMineRiskWorld starts an engine that self-reviews every new head. With
// branches, the agent can work on the user's branches when handed fixes.
func newMineRiskWorld(t *testing.T, branches bool) *mineRiskWorld {
	t.Helper()
	home := t.TempDir()
	t.Setenv("DOCKET_HOME", home)
	t.Setenv("DOCKET_DEMO_STEP_MS", "1")
	rs, err := rules.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	w := &mineRiskWorld{t: t, gh: newMineGH("me"), prep: &mineStagePrep{home: home, stages: map[string]mineStage{}},
		log: filepath.Join(t.TempDir(), "prompts.jsonl")}
	eng := review.New(home, w.gh, w.prep, rs)
	self, _ := os.Executable()
	eng.Agent = func() (string, string) {
		return fmt.Sprintf("MINE_RISK_AGENT=1 MINE_RISK_LOG=%q %q", w.log, self), "test agent"
	}
	eng.Inbox = w.gh
	eng.SelfMode = func(string) string { return review.SelfAuto }
	eng.RunCode = func(string) bool { return false }
	if branches {
		demo.Seed(home, rs)
		eng.Branches = demo.Checkout{Home: home}
		eng.TendMode = func(string) string { return review.TendAsk }
	} else {
		eng.TendMode = func(string) string { return review.TendOff }
	}
	w.eng = eng
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); eng.Wait() })
	eng.Start(ctx, 2, time.Hour)
	return w
}

// riskProblems are the problems Docket would find with b's risk.
func mineRiskProblems(t *testing.T, b *model.Brief) []string {
	t.Helper()
	raw, _ := json.Marshal(b)
	var cp model.Brief
	if err := json.Unmarshal(raw, &cp); err != nil {
		t.Fatal(err)
	}
	return brief.CheckRisk(&cp, diff.Parse(minePatch), nil)
}

// stage sets the brief the agent writes for key at head, checking first that
// both the brief and its risk would be accepted.
func (w *mineRiskWorld) stage(key, head string, b *model.Brief) {
	w.t.Helper()
	if probs := mineRiskProblems(w.t, b); len(probs) > 0 {
		w.t.Fatalf("setup: the staged risk for %s@%s would be refused: %q", key, head, probs)
	}
	w.prep.stageRead(w.t, key, head, b)
}

func (w *mineRiskWorld) setHead(key, head string) {
	w.gh.edit(key, func(p *model.PR, _ *model.MergeState, _ *[]model.Check, _ *model.Conversation) { p.HeadSHA = head })
}

// read looks once and waits for key to be read at head.
func (w *mineRiskWorld) read(key, head string) *review.View {
	t := w.t
	t.Helper()
	if err := w.eng.Sync(context.Background()); err != nil {
		t.Fatalf("look: %v", err)
	}
	var v *review.View
	waitFor(t, "a read of "+key+" at "+head, func() bool {
		got, ok := w.eng.Get(key)
		if ok && got.Status == "failed" {
			t.Fatalf("%s failed: %s", key, got.Error)
		}
		v = got
		return ok && got.Status == "ready" && got.ReadSHA == head
	})
	return v
}

// prompts counts the prompts the agent got.
func (w *mineRiskWorld) prompts() int {
	b, err := os.ReadFile(w.log)
	if err != nil {
		return 0
	}
	return strings.Count(string(b), "\n")
}

// answer answers finding d of key with its option of the given effect. The
// finding is a risk finding Docket adds, so the step that answers it asserts
// it is there.
func (w *mineRiskWorld) answer(s *brine.Step, key, d, effect string) {
	w.t.Helper()
	v, _ := w.eng.Get(key)
	dec, ok := mineDecision(v, d)
	s.Assert(ok, key+" has finding "+d+" to answer")
	if !ok {
		return
	}
	for _, o := range dec.Options {
		if o.Effect == effect {
			if err := w.eng.SetAnswer(key, d, model.Answer{Option: o.ID}); err != nil {
				w.t.Fatalf("answer %s: %v", d, err)
			}
			return
		}
	}
	s.Assert(false, d+" offers a "+effect+" option")
}

// mineRisk is the full risk with reversibility at level and the given ways;
// nil for "not scored".
func mineRisk(level string, ways ...model.Way) *model.Risk {
	if level == model.NotScored {
		return nil
	}
	r := riskFull()
	r.Reversibility.Level = level
	r.Ways = ways
	return r
}

// mineWay is a way to lower the risk that brings axis to level.
func mineWay(change, axis, level string) model.Way {
	return model.Way{Change: change, Axis: axis, Level: level}
}

// mineDecision finds decision id in v's brief.
func mineDecision(v *review.View, id string) (model.Decision, bool) {
	if v == nil || v.Brief == nil {
		return model.Decision{}, false
	}
	for _, d := range v.Brief.Decisions {
		if d.ID == id {
			return d, true
		}
	}
	return model.Decision{}, false
}

// mineAnswerNames names each option effect the way the spec does.
var mineAnswerNames = map[string]string{model.Blocking: "Fix first", model.Ask: "Note for reviewers", model.Accept: "Fine as is"}

// mineComment is the comment of d's option named name ("Fix first", ...),
// or a marker when d offers none.
func mineComment(d model.Decision, name string) string {
	for _, o := range d.Options {
		if mineAnswerNames[o.Effect] == name {
			return o.Comment
		}
	}
	return "<no " + name + " option>"
}

// MINE-042: Which reads get risk findings
func TestMINE_042(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_042, "612f", func(row *brine.RowSpec) *brine.Steps {
		const key = "acme/api#42"
		var w *mineRiskWorld
		var v *review.View
		return brine.NewSteps().
			Given("a {whose} pull request whose brief has {finding} finding, overall risk {risk} and {ways} ways to lower it, each bringing reversibility to {text}", func(s *brine.Step) {
				w = newMineRiskWorld(t, false)
				switch whose := s.Str("whose"); whose {
				case "my own":
					w.gh.addOwn(key)
				case "someone's":
					w.gh.addAssigned(key, "ben")
				default:
					t.Fatalf("no setup for %q", whose)
				}
				w.setHead(key, "h1")
				var ways []model.Way
				for i := 0; i < s.Int("ways"); i++ {
					ways = append(ways, mineWay(fmt.Sprintf("Change %d.", i+1), model.Reversibility, s.Str("text")))
				}
				var decs []model.Decision
				for i := 0; i < s.Int("finding"); i++ {
					decs = append(decs, mineFinding(t, fmt.Sprintf("d%d", i+1), 5+i, []string{"a", "b", "c"}))
				}
				b := mineBrief(decs...)
				b.Risk = mineRisk(s.Str("risk"), ways...)
				w.stage(key, "h1", b)
			}).
			When("the pull request is read", func(s *brine.Step) {
				v = w.read(key, "h1")
			}).
			Then("the review has {total} findings", func(s *brine.Step) {
				s.Equal(len(v.Brief.Decisions), s.Int("total"))
			}).
			And("the agent is prompted {times} times", func(s *brine.Step) {
				s.Equal(w.prompts(), s.Int("times"))
			})
	})
}

// MINE-043: What a risk finding says and offers
func TestMINE_043(t *testing.T) {
	const key = "acme/api#43"
	w := newMineRiskWorld(t, false)
	b := mineBrief()
	var v *review.View
	var d model.Decision
	brine.Scenario(t, specs.MINE_043, "1a16", brine.NewSteps().
		Given("my pull request whose brief rates reversibility {reversibility}, word {word}, why {why}", func(s *brine.Step) {
			w.gh.addOwn(key)
			w.setHead(key, "h1")
			b.Risk = mineRisk(s.Str("reversibility"))
			b.Risk.Reversibility.Word = s.Str("word")
			b.Risk.Reversibility.Why = s.Str("why")
		}).
		And("one way to lower it: {text}, bringing reversibility to {text2}", func(s *brine.Step) {
			b.Risk.Ways = []model.Way{mineWay(s.Str("text"), model.Reversibility, s.Str("text2"))}
			w.stage(key, "h1", b)
		}).
		When("the pull request is read", func(s *brine.Step) {
			v = w.read(key, "h1")
		}).
		Then("finding {finding} has headline {headline}", func(s *brine.Step) {
			var ok bool
			d, ok = mineDecision(v, s.Str("finding"))
			s.Assert(ok, "the self-review has finding "+s.Str("finding"))
			s.Equal(d.Headline, s.Str("headline"))
		}).
		And("its title is {text}", func(s *brine.Step) {
			s.Equal(d.Title, s.Str("text"))
		}).
		And("its question is {text}", func(s *brine.Step) {
			s.Equal(d.Question, s.Str("text"))
		}).
		And("its options are {are}", func(s *brine.Step) {
			var names []string
			for _, o := range d.Options {
				name, ok := mineAnswerNames[o.Effect]
				if !ok {
					name = "effect " + o.Effect
				}
				names = append(names, name)
			}
			s.Equal(strings.Join(names, ", "), strings.Join(mineList(s.Str("are")), ", "))
		}).
		And("its Fix first comment is {text}", func(s *brine.Step) {
			s.Equal(mineComment(d, "Fix first"), s.Str("text"))
		}).
		And("its Note for reviewers comment is {text}", func(s *brine.Step) {
			s.Equal(mineComment(d, "Note for reviewers"), s.Str("text"))
		}).
		And("its Fine as is comment is {text}", func(s *brine.Step) {
			s.Equal(mineComment(d, "Fine as is"), s.Str("text"))
		}))
}

// MINE-044: Ids follow the axis and the place among its ways
func TestMINE_044(t *testing.T) {
	const key = "acme/api#44"
	w := newMineRiskWorld(t, false)
	// The brief has no findings of its own, so every finding is a risk finding.
	b := mineBrief()
	var v *review.View
	brine.Scenario(t, specs.MINE_044, "671a", brine.NewSteps().
		Given("my pull request whose brief rates reversibility {reversibility} and reach {reach}", func(s *brine.Step) {
			w.gh.addOwn(key)
			w.setHead(key, "h1")
			b.Risk = mineRisk(s.Str("reversibility"))
			b.Risk.Reach.Level = s.Str("reach")
		}).
		And("ways to lower it bringing, in order, reversibility to {text}, reach to {text2} and reversibility to {text3}", func(s *brine.Step) {
			b.Risk.Ways = []model.Way{
				mineWay("Keep the old column.", model.Reversibility, s.Str("text")),
				mineWay("Ship it behind a flag.", model.Reach, s.Str("text2")),
				mineWay("Back up the table first.", model.Reversibility, s.Str("text3")),
			}
			w.stage(key, "h1", b)
		}).
		When("the pull request is read", func(s *brine.Step) {
			v = w.read(key, "h1")
		}).
		Then("the risk findings are {are}", func(s *brine.Step) {
			var ids []string
			for _, d := range v.Brief.Decisions {
				ids = append(ids, d.ID)
			}
			s.Equal(strings.Join(ids, ", "), strings.Join(mineList(s.Str("are")), ", "))
		}))
}

// MINE-045: Handing a risk fix to the agent
func TestMINE_045(t *testing.T) {
	const key = "acme/payments-api#4140"
	w := newMineRiskWorld(t, true)
	var run *model.Tend
	brine.Scenario(t, specs.MINE_045, "941b", brine.NewSteps().
		Given("my pull request read with one way to lower its risk: {risk}, bringing reversibility to {text}", func(s *brine.Step) {
			w.gh.addOwn(key)
			w.setHead(key, "h1")
			b := mineBrief()
			b.Risk = mineRisk(model.RiskHigh, mineWay(s.Str("risk"), model.Reversibility, s.Str("text")))
			w.stage(key, "h1", b)
			w.read(key, "h1")
		}).
		And("{text} answered Fix first", func(s *brine.Step) {
			w.answer(s, key, s.Str("text"), model.Blocking)
		}).
		When("I hand the fixes to {text}", func(s *brine.Step) {
			if err := w.eng.HandOff(key, s.Str("text")); err != nil {
				t.Fatalf("hand off: %v", err)
			}
			waitFor(t, "a run on "+key, func() bool {
				m, ok := w.eng.MineOne(key)
				return ok && m.Tend != nil
			})
			m, _ := w.eng.MineOne(key)
			run = m.Tend
		}).
		Then("the run's trigger is {text}", func(s *brine.Step) {
			s.Equal(run.Trigger, s.Str("text"))
		}).
		And("the run's tasks are {are}", func(s *brine.Step) {
			var ids []string
			for _, task := range run.Tasks {
				ids = append(ids, task.ID)
			}
			s.Equal(strings.Join(ids, ", "), strings.Join(mineList(s.Str("are")), ", "))
		}).
		And("the task's ask is {text}", func(s *brine.Step) {
			ask := ""
			if len(run.Tasks) == 1 {
				ask = run.Tasks[0].Ask
			}
			s.Equal(ask, s.Str("text"))
		}))
}

// MINE-046: After the fix is pushed
func TestMINE_046(t *testing.T) {
	brine.ScenarioRows(t, specs.MINE_046, "3037", func(row *brine.RowSpec) *brine.Steps {
		const key = "acme/api#46"
		var w *mineRiskWorld
		var v *review.View
		return brine.NewSteps().
			Given("my pull request read with reversibility {reversibility} and one way to lower it, and {text} answered Fix first", func(s *brine.Step) {
				w = newMineRiskWorld(t, false)
				w.gh.addOwn(key)
				w.setHead(key, "h1")
				b := mineBrief()
				b.Risk = mineRisk(s.Str("reversibility"), mineWay("Keep last_status for now.", model.Reversibility, model.RiskLow))
				w.stage(key, "h1", b)
				w.read(key, "h1")
				w.answer(s, key, s.Str("text"), model.Blocking)
			}).
			When("the next read rates reversibility {level} with {ways} ways to lower it", func(s *brine.Step) {
				var ways []model.Way
				for i := 0; i < s.Int("ways"); i++ {
					ways = append(ways, mineWay("Keep last_status for now.", model.Reversibility, model.RiskLow))
				}
				b := mineBrief()
				b.Risk = mineRisk(s.Str("level"), ways...)
				w.stage(key, "h2", b)
				w.setHead(key, "h2")
				v = w.read(key, "h2")
			}).
			Then("{text} is a finding {present}", func(s *brine.Step) {
				_, ok := mineDecision(v, s.Str("text"))
				s.Equal(mineYes(ok), s.Str("present"))
			}).
			And("{text} has {answers} answers", func(s *brine.Step) {
				n := 0
				if _, ok := v.Answers[s.Str("text")]; ok {
					n = 1
				}
				s.Equal(n, s.Int("answers"))
			})
	})
}

// MINE-047: Risk findings put the row under a closer look
func TestMINE_047(t *testing.T) {
	const key = "acme/api#47"
	w := newMineRiskWorld(t, false)
	var it review.Item
	brine.Scenario(t, specs.MINE_047, "b30b", brine.NewSteps().
		Given("my pull request whose only blocker is {text}, and a ready self-review whose brief has no findings and overall risk {risk} with {way} way to lower it", func(s *brine.Step) {
			w.gh.addOwn(key)
			w.gh.edit(key, func(p *model.PR, st *model.MergeState, _ *[]model.Check, _ *model.Conversation) {
				p.HeadSHA = "h1"
				if s.Str("text") != model.BlockReviewRequired {
					t.Fatalf("no setup for blocker %q", s.Str("text"))
				}
				st.ReviewDecision = "REVIEW_REQUIRED"
				st.MergeStateStatus = "BLOCKED"
			})
			var ways []model.Way
			for i := 0; i < s.Int("way"); i++ {
				ways = append(ways, mineWay("Keep last_status for now.", model.Reversibility, model.RiskLow))
			}
			b := mineBrief()
			b.Risk = mineRisk(s.Str("risk"), ways...)
			w.stage(key, "h1", b)
			w.read(key, "h1")
			m, ok := w.eng.MineOne(key)
			if got := strings.Join(mineKinds(m), ","); !ok || got != s.Str("text") {
				t.Fatalf("setup has blockers %q, want only %q", got, s.Str("text"))
			}
		}).
		When("the inbox is built", func(s *brine.Step) {
			for _, i := range w.eng.Unified(time.Now()) {
				if i.Key == key {
					it = i
				}
			}
			if it.Key == "" {
				t.Fatalf("%s has no row", key)
			}
		}).
		Then("the row's band is {text}", func(s *brine.Step) {
			s.Equal(it.Band, s.Str("text"))
		}).
		And("the row's action is {text}", func(s *brine.Step) {
			s.Equal(it.Action, s.Str("text"))
		}).
		And("the row's reason is {text}", func(s *brine.Step) {
			s.Equal(it.Why, s.Str("text"))
		}))
}

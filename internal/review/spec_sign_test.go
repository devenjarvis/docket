package review_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/acp/acptest"
	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/gh"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/internal/rules"
	"github.com/devenjarvis/docket/specs"
)

// ---------------------------------------------------------------------------
// The SIGN harness.
//
// Every review here is read through the real loop: a fake GitHub lists the
// pull request, a fake checkout returns the test's diff, and the test binary,
// started as the ACP agent, writes the brief the test staged for that head to
// the out/brief.json the reading prompt names.
// ---------------------------------------------------------------------------

const (
	signKey    = "acme/api#7"
	signStaged = "sign-staged-brief.json"
)

func init() {
	if os.Getenv("SIGN_TEST_AGENT") != "1" {
		return
	}
	a := &acptest.Agent{Model: os.Getenv("SIGN_AGENT_MODEL"), Reply: signAgentReply}
	_ = a.Serve(os.Stdin, os.Stdout)
	os.Exit(0)
}

var signOutRe = regexp.MustCompile("Write your result to `([^`]+)`")

// signAgentReply is the reading agent: it copies the staged brief to where
// the prompt says the result goes.
func signAgentReply(prompt string) string {
	m := signOutRe.FindStringSubmatch(prompt)
	if m == nil {
		return "ok"
	}
	out := m[1]
	b, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(out)), signStaged))
	if err != nil {
		return "no staged brief: " + err.Error()
	}
	_ = os.MkdirAll(filepath.Dir(out), 0o755)
	_ = os.WriteFile(out, b, 0o644)
	return "done"
}

// signGH is GitHub: the pull requests waiting on the reviewer, and the
// reviews posted to it.
type signGH struct {
	mu      sync.Mutex
	prs     map[string]model.PR
	order   []string
	posted  []gh.ReviewInput
	postErr error
	url     string
}

func (g *signGH) Viewer(context.Context) (string, error) { return "me", nil }

func (g *signGH) Assigned(context.Context) ([]model.PR, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []model.PR
	for _, k := range g.order {
		out = append(out, g.prs[k])
	}
	return out, nil
}

func (g *signGH) PR(_ context.Context, owner, name string, n int) (model.PR, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.prs[model.Key(owner, name, n)]
	if !ok {
		return model.PR{}, errors.New("not found")
	}
	return p, nil
}

func (g *signGH) PostReview(_ context.Context, pr model.PR, in gh.ReviewInput) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.postErr != nil {
		return "", g.postErr
	}
	g.posted = append(g.posted, in)
	if g.url != "" {
		return g.url, nil
	}
	return pr.URL + "#review", nil
}

func (g *signGH) reviews() []gh.ReviewInput {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]gh.ReviewInput(nil), g.posted...)
}

func (g *signGH) last() gh.ReviewInput {
	r := g.reviews()
	if len(r) == 0 {
		return gh.ReviewInput{}
	}
	return r[len(r)-1]
}

func (g *signGH) setHead(key, sha string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.prs[key]
	p.HeadSHA = sha
	p.UpdatedAt = time.Now()
	g.prs[key] = p
}

type signStage struct {
	brief *model.Brief
	patch string
}

// signPrep is the checkout: it returns the staged diff for each head and
// leaves the staged brief beside the workspace for the agent.
type signPrep struct {
	home   string
	mu     sync.Mutex
	stages map[string]signStage // key@head
	ws     map[string]repo.Workspace
	fail   map[string]error // key
	holds  map[string]chan struct{}
}

func (p *signPrep) Prepare(ctx context.Context, pr model.PR) (repo.Workspace, string, error) {
	id := pr.Key() + "@" + pr.HeadSHA
	p.mu.Lock()
	st, ok := p.stages[id]
	err := p.fail[pr.Key()]
	hold := p.holds[id]
	p.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return repo.Workspace{}, "", ctx.Err()
		}
	}
	if err != nil {
		return repo.Workspace{}, "", err
	}
	if !ok {
		return repo.Workspace{}, "", fmt.Errorf("no diff staged for %s", id)
	}
	ws := repo.Layout(p.home, pr)
	for _, d := range []string{ws.Dir, ws.Head, ws.Base, ws.Scratch, ws.Out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return repo.Workspace{}, "", err
		}
	}
	raw, _ := json.Marshal(st.brief)
	if err := os.WriteFile(filepath.Join(filepath.Dir(ws.Out), signStaged), raw, 0o644); err != nil {
		return repo.Workspace{}, "", err
	}
	p.mu.Lock()
	p.ws[id] = ws
	p.mu.Unlock()
	return ws, st.patch, nil
}

func (p *signPrep) Release(context.Context, model.PR, repo.Workspace) {}

type signWorld struct {
	t      *testing.T
	home   string
	gh     *signGH
	prep   *signPrep
	rs     *rules.Store
	eng    *review.Engine
	cancel context.CancelFunc
	done   bool
	agent  string
	model  string
}

func newSign(t *testing.T) *signWorld {
	t.Helper()
	home := t.TempDir()
	t.Setenv("DOCKET_HOME", home)
	rs, err := rules.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	w := &signWorld{
		t: t, home: home, rs: rs, agent: "test agent",
		gh: &signGH{prs: map[string]model.PR{}},
		prep: &signPrep{home: home, stages: map[string]signStage{}, ws: map[string]repo.Workspace{},
			fail: map[string]error{}, holds: map[string]chan struct{}{}},
	}
	t.Cleanup(func() {
		w.prep.mu.Lock()
		for id, h := range w.prep.holds {
			close(h)
			delete(w.prep.holds, id)
		}
		w.prep.mu.Unlock()
		w.stop()
	})
	return w
}

// engine makes the engine once, without starting it.
func (w *signWorld) engine() *review.Engine {
	if w.eng != nil {
		return w.eng
	}
	e := review.New(w.home, w.gh, w.prep, w.rs)
	self, _ := os.Executable()
	agent, mdl := w.agent, w.model
	e.Agent = func() (string, string) {
		return fmt.Sprintf("SIGN_TEST_AGENT=1 SIGN_AGENT_MODEL=%q %q", mdl, self), agent
	}
	e.RunCode = func(string) bool { return false }
	if e.Hub == nil {
		e.Hub = review.NewHub()
	}
	w.eng = e
	return e
}

func (w *signWorld) start() {
	e := w.engine()
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.done = false
	e.Start(ctx, 2, time.Hour)
	if err := e.Sync(context.Background()); err != nil {
		w.t.Fatalf("sync: %v", err)
	}
}

// stop ends the engine's workers, so nothing queued is read.
func (w *signWorld) stop() {
	if w.cancel != nil && !w.done {
		w.cancel()
		w.eng.Wait()
		w.done = true
	}
}

func (w *signWorld) sync() {
	if err := w.engine().Sync(context.Background()); err != nil {
		w.t.Fatalf("sync: %v", err)
	}
}

// add lists a pull request of another author on GitHub, with the brief and
// diff for its head.
func (w *signWorld) add(key, head string, b *model.Brief, patch string) {
	w.t.Helper()
	owner, name, n, ok := model.ParseRef(key)
	if !ok {
		w.t.Fatalf("bad key %q", key)
	}
	w.gh.mu.Lock()
	if _, seen := w.gh.prs[key]; !seen {
		w.gh.order = append(w.gh.order, key)
	}
	w.gh.prs[key] = model.PR{Owner: owner, Repo: name, Number: n, Title: "Change " + key, Body: "A change.",
		Author: "alice", URL: fmt.Sprintf("https://github.com/%s/%s/pull/%d", owner, name, n),
		HeadSHA: head, BaseSHA: "base000", BaseRef: "main", HeadRef: "feature",
		Additions: 10, Files: 1, UpdatedAt: time.Now(), Why: []string{"review requested"}}
	w.gh.mu.Unlock()
	w.stage(key, head, b, patch)
}

// stage sets the brief and diff the agent and checkout give for a head,
// checking first that the brief is one Docket would accept.
func (w *signWorld) stage(key, head string, b *model.Brief, patch string) {
	w.t.Helper()
	ids := map[string]bool{}
	if rs, err := w.rs.ForRepo(key[:strings.Index(key, "#")]); err == nil {
		for _, r := range rs {
			ids[r.ID] = true
		}
	}
	cp := *b
	if probs := brief.Validate(&cp, diff.Parse(patch), ids); len(probs) > 0 {
		w.t.Fatalf("setup: the staged brief for %s@%s would be refused: %q", key, head, probs)
	}
	w.prep.mu.Lock()
	w.prep.stages[key+"@"+head] = signStage{brief: b, patch: patch}
	w.prep.mu.Unlock()
}

func (w *signWorld) hold(key, head string) {
	w.prep.mu.Lock()
	w.prep.holds[key+"@"+head] = make(chan struct{})
	w.prep.mu.Unlock()
}

func (w *signWorld) waitView(key, what string, ok func(*review.View) bool) *review.View {
	w.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	var last *review.View
	for time.Now().Before(deadline) {
		if v, found := w.engine().Get(key); found {
			last = v
			if ok(v) {
				return v
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if last != nil {
		w.t.Fatalf("setup: %s never %s (status %q, error %q)", key, what, last.Status, last.Error)
	}
	w.t.Fatalf("setup: %s never %s (not in the queue)", key, what)
	return nil
}

func (w *signWorld) waitReady(key, sha string) *review.View {
	w.t.Helper()
	return w.waitView(key, "ready at "+sha, func(v *review.View) bool {
		if v.Status == "failed" {
			w.t.Fatalf("setup: %s failed: %s", key, v.Error)
		}
		return v.Status == "ready" && v.ReadSHA == sha
	})
}

// ready reads a pull request through to a ready review.
func (w *signWorld) ready(key, head string, b *model.Brief, patch string) *review.View {
	w.t.Helper()
	w.add(key, head, b, patch)
	if w.cancel == nil || w.done {
		w.start()
	} else {
		w.sync()
	}
	return w.waitReady(key, head)
}

func (w *signWorld) view(key string) *review.View {
	w.t.Helper()
	v, ok := w.engine().Get(key)
	if !ok {
		w.t.Fatalf("%s is not in the queue", key)
	}
	return v
}

func (w *signWorld) summary(key string) review.Summary {
	for _, s := range w.engine().List().Reviews {
		if s.Key == key {
			return s
		}
	}
	return review.Summary{}
}

func (w *signWorld) answer(key, decision, option, comment string) error {
	return w.engine().SetAnswer(key, decision, model.Answer{Option: option, Comment: comment, At: time.Now()})
}

// answerAll applies "d1 accept, d2 block" (or "nothing"). An option the
// decision does not offer may be refused when it is set; it must then count
// as unanswered, which the test checks.
func (w *signWorld) answerAll(key, answers string) {
	w.t.Helper()
	for id, opt := range parseAnswers(answers) {
		err := w.answer(key, id, opt, "")
		if err != nil && offered(opt) {
			w.t.Fatalf("setup: answering %s %s: %v", id, opt, err)
		}
	}
}

func offered(opt string) bool { return opt == "block" || opt == "accept" || opt == "ask" }

func (w *signWorld) compose(key string) *review.Draft {
	w.t.Helper()
	d, err := w.engine().Compose(key, true)
	if err != nil {
		w.t.Fatalf("compose: %v", err)
	}
	return d
}

func (w *signWorld) post(key string, in review.PostInput) (string, error) {
	return w.engine().Post(context.Background(), key, in)
}

func parseAnswers(s string) map[string]string {
	out := map[string]string{}
	if s == "nothing" || s == "" {
		return out
	}
	for _, part := range strings.Split(s, ",") {
		f := strings.Fields(part)
		if len(f) == 2 {
			out[f[0]] = f[1]
		}
	}
	return out
}

func answersText(a map[string]model.Answer) string {
	var parts []string
	for id, an := range a {
		parts = append(parts, id+" "+an.Option)
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func reasonTexts(rs []review.Reason) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Text)
	}
	return out
}

func lockText(d *review.Draft) string { return strings.Join(reasonTexts(d.Locks), "; ") }

func findReason(rs []review.Reason, text string) (review.Reason, bool) {
	for _, r := range rs {
		if strings.Contains(r.Text, text) {
			return r, true
		}
	}
	return review.Reason{}, false
}

func commentFor(d *review.Draft, decision string) (review.DraftComment, bool) {
	for _, c := range d.Comments {
		if c.Decision == decision {
			return c, true
		}
	}
	return review.DraftComment{}, false
}

var summaryRe = regexp.MustCompile(`(?s)<summary>(.*?)</summary>`)
var tagRe = regexp.MustCompile(`<[^>]+>`)

// foldedTitles lists the titles of the folded (<details>) sections in md.
func foldedTitles(md string) []string {
	var out []string
	for _, m := range summaryRe.FindAllStringSubmatch(md, -1) {
		t := tagRe.ReplaceAllString(m[1], "")
		t = strings.NewReplacer("*", "", "`", "", "_", "").Replace(t)
		out = append(out, strings.TrimSpace(t))
	}
	return out
}

func boolText(b bool) string { return fmt.Sprint(b) }

// --- briefs and diffs ---

type signAdd struct {
	path     string
	from, to int
}

// signPatch is a diff that adds each range of lines to its file.
func signPatch(adds ...signAdd) string {
	var b strings.Builder
	for _, a := range adds {
		n := a.to - a.from + 1
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n", a.path, a.path)
		if a.from == 1 {
			fmt.Fprintf(&b, "new file mode 100644\nindex 0000000..2222222\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", a.path, n)
		} else {
			fmt.Fprintf(&b, "index 1111111..2222222 100644\n--- a/%s\n+++ b/%s\n@@ -%d,0 +%d,%d @@\n", a.path, a.path, a.from-1, a.from, n)
		}
		for i := a.from; i <= a.to; i++ {
			fmt.Fprintf(&b, "+line %d of %s\n", i, a.path)
		}
	}
	return b.String()
}

func section(id, kind, title string, paths ...string) model.Section {
	s := model.Section{ID: id, Title: title, Kind: kind, Why: "Because it is " + kind + ".", Minutes: 1}
	if kind != model.Judgment {
		s.Proof = "Ran the tests; they pass."
	}
	for _, p := range paths {
		s.Files = append(s.Files, model.FileRange{Path: p})
	}
	return s
}

// threeWay is a decision offering block, accept and ask.
func threeWay(id, sec, path string, line int) model.Decision {
	return model.Decision{
		ID: id, Section: sec, Title: "Finding " + id + " holds.", Headline: "Finding " + id,
		Detail: "The code does something worth a look.", Question: "Is this acceptable?",
		Options: []model.Option{
			{ID: "block", Label: "Block", Detail: "Must change.", Effect: model.Blocking, Comment: "Please change " + id + "."},
			{ID: "accept", Label: "Accept", Detail: "Fine as it is.", Effect: model.Accept, Comment: ""},
			{ID: "ask", Label: "Ask the author", Detail: "I do not know.", Effect: model.Ask, Comment: "Why " + id + "?"},
		},
		Anchor:   model.Anchor{Path: path, Line: line},
		Hot:      []model.FileRange{{Path: path, Ranges: [][2]int{{line, line}}}},
		Evidence: []model.Evidence{{Kind: "read", Title: "Read the code"}},
	}
}

func signBrief(summary string, secs []model.Section, decs ...model.Decision) *model.Brief {
	return &model.Brief{
		Summary:   summary,
		Claims:    []model.Claim{{ID: "c1", Text: "It does what it says.", Status: model.Proved, Evidence: "Ran the tests."}},
		Sections:  secs,
		Decisions: decs,
		RuleHits:  []model.RuleHit{},
		Uncovered: []string{},
		Work:      []model.WorkItem{{Did: "Ran the tests", Result: "pass"}},
	}
}

// threeDecisions is the usual brief: src/a.go adds lines 1 to 30, one
// judgment section, and three-way decisions at lines 5, 10 and 15.
func threeDecisions(ids ...string) (*model.Brief, string) {
	lines := []int{5, 10, 15}
	var decs []model.Decision
	for i, id := range ids {
		decs = append(decs, threeWay(id, "s1", "src/a.go", lines[i%3]))
	}
	return signBrief("The change.", []model.Section{section("s1", model.Judgment, "The change", "src/a.go")}, decs...),
		signPatch(signAdd{"src/a.go", 1, 30})
}

func (w *signWorld) readyThree(key string, ids ...string) *review.View {
	b, p := threeDecisions(ids...)
	return w.ready(key, "aaa111", b, p)
}

// readyAccepted is a ready review at head whose every decision is accepted.
func (w *signWorld) readyAccepted(key, head string) *review.View {
	b, p := threeDecisions("d1", "d2", "d3")
	v := w.ready(key, head, b, p)
	w.answerAll(key, "d1 accept, d2 accept, d3 accept")
	return v
}

// ---------------------------------------------------------------------------
// R1-R3: locks and the suggested verdict
// ---------------------------------------------------------------------------

// SIGN-001: Unanswered decisions lock Approve
func TestSIGN_001(t *testing.T) {
	brine.ScenarioRows(t, specs.SIGN_001, "61a0", func(row *brine.RowSpec) *brine.Steps {
		w := newSign(t)
		var d *review.Draft
		return brine.NewSteps().
			Given("a ready review whose brief has three-way decisions {decisions}, {text} and {text2}", func(s *brine.Step) {
				w.readyThree(signKey, s.Str("decisions"), s.Str("text"), s.Str("text2"))
			}).
			And("the reviewer answered {answered}", func(s *brine.Step) {
				w.answerAll(signKey, s.Str("answered"))
			}).
			When("the draft is composed", func(s *brine.Step) {
				d = w.compose(signKey)
			}).
			Then("the locks are {locks}", func(s *brine.Step) {
				s.Equal(lockText(d), s.Str("locks"))
			}).
			And("the first lock leads to decision {leads}", func(s *brine.Step) {
				lead := ""
				if len(d.Locks) > 0 {
					lead = d.Locks[0].Decision
				}
				s.Equal(lead, s.Str("leads"))
			}).
			And("the suggested verdict is {event}", func(s *brine.Step) {
				s.Equal(d.Event, s.Str("event"))
			})
	})
}

// SIGN-002: Every decision accepted opens Approve
func TestSIGN_002(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	brine.Scenario(t, specs.SIGN_002, "0b67", brine.NewSteps().
		Given("a ready review whose brief has three-way decisions {decisions}, {text} and {text2}", func(s *brine.Step) {
			w.readyThree(signKey, s.Str("decisions"), s.Str("text"), s.Str("text2"))
		}).
		And("the reviewer answered {answered} on all three", func(s *brine.Step) {
			opt := s.Str("answered")
			w.answerAll(signKey, "d1 "+opt+", d2 "+opt+", d3 "+opt)
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("there are {locks} locks", func(s *brine.Step) {
			s.Equal(len(d.Locks), s.Int("locks"))
		}).
		And("the suggested verdict is {text}", func(s *brine.Step) {
			s.Equal(d.Event, s.Str("text"))
		}))
}

// SIGN-003: One blocking answer
func TestSIGN_003(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	brine.Scenario(t, specs.SIGN_003, "3102", brine.NewSteps().
		Given("a ready review whose brief has three-way decisions {decisions}, {text} and {text2}", func(s *brine.Step) {
			w.readyThree(signKey, s.Str("decisions"), s.Str("text"), s.Str("text2"))
		}).
		And("the reviewer answered {answered}", func(s *brine.Step) {
			w.answerAll(signKey, s.Str("answered"))
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("the locks are {are}", func(s *brine.Step) {
			s.Equal(lockText(d), s.Str("are"))
		}).
		And("the first lock leads to decision {decision}", func(s *brine.Step) {
			lead := ""
			if len(d.Locks) > 0 {
				lead = d.Locks[0].Decision
			}
			s.Equal(lead, s.Str("decision"))
		}).
		And("the suggested verdict is {text}", func(s *brine.Step) {
			s.Equal(d.Event, s.Str("text"))
		}))
}

// SIGN-004: Blocking outranks an open question in the verdict
func TestSIGN_004(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	brine.Scenario(t, specs.SIGN_004, "02bf", brine.NewSteps().
		Given("a ready review whose brief has three-way decisions {decisions}, {text} and {text2}", func(s *brine.Step) {
			w.readyThree(signKey, s.Str("decisions"), s.Str("text"), s.Str("text2"))
		}).
		And("the reviewer answered {answered}", func(s *brine.Step) {
			w.answerAll(signKey, s.Str("answered"))
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("the locks are {are}", func(s *brine.Step) {
			s.Equal(lockText(d), s.Str("are"))
		}).
		And("the suggested verdict is {text}", func(s *brine.Step) {
			s.Equal(d.Event, s.Str("text"))
		}))
}

// SIGN-005: One question for the author
func TestSIGN_005(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	brine.Scenario(t, specs.SIGN_005, "d9fd", brine.NewSteps().
		Given("a ready review whose brief has three-way decisions {decisions}, {text} and {text2}", func(s *brine.Step) {
			w.readyThree(signKey, s.Str("decisions"), s.Str("text"), s.Str("text2"))
		}).
		And("the reviewer answered {answered}", func(s *brine.Step) {
			w.answerAll(signKey, s.Str("answered"))
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("the locks are {are}", func(s *brine.Step) {
			s.Equal(lockText(d), s.Str("are"))
		}).
		And("the first lock leads to decision {decision}", func(s *brine.Step) {
			lead := ""
			if len(d.Locks) > 0 {
				lead = d.Locks[0].Decision
			}
			s.Equal(lead, s.Str("decision"))
		}).
		And("the suggested verdict is {text}", func(s *brine.Step) {
			s.Equal(d.Event, s.Str("text"))
		}))
}

// ---------------------------------------------------------------------------
// R4: posting refuses Approve while anything locks it
// ---------------------------------------------------------------------------

// SIGN-006: Approve with an unanswered decision
func TestSIGN_006(t *testing.T) {
	w := newSign(t)
	var err error
	brine.Scenario(t, specs.SIGN_006, "8504", brine.NewSteps().
		Given("a ready review whose brief has three-way decisions {decisions}, {text} and {text2}", func(s *brine.Step) {
			w.readyThree(signKey, s.Str("decisions"), s.Str("text"), s.Str("text2"))
		}).
		And("the reviewer answered {answered}", func(s *brine.Step) {
			w.answerAll(signKey, s.Str("answered"))
		}).
		When("the reviewer posts with verdict {verdict}", func(s *brine.Step) {
			_, err = w.post(signKey, review.PostInput{Event: s.Str("verdict")})
		}).
		Then("the post fails with {text}", func(s *brine.Step) {
			s.Assert(err != nil, "the post failed")
			if err != nil {
				s.Contains(err.Error(), s.Str("text"))
			}
		}).
		And("GitHub received {reviews} reviews", func(s *brine.Step) {
			s.Equal(len(w.gh.reviews()), s.Int("reviews"))
		}))
}

// SIGN-007: Approve with a blocking answer and a question
func TestSIGN_007(t *testing.T) {
	w := newSign(t)
	var err error
	brine.Scenario(t, specs.SIGN_007, "f9a1", brine.NewSteps().
		Given("a ready review whose brief has three-way decisions {decisions}, {text} and {text2}", func(s *brine.Step) {
			w.readyThree(signKey, s.Str("decisions"), s.Str("text"), s.Str("text2"))
		}).
		And("the reviewer answered {answered}", func(s *brine.Step) {
			w.answerAll(signKey, s.Str("answered"))
		}).
		When("the reviewer posts with verdict {verdict}", func(s *brine.Step) {
			_, err = w.post(signKey, review.PostInput{Event: s.Str("verdict")})
		}).
		Then("the post fails with {text}", func(s *brine.Step) {
			s.Assert(err != nil, "the post failed")
			if err != nil {
				s.Contains(err.Error(), s.Str("text"))
			}
		}))
}

// SIGN-008: An unknown verdict
func TestSIGN_008(t *testing.T) {
	w := newSign(t)
	var err error
	brine.Scenario(t, specs.SIGN_008, "0752", brine.NewSteps().
		Given("a ready review whose brief has three-way decisions {decisions}, {text} and {text2}", func(s *brine.Step) {
			w.readyThree(signKey, s.Str("decisions"), s.Str("text"), s.Str("text2"))
		}).
		And("the reviewer answered {answered} on all three", func(s *brine.Step) {
			opt := s.Str("answered")
			w.answerAll(signKey, "d1 "+opt+", d2 "+opt+", d3 "+opt)
		}).
		When("the reviewer posts with verdict {verdict}", func(s *brine.Step) {
			_, err = w.post(signKey, review.PostInput{Event: s.Str("verdict"), Body: "Fine."})
		}).
		Then("the post fails with {text}", func(s *brine.Step) {
			s.Assert(err != nil, "the post failed")
			if err != nil {
				s.Contains(err.Error(), s.Str("text"))
			}
		}))
}

// SIGN-009: A review whose reading has not finished
func TestSIGN_009(t *testing.T) {
	w := newSign(t)
	var composeErr, postErr error
	var key string
	brine.Scenario(t, specs.SIGN_009, "be5a", brine.NewSteps().
		Given("a review of {text} whose first reading has not finished", func(s *brine.Step) {
			key = s.Str("text")
			b, p := threeDecisions("d1", "d2", "d3")
			w.add(key, "aaa111", b, p)
			w.hold(key, "aaa111")
			w.start()
			w.waitView(key, "queued", func(*review.View) bool { return true })
		}).
		When("the reviewer composes or posts it", func(s *brine.Step) {
			_, composeErr = w.engine().Compose(key, true)
			_, postErr = w.post(key, review.PostInput{Event: "COMMENT", Body: "Hello."})
		}).
		Then("both fail with {text}", func(s *brine.Step) {
			want := s.Str("text")
			s.Assert(composeErr != nil, "compose failed")
			s.Assert(postErr != nil, "post failed")
			if composeErr != nil {
				s.Contains(composeErr.Error(), want)
			}
			if postErr != nil {
				s.Contains(postErr.Error(), want)
			}
		}))
}

// ---------------------------------------------------------------------------
// R5-R7: the drafted comments
// ---------------------------------------------------------------------------

// SIGN-010: The draft comment for an answer
func TestSIGN_010(t *testing.T) {
	brine.ScenarioRows(t, specs.SIGN_010, "1624", func(row *brine.RowSpec) *brine.Steps {
		w := newSign(t)
		var d *review.Draft
		return brine.NewSteps().
			Given("a ready review with a three-way decision {decision} anchored at {text} line {n}, where {text2} drafts {drafts} and {text3} drafts {drafts2}", func(s *brine.Step) {
				dec := threeWay(s.Str("decision"), "s1", s.Str("text"), s.Int("n"))
				drafts := map[string]string{s.Str("text2"): s.Str("drafts"), s.Str("text3"): s.Str("drafts2")}
				for i, o := range dec.Options {
					if c, ok := drafts[o.ID]; ok {
						dec.Options[i].Comment = c
					}
				}
				b := signBrief("The change.", []model.Section{section("s1", model.Judgment, "The change", s.Str("text"))}, dec)
				w.ready(signKey, "aaa111", b, signPatch(signAdd{s.Str("text"), 1, 30}))
			}).
			And("the reviewer answered {answered} with option {option} and comment {edited}", func(s *brine.Step) {
				if err := w.answer(signKey, s.Str("answered"), s.Str("option"), s.Str("edited")); err != nil {
					t.Fatalf("setup: %v", err)
				}
			}).
			When("the draft is composed", func(s *brine.Step) {
				d = w.compose(signKey)
			}).
			Then("the draft has {count} comments", func(s *brine.Step) {
				s.Equal(len(d.Comments), s.Int("count"))
			}).
			And("the comment for {text} is labelled {label} with body {body}", func(s *brine.Step) {
				label, body := "none", ""
				if c, ok := commentFor(d, s.Str("text")); ok {
					label, body = c.Label, c.Body
				}
				s.Equal(label, s.Str("label"))
				s.Equal(body, s.Str("body"))
			})
	})
}

// SIGN-011: The summary starts empty
func TestSIGN_011(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	brine.Scenario(t, specs.SIGN_011, "1a41", brine.NewSteps().
		Given("a ready review whose diff adds lines {n} to {n2} of {text}, with three-way decisions {decisions}, {text2} and {text3} anchored at {text4} lines {n3}, {n4} and {n5}", func(s *brine.Step) {
			path := s.Str("text4")
			b := signBrief("The change.", []model.Section{section("s1", model.Judgment, "The change", s.Str("text"))},
				threeWay(s.Str("decisions"), "s1", path, s.Int("n3")),
				threeWay(s.Str("text2"), "s1", path, s.Int("n4")),
				threeWay(s.Str("text3"), "s1", path, s.Int("n5")))
			w.ready(signKey, "aaa111", b, signPatch(signAdd{s.Str("text"), s.Int("n"), s.Int("n2")}))
		}).
		And("the reviewer answered {answered}", func(s *brine.Step) {
			w.answerAll(signKey, s.Str("answered"))
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("the draft body is {text}", func(s *brine.Step) {
			s.Equal(d.Body, s.Str("text"))
		}).
		And("every draft comment is inline {inline}", func(s *brine.Step) {
			s.Assert(len(d.Comments) > 0, "the draft has comments")
			for _, c := range d.Comments {
				s.Equal(boolText(c.Inline), s.Str("inline"))
			}
		}))
}

var raisedRuleRe = regexp.MustCompile(`^rule (\S+) with severity (\S+)$`)
var raisedRepoRe = regexp.MustCompile(`\((\S+)\)$`)

// SIGN-012: The standard behind a comment
func TestSIGN_012(t *testing.T) {
	brine.ScenarioRows(t, specs.SIGN_012, "3d81", func(row *brine.RowSpec) *brine.Steps {
		w := newSign(t)
		var d *review.Draft
		var anchor model.Anchor
		return brine.NewSteps().
			Given("a ready review whose diff adds lines {n} to {n2} of {text}, with a three-way decision {decision} raised by {raised} and anchored at {text2} line {n3}", func(s *brine.Step) {
				dec := threeWay(s.Str("decision"), "s1", s.Str("text2"), s.Int("n3"))
				anchor = dec.Anchor
				raised := s.Str("raised")
				var hits []model.RuleHit
				switch {
				case raisedRuleRe.MatchString(raised):
					m := raisedRuleRe.FindStringSubmatch(raised)
					if _, err := w.rs.Save(model.Rule{ID: m[1], Text: "Retries must be idempotent.", Applies: "any code",
						Scope: "everywhere", Severity: m[2], Status: "active", Origin: "test", Created: time.Now()}, "test"); err != nil {
						t.Fatalf("setup: %v", err)
					}
					dec.Rule = m[1]
					hits = append(hits, model.RuleHit{Rule: m[1], Result: "violated", Note: "It does.", Decision: dec.ID})
				case raisedRepoRe.MatchString(raised):
					dec.Rule = raisedRepoRe.FindStringSubmatch(raised)[1]
				case raised == "no rule":
				default:
					t.Fatalf("setup: unknown raiser %q", raised)
				}
				b := signBrief("The change.", []model.Section{section("s1", model.Judgment, "The change", s.Str("text"))}, dec)
				b.RuleHits = hits
				w.ready(signKey, "aaa111", b, signPatch(signAdd{s.Str("text"), s.Int("n"), s.Int("n2")}))
			}).
			And("the reviewer answered {answered} with option {option}", func(s *brine.Step) {
				if err := w.answer(signKey, s.Str("answered"), s.Str("option"), ""); err != nil {
					t.Fatalf("setup: %v", err)
				}
			}).
			When("the draft is composed and posted as {text}", func(s *brine.Step) {
				d = w.compose(signKey)
				if _, err := w.post(signKey, review.PostInput{Event: s.Str("text"), Comments: d.Comments}); err != nil {
					t.Fatalf("post: %v", err)
				}
			}).
			Then("the comment for {text} rests on {standard}", func(s *brine.Step) {
				c, ok := commentFor(d, s.Str("text"))
				s.Assert(ok, "there is a comment for the decision")
				s.Equal(c.Standard, s.Str("standard"))
			}).
			And("the posted inline comment begins {prefix}", func(s *brine.Step) {
				body := ""
				for _, c := range w.gh.last().Comments {
					if c.Path == anchor.Path && c.Line == anchor.Line {
						body = c.Body
					}
				}
				s.Assert(strings.HasPrefix(body, s.Str("prefix")), fmt.Sprintf("inline comment %q begins %q", body, s.Str("prefix")))
			})
	})
}

func probeDecision(id, probe, code, output string) (*model.Brief, string) {
	dec := threeWay(id, "s1", "src/a.go", 12)
	failed := false
	dec.Evidence = []model.Evidence{{Kind: "probe", Title: probe, Command: "go test ./probe", Code: code, Output: output, Passed: &failed}}
	return signBrief("The change.", []model.Section{section("s1", model.Judgment, "The change", "src/a.go")}, dec),
		signPatch(signAdd{"src/a.go", 1, 30})
}

// SIGN-013: A failing probe goes with the blocking comment
func TestSIGN_013(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	brine.Scenario(t, specs.SIGN_013, "ade0", brine.NewSteps().
		Given("a ready review with a three-way decision {decision} whose evidence has a probe {probe} with code {code} and output {output} that failed", func(s *brine.Step) {
			b, p := probeDecision(s.Str("decision"), s.Str("probe"), s.Str("code"), s.Str("output"))
			w.ready(signKey, "aaa111", b, p)
		}).
		And("the reviewer answered {answered} with option {option}", func(s *brine.Step) {
			if err := w.answer(signKey, s.Str("answered"), s.Str("option"), ""); err != nil {
				t.Fatalf("setup: %v", err)
			}
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("the comment for {text} contains a folded section titled {titled}", func(s *brine.Step) {
			c, _ := commentFor(d, s.Str("text"))
			s.Contains(c.Body, "<details>")
			s.Assert(containsStr(foldedTitles(c.Body), s.Str("titled")), fmt.Sprintf("folded sections %q include %q", foldedTitles(c.Body), s.Str("titled")))
		}).
		And("the comment for {text} contains {contains}", func(s *brine.Step) {
			c, _ := commentFor(d, s.Str("text"))
			s.Contains(c.Body, s.Str("contains"))
		}))
}

func containsStr(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// SIGN-014: A question does not carry the probe
func TestSIGN_014(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	brine.Scenario(t, specs.SIGN_014, "bfd8", brine.NewSteps().
		Given("a ready review with a three-way decision {decision} whose evidence has a probe {probe} with code {code} and output {output} that failed", func(s *brine.Step) {
			b, p := probeDecision(s.Str("decision"), s.Str("probe"), s.Str("code"), s.Str("output"))
			w.ready(signKey, "aaa111", b, p)
		}).
		And("the reviewer answered {answered} with option {option}", func(s *brine.Step) {
			if err := w.answer(signKey, s.Str("answered"), s.Str("option"), ""); err != nil {
				t.Fatalf("setup: %v", err)
			}
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("the comment for {text} does not contain {contain}", func(s *brine.Step) {
			c, ok := commentFor(d, s.Str("text"))
			s.Assert(ok, "there is a comment for the decision")
			s.Assert(!strings.Contains(c.Body, s.Str("contain")), fmt.Sprintf("comment %q does not contain %q", c.Body, s.Str("contain")))
		}))
}

// ---------------------------------------------------------------------------
// R8-R9: what posts
// ---------------------------------------------------------------------------

// SIGN-015: Inline and folded comments
func TestSIGN_015(t *testing.T) {
	w := newSign(t)
	var key, head string
	var patch string
	var secs []model.Section
	var decs []model.Decision
	answers := map[string]string{}
	brine.Scenario(t, specs.SIGN_015, "0bff", brine.NewSteps().
		Given("a ready review of {text} read at commit {commit}, whose diff adds lines {n} to {n2} of {text2}", func(s *brine.Step) {
			key, head = s.Str("text"), s.Str("commit")
			patch = signPatch(signAdd{s.Str("text2"), s.Int("n"), s.Int("n2")})
			secs = []model.Section{section("s1", model.Judgment, "The change", s.Str("text2"))}
		}).
		And("a {text} answer on a decision raised by no rule, anchored at {text2} line {n}, drafting {drafting}", func(s *brine.Step) {
			dec := threeWay("d1", "s1", s.Str("text2"), s.Int("n"))
			for i, o := range dec.Options {
				if o.ID == s.Str("text") {
					dec.Options[i].Comment = s.Str("drafting")
				}
			}
			decs = append(decs, dec)
			answers["d1"] = s.Str("text")
		}).
		And("an {text} answer on a decision anchored at {text2} line {drafting} drafting {drafting2}", func(s *brine.Step) {
			dec := threeWay("d2", "s1", s.Str("text2"), s.Int("drafting"))
			dec.Hot = nil
			for i, o := range dec.Options {
				if o.ID == s.Str("text") {
					dec.Options[i].Comment = s.Str("drafting2")
				}
			}
			decs = append(decs, dec)
			answers["d2"] = s.Str("text")
			// The anchor's file is in the diff (the brief would be refused
			// otherwise), but only as a removed line: the anchor line is
			// neither added nor kept.
			path, line := s.Str("text2"), s.Int("drafting")
			patch += fmt.Sprintf("diff --git a/%s b/%s\nindex 1111111..2222222 100644\n--- a/%s\n+++ b/%s\n@@ -%d,1 +%d,0 @@\n-old line %d\n",
				path, path, path, path, line, line-1, line)
			secs[0].Files = append(secs[0].Files, model.FileRange{Path: path})
			w.ready(key, head, signBrief("The change.", secs, decs...), patch)
			for id, opt := range answers {
				if err := w.answer(key, id, opt, ""); err != nil {
					t.Fatalf("setup: %v", err)
				}
			}
		}).
		When("the reviewer posts {posts} with summary {summary} and the drafted comments", func(s *brine.Step) {
			d := w.compose(key)
			if _, err := w.post(key, review.PostInput{Event: s.Str("posts"), Body: s.Str("summary"), Comments: d.Comments}); err != nil {
				t.Fatalf("post: %v", err)
			}
		}).
		Then("GitHub received a review with event {event} on commit {commit}", func(s *brine.Step) {
			r := w.gh.last()
			s.Equal(r.Event, s.Str("event"))
			s.Equal(r.CommitID, s.Str("commit"))
		}).
		And("it has {inline} inline comment, at {text} line {n} on side {side} with body {body}", func(s *brine.Step) {
			r := w.gh.last()
			s.Equal(len(r.Comments), s.Int("inline"))
			var c gh.ReviewComment
			if len(r.Comments) > 0 {
				c = r.Comments[0]
			}
			s.Equal(c.Path, s.Str("text"))
			s.Equal(c.Line, s.Int("n"))
			s.Equal(c.Side, s.Str("side"))
			s.Equal(c.Body, s.Str("body"))
		}).
		And("its body is {text}, a blank line, then {then}", func(s *brine.Step) {
			s.Equal(w.gh.last().Body, s.Str("text")+"\n\n"+s.Str("then"))
		}))
}

// SIGN-016: The review attaches to the read commit after the author pushed
func TestSIGN_016(t *testing.T) {
	w := newSign(t)
	var key string
	var d *review.Draft
	brine.Scenario(t, specs.SIGN_016, "af8a", brine.NewSteps().
		Given("a ready review of {text} read at commit {commit} whose every decision is accepted", func(s *brine.Step) {
			key = s.Str("text")
			w.readyAccepted(key, s.Str("commit"))
		}).
		And("GitHub now reports head {head} for {text} and the new reading has not finished", func(s *brine.Step) {
			head := s.Str("head")
			b, p := threeDecisions("d1", "d2", "d3")
			w.stage(s.Str("text"), head, b, p)
			w.hold(s.Str("text"), head)
			w.gh.setHead(s.Str("text"), head)
			w.sync()
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(key)
		}).
		Then("the warnings include {include}", func(s *brine.Step) {
			_, ok := findReason(d.Warnings, s.Str("include"))
			s.Assert(ok, fmt.Sprintf("warnings %q include %q", reasonTexts(d.Warnings), s.Str("include")))
		}).
		And("posting {posting} sends a review on commit {commit}", func(s *brine.Step) {
			_, err := w.post(key, review.PostInput{Event: s.Str("posting")})
			s.NoError(err)
			s.Equal(w.gh.last().CommitID, s.Str("commit"))
		}))
}

// SIGN-017: The reviewer's free note posts with the review
func TestSIGN_017(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	var note model.Note
	brine.Scenario(t, specs.SIGN_017, "e267", brine.NewSteps().
		Given("a ready review whose diff adds lines {n} to {n2} of {text} and whose every decision is accepted", func(s *brine.Step) {
			b := signBrief("The change.", []model.Section{section("s1", model.Judgment, "The change", s.Str("text"))},
				threeWay("d1", "s1", s.Str("text"), s.Int("n2")))
			w.ready(signKey, "aaa111", b, signPatch(signAdd{s.Str("text"), s.Int("n"), s.Int("n2")}))
			w.answerAll(signKey, "d1 accept")
		}).
		And("the reviewer added a note {note} at {text} line {n}", func(s *brine.Step) {
			note = model.Note{ID: "n1", Path: s.Str("text"), Line: s.Int("n"), Body: s.Str("note")}
			w.engine().SetNotes(signKey, []model.Note{note})
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("the draft has a comment labelled {labelled} at {text} line {n} with body {body}", func(s *brine.Step) {
			var found *review.DraftComment
			for i, c := range d.Comments {
				if c.Path == s.Str("text") && c.Line == s.Int("n") && c.Body == s.Str("body") {
					found = &d.Comments[i]
				}
			}
			s.Assert(found != nil, fmt.Sprintf("draft comments %+v have the note", d.Comments))
			if found != nil {
				s.Equal(found.Label, s.Str("labelled"))
			}
		}).
		And("that comment is inline {inline}", func(s *brine.Step) {
			inline := "missing"
			for _, c := range d.Comments {
				if c.Path == note.Path && c.Line == note.Line && c.Body == note.Body {
					inline = boolText(c.Inline)
				}
			}
			s.Equal(inline, s.Str("inline"))
		}))
}

// SIGN-018: An empty comment review
func TestSIGN_018(t *testing.T) {
	w := newSign(t)
	var err error
	brine.Scenario(t, specs.SIGN_018, "66f5", brine.NewSteps().
		Given("a ready review whose brief has three-way decisions {decisions}, {text} and {text2}", func(s *brine.Step) {
			w.readyThree(signKey, s.Str("decisions"), s.Str("text"), s.Str("text2"))
		}).
		And("the reviewer answered {answered}", func(s *brine.Step) {
			w.answerAll(signKey, s.Str("answered"))
		}).
		When("the reviewer posts {posts} with an empty summary and no comments", func(s *brine.Step) {
			_, err = w.post(signKey, review.PostInput{Event: s.Str("posts")})
		}).
		Then("the post fails with {text}", func(s *brine.Step) {
			s.Assert(err != nil, "the post failed")
			if err != nil {
				s.Contains(err.Error(), s.Str("text"))
			}
		}))
}

// SIGN-019: A bare Approve
func TestSIGN_019(t *testing.T) {
	w := newSign(t)
	var err error
	brine.Scenario(t, specs.SIGN_019, "6d69", brine.NewSteps().
		Given("a ready review whose brief has three-way decisions {decisions}, {text} and {text2}", func(s *brine.Step) {
			w.readyThree(signKey, s.Str("decisions"), s.Str("text"), s.Str("text2"))
		}).
		And("the reviewer answered {answered} on all three", func(s *brine.Step) {
			opt := s.Str("answered")
			w.answerAll(signKey, "d1 "+opt+", d2 "+opt+", d3 "+opt)
		}).
		When("the reviewer posts {posts} with an empty summary and no comments", func(s *brine.Step) {
			_, err = w.post(signKey, review.PostInput{Event: s.Str("posts")})
		}).
		Then("GitHub received a review with event {event} and body {body}", func(s *brine.Step) {
			s.NoError(err)
			r := w.gh.reviews()
			s.Equal(len(r), 1)
			last := w.gh.last()
			s.Equal(last.Event, s.Str("event"))
			s.Equal(last.Body, s.Str("body"))
		}))
}

// ---------------------------------------------------------------------------
// R10-R12: the receipt and the warnings
// ---------------------------------------------------------------------------

func receiptLine(d *review.Draft, section string) (review.ReceiptLine, bool) {
	for _, l := range d.Receipt {
		if l.Section == section {
			return l, true
		}
	}
	return review.ReceiptLine{}, false
}

// SIGN-020: Who covered a section
func TestSIGN_020(t *testing.T) {
	brine.ScenarioRows(t, specs.SIGN_020, "a226", func(row *brine.RowSpec) *brine.Steps {
		w := newSign(t)
		var d *review.Draft
		var sec string
		return brine.NewSteps().
			Given("a ready review with a {kind} section {section}", func(s *brine.Step) {
				sec = s.Str("section")
				b := signBrief("The change.", []model.Section{section(sec, s.Str("kind"), "The change", "src/a.go")})
				w.ready(signKey, "aaa111", b, signPatch(signAdd{"src/a.go", 1, 30}))
			}).
			And("the reviewer spent {seconds} seconds on it and {audited} spot-checked it", func(s *brine.Step) {
				if n := s.Int("seconds"); n > 0 {
					w.engine().AddTime(signKey, sec, n)
				}
				switch s.Str("audited") {
				case "has":
					w.engine().Audit(signKey, sec, true)
				case "not":
				default:
					t.Fatalf("setup: audited %q", s.Str("audited"))
				}
			}).
			When("the draft is composed", func(s *brine.Step) {
				d = w.compose(signKey)
			}).
			Then("the receipt says {says} is covered by {covered}", func(s *brine.Step) {
				l, _ := receiptLine(d, s.Str("says"))
				s.Equal(l.Covered, s.Str("covered"))
			})
	})
}

// SIGN-021: Time on a decision counts toward its section
func TestSIGN_021(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	brine.Scenario(t, specs.SIGN_021, "ebc2", brine.NewSteps().
		Given("a ready review with a judgment section {section} titled {titled} of {changed} changed lines, and a decision {decision} in it", func(s *brine.Step) {
			sec := s.Str("section")
			b := signBrief("The change.", []model.Section{section(sec, model.Judgment, s.Str("titled"), "src/a.go")},
				threeWay(s.Str("decision"), sec, "src/a.go", 3))
			w.ready(signKey, "aaa111", b, signPatch(signAdd{"src/a.go", 1, s.Int("changed")}))
		}).
		And("the reviewer spent {seconds} seconds on {text} and {seconds2} seconds on {text2}", func(s *brine.Step) {
			w.engine().AddTime(signKey, s.Str("text"), s.Int("seconds"))
			w.engine().AddTime(signKey, s.Str("text2"), s.Int("seconds2"))
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("the receipt line for {text} has {seconds} seconds", func(s *brine.Step) {
			l, _ := receiptLine(d, s.Str("text"))
			s.Equal(l.Seconds, s.Int("seconds"))
		}).
		And("the receipt markdown contains {contains}", func(s *brine.Step) {
			s.Contains(d.ReceiptMarkdown, s.Str("contains"))
		}))
}

// SIGN-022: The receipt's closing line
func TestSIGN_022(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	brine.Scenario(t, specs.SIGN_022, "7391", brine.NewSteps().
		Given("a ready review prepared by agent {agent} on model {model} whose brief has {proved} proved claims and {contradicted} contradicted claim", func(s *brine.Step) {
			w.agent, w.model = s.Str("agent"), s.Str("model")
			b, p := threeDecisions("d1")
			b.Claims = nil
			for i := 0; i < s.Int("proved"); i++ {
				b.Claims = append(b.Claims, model.Claim{ID: fmt.Sprintf("p%d", i+1), Text: "It holds.", Status: model.Proved, Evidence: "Ran it."})
			}
			for i := 0; i < s.Int("contradicted"); i++ {
				b.Claims = append(b.Claims, model.Claim{ID: fmt.Sprintf("x%d", i+1), Text: "It retries safely.", Status: model.Contradicted, Evidence: "A probe failed.", Decision: "d1"})
			}
			w.ready(signKey, "aaa111", b, p)
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("the receipt markdown starts with a folded section titled {titled}", func(s *brine.Step) {
			md := strings.TrimSpace(d.ReceiptMarkdown)
			s.Assert(strings.HasPrefix(md, "<details>"), fmt.Sprintf("receipt %q starts folded", md))
			titles := foldedTitles(md)
			first := ""
			if len(titles) > 0 {
				first = titles[0]
			}
			s.Equal(first, s.Str("titled"))
		}).
		And("it contains {contains}", func(s *brine.Step) {
			s.Contains(d.ReceiptMarkdown, s.Str("contains"))
		}))
}

// SIGN-023: Including the receipt
func TestSIGN_023(t *testing.T) {
	brine.ScenarioRows(t, specs.SIGN_023, "2012", func(row *brine.RowSpec) *brine.Steps {
		w := newSign(t)
		var receipt, summary string
		var withReceipt bool
		return brine.NewSteps().
			Given("a ready review whose every decision is accepted", func(s *brine.Step) {
				w.readyAccepted(signKey, "aaa111")
			}).
			When("the reviewer posts {posts} with summary {summary} and receipt {receipt}", func(s *brine.Step) {
				summary = s.Str("summary")
				withReceipt = s.Str("receipt") == "on"
				receipt = w.compose(signKey).ReceiptMarkdown
				if _, err := w.post(signKey, review.PostInput{Event: s.Str("posts"), Body: summary, Receipt: withReceipt}); err != nil {
					t.Fatalf("post: %v", err)
				}
			}).
			Then("the posted body is {body}", func(s *brine.Step) {
				// The column is either the summary itself, or the summary
				// "followed by a blank line and the receipt markdown".
				want := s.Str("body")
				const tail = " followed by a blank line and the receipt markdown"
				if strings.HasSuffix(want, tail) {
					want = strings.TrimSuffix(want, tail) + "\n\n" + receipt
				}
				s.Assert(receipt != "", "the receipt has markdown")
				s.Equal(w.gh.last().Body, want)
			})
	})
}

func mechanicalBrief(mech ...string) (*model.Brief, string) {
	secs := []model.Section{section("s1", model.Judgment, "The change", "src/a.go")}
	adds := []signAdd{{"src/a.go", 1, 30}}
	for i, id := range mech {
		p := fmt.Sprintf("gen/file%d.go", i+1)
		secs = append(secs, section(id, model.Mechanical, "Generated "+id, p))
		adds = append(adds, signAdd{p, 1, 10})
	}
	return signBrief("The change.", secs, threeWay("d1", "s1", "src/a.go", 5)), signPatch(adds...)
}

// SIGN-024: Mechanical sections nobody spot-checked
func TestSIGN_024(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	var warn review.Reason
	brine.Scenario(t, specs.SIGN_024, "d887", brine.NewSteps().
		Given("a ready review with mechanical sections {sections} and {text}, neither spot-checked, and every decision accepted", func(s *brine.Step) {
			b, p := mechanicalBrief(s.Str("sections"), s.Str("text"))
			w.ready(signKey, "aaa111", b, p)
			w.answerAll(signKey, "d1 accept")
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("the warnings include {include}", func(s *brine.Step) {
			var ok bool
			warn, ok = findReason(d.Warnings, s.Str("include"))
			s.Assert(ok, fmt.Sprintf("warnings %q include %q", reasonTexts(d.Warnings), s.Str("include")))
		}).
		And("that warning leads to section {section}", func(s *brine.Step) {
			s.Equal(warn.Section, s.Str("section"))
		}).
		And("there are {locks} locks", func(s *brine.Step) {
			s.Equal(len(d.Locks), s.Int("locks"))
		}))
}

// SIGN-025: One spot-check clears the warning
func TestSIGN_025(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	brine.Scenario(t, specs.SIGN_025, "8196", brine.NewSteps().
		Given("a ready review with mechanical sections {sections} and {text} and every decision accepted", func(s *brine.Step) {
			b, p := mechanicalBrief(s.Str("sections"), s.Str("text"))
			w.ready(signKey, "aaa111", b, p)
			w.answerAll(signKey, "d1 accept")
		}).
		And("the reviewer spot-checked {spotchecked}", func(s *brine.Step) {
			w.engine().Audit(signKey, s.Str("spotchecked"), true)
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("the warnings do not include {include}", func(s *brine.Step) {
			_, found := findReason(d.Warnings, s.Str("include"))
			s.Assert(!found, fmt.Sprintf("warnings %q do not include %q", reasonTexts(d.Warnings), s.Str("include")))
		}))
}

// SIGN-026: Risks nothing looked at
func TestSIGN_026(t *testing.T) {
	w := newSign(t)
	var d *review.Draft
	brine.Scenario(t, specs.SIGN_026, "a67c", brine.NewSteps().
		Given("a ready review whose brief lists as uncovered {uncovered} and {text}", func(s *brine.Step) {
			b, p := threeDecisions("d1")
			b.Uncovered = []string{s.Str("uncovered"), s.Str("text")}
			w.ready(signKey, "aaa111", b, p)
		}).
		When("the draft is composed", func(s *brine.Step) {
			d = w.compose(signKey)
		}).
		Then("the warnings include {include}", func(s *brine.Step) {
			_, ok := findReason(d.Warnings, s.Str("include"))
			s.Assert(ok, fmt.Sprintf("warnings %q include %q", reasonTexts(d.Warnings), s.Str("include")))
		}))
}

// ---------------------------------------------------------------------------
// R13-R14: after posting
// ---------------------------------------------------------------------------

// SIGN-027: Posting marks the review
func TestSIGN_027(t *testing.T) {
	w := newSign(t)
	var key string
	brine.Scenario(t, specs.SIGN_027, "2fe5", brine.NewSteps().
		Given("a ready review of {text} read at commit {commit} whose every decision is accepted", func(s *brine.Step) {
			key = s.Str("text")
			w.readyAccepted(key, s.Str("commit"))
		}).
		When("the reviewer posts {posts} and GitHub answers with link {link}", func(s *brine.Step) {
			w.gh.mu.Lock()
			w.gh.url = s.Str("link")
			w.gh.mu.Unlock()
			if _, err := w.post(key, review.PostInput{Event: s.Str("posts")}); err != nil {
				t.Fatalf("post: %v", err)
			}
		}).
		Then("the review's status is {text}", func(s *brine.Step) {
			s.Equal(w.view(key).Status, s.Str("text"))
		}).
		And("it records verdict {verdict}, link {link} and commit {commit}", func(s *brine.Step) {
			p := w.view(key).Posted
			s.Assert(p != nil, "the review has a posted record")
			if p == nil {
				p = &model.Posted{}
			}
			s.Equal(p.Event, s.Str("verdict"))
			s.Equal(p.URL, s.Str("link"))
			s.Equal(p.SHA, s.Str("commit"))
		}).
		And("its queue lane is {text}", func(s *brine.Step) {
			s.Equal(w.summary(key).Lane, s.Str("text"))
		}))
}

// SIGN-028: Changing an answer after posting
func TestSIGN_028(t *testing.T) {
	w := newSign(t)
	var key string
	brine.Scenario(t, specs.SIGN_028, "ebb4", brine.NewSteps().
		Given("a review of {text} that was posted", func(s *brine.Step) {
			key = s.Str("text")
			w.readyAccepted(key, "aaa111")
			if _, err := w.post(key, review.PostInput{Event: "APPROVE"}); err != nil {
				t.Fatalf("setup: post: %v", err)
			}
			if st := w.view(key).Status; st != "posted" {
				t.Fatalf("setup: status after posting is %q", st)
			}
		}).
		When("the reviewer answers decision {decision} with option {option}", func(s *brine.Step) {
			if err := w.answer(key, s.Str("decision"), s.Str("option"), ""); err != nil {
				t.Fatalf("answer: %v", err)
			}
		}).
		Then("the review's status is {text}", func(s *brine.Step) {
			s.Equal(w.view(key).Status, s.Str("text"))
		}))
}

// SIGN-029: A failed post leaves the review as it was
func TestSIGN_029(t *testing.T) {
	w := newSign(t)
	var err error
	brine.Scenario(t, specs.SIGN_029, "e8d0", brine.NewSteps().
		Given("a ready review whose every decision is accepted", func(s *brine.Step) {
			w.readyAccepted(signKey, "aaa111")
		}).
		And("GitHub refuses the review with {text}", func(s *brine.Step) {
			w.gh.mu.Lock()
			w.gh.postErr = errors.New(s.Str("text"))
			w.gh.mu.Unlock()
		}).
		When("the reviewer posts {posts}", func(s *brine.Step) {
			_, err = w.post(signKey, review.PostInput{Event: s.Str("posts")})
		}).
		Then("the post fails with {text}", func(s *brine.Step) {
			s.Assert(err != nil, "the post failed")
			if err != nil {
				s.Contains(err.Error(), s.Str("text"))
			}
		}).
		And("the review's status is {text}", func(s *brine.Step) {
			s.Equal(w.view(signKey).Status, s.Str("text"))
		}))
}

// SIGN-030: Read and skipped sections
func TestSIGN_030(t *testing.T) {
	w := newSign(t)
	var key string
	brine.Scenario(t, specs.SIGN_030, "707c", brine.NewSteps().
		Given("a ready review of {text} with a judgment section on {text2}, an unread skim section on {text3}, and a spot-checked mechanical section on {text4}", func(s *brine.Step) {
			key = s.Str("text")
			b := signBrief("The change.", []model.Section{
				section("s1", model.Judgment, "Delivery", s.Str("text2")),
				section("s2", model.Skim, "Dashboard", s.Str("text3")),
				section("s3", model.Mechanical, "Readme", s.Str("text4")),
			})
			w.ready(key, "aaa111", b, signPatch(signAdd{s.Str("text2"), 1, 10}, signAdd{s.Str("text3"), 1, 10}, signAdd{s.Str("text4"), 1, 10}))
			w.engine().Audit(key, "s3", true)
		}).
		And("the reviewer's map has no entry for {text}", func(s *brine.Step) {
			if _, ok := review.LoadMap(w.home)[s.Str("text")]; ok {
				t.Fatalf("setup: the map already has %s", s.Str("text"))
			}
		}).
		When("the reviewer posts {posts} with summary {summary}", func(s *brine.Step) {
			if _, err := w.post(key, review.PostInput{Event: s.Str("posts"), Body: s.Str("summary")}); err != nil {
				t.Fatalf("post: %v", err)
			}
		}).
		Then("the map of {text} has areas {areas}", func(s *brine.Step) {
			var areas []string
			for a := range review.LoadMap(w.home)[s.Str("text")] {
				areas = append(areas, a)
			}
			sort.Strings(areas)
			s.Equal(strings.Join(areas, ", "), s.Str("areas"))
		}).
		And("area {area} has {review} review", func(s *brine.Step) {
			s.Equal(review.LoadMap(w.home)["acme/api"][s.Str("area")].Reviews, s.Int("review"))
		}))
}

// SIGN-031: The area a file belongs to
func TestSIGN_031(t *testing.T) {
	brine.ScenarioRows(t, specs.SIGN_031, "b3c0", func(row *brine.RowSpec) *brine.Steps {
		var path, area string
		return brine.NewSteps().
			Given("the file {path}", func(s *brine.Step) {
				path = s.Str("path")
			}).
			When("its area is named", func(s *brine.Step) {
				area = review.Area(path)
			}).
			Then("the area is {area}", func(s *brine.Step) {
				s.Equal(area, s.Str("area"))
			})
	})
}

// ---------------------------------------------------------------------------
// R15-R16: reading again after a push
// ---------------------------------------------------------------------------

// SIGN-032: A push queues a new reading
func TestSIGN_032(t *testing.T) {
	w := newSign(t)
	var key string
	brine.Scenario(t, specs.SIGN_032, "c617", brine.NewSteps().
		Given("a review of {text} read at commit {commit} and posted", func(s *brine.Step) {
			key = s.Str("text")
			w.readyAccepted(key, s.Str("commit"))
			if _, err := w.post(key, review.PostInput{Event: "APPROVE"}); err != nil {
				t.Fatalf("setup: post: %v", err)
			}
		}).
		When("GitHub next reports head {head} for {text}", func(s *brine.Step) {
			// The workers are stopped first, so the new reading stays queued.
			w.stop()
			b, p := threeDecisions("d1", "d2", "d3")
			w.stage(s.Str("text"), s.Str("head"), b, p)
			w.gh.setHead(s.Str("text"), s.Str("head"))
			w.sync()
		}).
		Then("the review's status becomes {becomes} and its posted record is cleared", func(s *brine.Step) {
			v := w.view(key)
			s.Equal(v.Status, s.Str("becomes"))
			s.Assert(v.Posted == nil, "the posted record is cleared")
		}).
		And("its queue row says pushed {pushed}", func(s *brine.Step) {
			s.Equal(boolText(w.summary(key).Pushed), s.Str("pushed"))
		}))
}

// findAnswer looks anywhere in v for an "answers" object giving decision
// the option.
func findAnswer(v any, decision, option string) bool {
	switch x := v.(type) {
	case map[string]any:
		if as, ok := x["answers"].(map[string]any); ok {
			if a, ok := as[decision].(map[string]any); ok && a["option"] == option {
				return true
			}
		}
		for _, c := range x {
			if findAnswer(c, decision, option) {
				return true
			}
		}
	case []any:
		for _, c := range x {
			if findAnswer(c, decision, option) {
				return true
			}
		}
	}
	return false
}

// findBrief looks anywhere in v for a brief with this summary.
func findBrief(v any, summary string) bool {
	switch x := v.(type) {
	case map[string]any:
		if x["summary"] == summary {
			if _, ok := x["decisions"]; ok {
				return true
			}
		}
		for _, c := range x {
			if findBrief(c, summary) {
				return true
			}
		}
	case []any:
		for _, c := range x {
			if findBrief(c, summary) {
				return true
			}
		}
	}
	return false
}

// SIGN-033: The earlier reading goes to the agent
func TestSIGN_033(t *testing.T) {
	w := newSign(t)
	var key, head string
	const earlier = "The first reading of the change."
	brine.Scenario(t, specs.SIGN_033, "ed6f", brine.NewSteps().
		Given("a ready review of {text} read at commit {commit} with decision {decision} answered {answered}", func(s *brine.Step) {
			key = s.Str("text")
			b, p := threeDecisions(s.Str("decision"))
			b.Summary = earlier
			w.ready(key, s.Str("commit"), b, p)
			if err := w.answer(key, s.Str("decision"), s.Str("answered"), ""); err != nil {
				t.Fatalf("setup: %v", err)
			}
		}).
		When("GitHub next reports head {head} and the agent reads it", func(s *brine.Step) {
			head = s.Str("head")
			b, p := threeDecisions("d1")
			b.Summary = "The second reading."
			b.Since = &model.Since{Summary: "Nothing much.", Resolved: []string{}, New: []string{}}
			w.stage(key, head, b, p)
			w.gh.setHead(key, head)
			w.sync()
			w.waitReady(key, head)
		}).
		Then("the agent's workspace has {has} holding the earlier brief and the answer {answer} for {text}", func(s *brine.Step) {
			w.prep.mu.Lock()
			ws := w.prep.ws[key+"@"+head]
			w.prep.mu.Unlock()
			raw, err := os.ReadFile(filepath.Join(ws.Dir, s.Str("has")))
			s.NoError(err)
			var doc any
			s.NoError(json.Unmarshal(raw, &doc))
			s.Assert(findBrief(doc, earlier), "it holds the earlier brief")
			s.Assert(findAnswer(doc, s.Str("text"), s.Str("answer")), fmt.Sprintf("it holds answer %q for %q: %s", s.Str("answer"), s.Str("text"), raw))
		}))
}

// SIGN-034: The same head is not read again
func TestSIGN_034(t *testing.T) {
	w := newSign(t)
	var key string
	brine.Scenario(t, specs.SIGN_034, "e38c", brine.NewSteps().
		Given("a ready review of {text} read at commit {commit} with decision {decision} answered {answered}", func(s *brine.Step) {
			key = s.Str("text")
			b, p := threeDecisions(s.Str("decision"))
			w.ready(key, s.Str("commit"), b, p)
			if err := w.answer(key, s.Str("decision"), s.Str("answered"), ""); err != nil {
				t.Fatalf("setup: %v", err)
			}
		}).
		When("GitHub next reports head {head} for {text}", func(s *brine.Step) {
			w.gh.setHead(s.Str("text"), s.Str("head"))
			w.sync()
			time.Sleep(200 * time.Millisecond)
		}).
		Then("the review's status stays {stays}", func(s *brine.Step) {
			s.Equal(w.view(key).Status, s.Str("stays"))
		}))
}

// SIGN-035: Answers that still stand carry over
func TestSIGN_035(t *testing.T) {
	w := newSign(t)
	var key string
	var v *review.View
	brine.Scenario(t, specs.SIGN_035, "d998", brine.NewSteps().
		Given("a ready review of {text} read at commit {commit} with {text2} answered {answered} with comment {comment}, {text3} answered {answered2} and {text4} answered {answered3}", func(s *brine.Step) {
			key = s.Str("text")
			b, p := threeDecisions(s.Str("text2"), s.Str("text3"), s.Str("text4"))
			w.ready(key, s.Str("commit"), b, p)
			for _, a := range [][3]string{{s.Str("text2"), s.Str("answered"), s.Str("comment")}, {s.Str("text3"), s.Str("answered2"), ""}, {s.Str("text4"), s.Str("answered3"), ""}} {
				if err := w.answer(key, a[0], a[1], a[2]); err != nil {
					t.Fatalf("setup: %v", err)
				}
			}
		}).
		When("the author pushes {pushes} and the new brief has three-way decision {decision}, decision {decision2} offering only {only} and {text}, and a new decision {decision3}", func(s *brine.Step) {
			head := s.Str("pushes")
			d2 := threeWay(s.Str("decision2"), "s1", "src/a.go", 10)
			d2.Options = []model.Option{
				{ID: s.Str("only"), Label: "Fix it", Detail: "Must change.", Effect: model.Blocking, Comment: "Please fix this."},
				{ID: s.Str("text"), Label: "Skip it", Detail: "Fine as it is.", Effect: model.Accept},
			}
			b := signBrief("The second reading.", []model.Section{section("s1", model.Judgment, "The change", "src/a.go")},
				threeWay(s.Str("decision"), "s1", "src/a.go", 5), d2, threeWay(s.Str("decision3"), "s1", "src/a.go", 20))
			b.Since = &model.Since{Summary: "Adds a key.", Resolved: []string{"d3"}, New: []string{s.Str("decision3")}}
			w.stage(key, head, b, signPatch(signAdd{"src/a.go", 1, 30}))
			w.gh.setHead(key, head)
			w.sync()
			w.waitReady(key, head)
			v = w.view(key)
		}).
		Then("the review is {text} at commit {commit}", func(s *brine.Step) {
			s.Equal(v.Status, s.Str("text"))
			s.Equal(v.ReadSHA, s.Str("commit"))
		}).
		And("its answers are {are}", func(s *brine.Step) {
			s.Equal(answersText(v.Answers), s.Str("are"))
		}).
		And("the answer for {text} keeps comment {comment}", func(s *brine.Step) {
			s.Equal(v.Answers[s.Str("text")].Comment, s.Str("comment"))
		}))
}

// SIGN-036: What changed since the last reading
func TestSIGN_036(t *testing.T) {
	w := newSign(t)
	var key string
	var v *review.View
	brine.Scenario(t, specs.SIGN_036, "4123", brine.NewSteps().
		Given("a ready review of {text} read at commit {commit} with decisions {decisions} and {text2}", func(s *brine.Step) {
			key = s.Str("text")
			b, p := threeDecisions(s.Str("decisions"), s.Str("text2"))
			w.ready(key, s.Str("commit"), b, p)
		}).
		When("the author pushes {pushes} and the new brief says since the last reading {reading}, resolved {resolved} and new {text}", func(s *brine.Step) {
			head := s.Str("pushes")
			b := signBrief("The second reading.", []model.Section{section("s1", model.Judgment, "The change", "src/a.go")},
				threeWay("d2", "s1", "src/a.go", 10), threeWay(s.Str("text"), "s1", "src/a.go", 20))
			b.Since = &model.Since{Summary: s.Str("reading"), Resolved: []string{s.Str("resolved")}, New: []string{s.Str("text")}}
			w.stage(key, head, b, signPatch(signAdd{"src/a.go", 1, 30}))
			w.gh.setHead(key, head)
			w.sync()
			v = w.waitReady(key, head)
		}).
		Then("the review's what-changed summary is {text}", func(s *brine.Step) {
			s.Assert(v.Brief != nil && v.Brief.Since != nil, "the brief says what changed")
			if v.Brief != nil && v.Brief.Since != nil {
				s.Equal(v.Brief.Since.Summary, s.Str("text"))
			}
		}).
		And("it lists resolved {resolved} and new {text}", func(s *brine.Step) {
			var since model.Since
			if v.Brief != nil && v.Brief.Since != nil {
				since = *v.Brief.Since
			}
			s.Equal(strings.Join(since.Resolved, ", "), s.Str("resolved"))
			s.Equal(strings.Join(since.New, ", "), s.Str("text"))
		}).
		And("its queue row says re-read {reread}", func(s *brine.Step) {
			s.Equal(boolText(w.summary(key).Reread), s.Str("reread"))
		}))
}

// SIGN-037: Reread by hand keeps answers
func TestSIGN_037(t *testing.T) {
	w := newSign(t)
	var key string
	var v *review.View
	brine.Scenario(t, specs.SIGN_037, "c21f", brine.NewSteps().
		Given("a ready review of {text} with {text2} answered {answered}", func(s *brine.Step) {
			key = s.Str("text")
			b, p := threeDecisions(s.Str("text2"))
			w.ready(key, "aaa111", b, p)
			if err := w.answer(key, s.Str("text2"), s.Str("answered"), ""); err != nil {
				t.Fatalf("setup: %v", err)
			}
		}).
		When("the reviewer asks to read it again and the new brief still has three-way decision {decision}", func(s *brine.Step) {
			b, p := threeDecisions(s.Str("decision"))
			b.Summary = "The second reading."
			w.stage(key, "aaa111", b, p)
			if err := w.engine().Reread(key); err != nil {
				t.Fatalf("reread: %v", err)
			}
			v = w.waitView(key, "read again", func(v *review.View) bool {
				if v.Status == "failed" {
					t.Fatalf("setup: the reread failed: %s", v.Error)
				}
				return v.Status == "ready" && v.Brief != nil && v.Brief.Summary == "The second reading."
			})
		}).
		Then("the review is {text} with answer {answer} for {text2}", func(s *brine.Step) {
			s.Equal(v.Status, s.Str("text"))
			s.Equal(v.Answers[s.Str("text2")].Option, s.Str("answer"))
		}))
}

// ---------------------------------------------------------------------------
// R17-R18: the lifecycle, the queue and events
// ---------------------------------------------------------------------------

// laneBrief is a brief with decisions decisions and need changed lines in
// judgment sections, plus a skim section so the diff is never empty.
func laneBrief(decisions, need int) (*model.Brief, string) {
	secs := []model.Section{section("s2", model.Skim, "Docs", "docs/b.md")}
	adds := []signAdd{{"docs/b.md", 1, 5}}
	var decs []model.Decision
	if need > 0 {
		secs = append([]model.Section{section("s1", model.Judgment, "The change", "src/a.go")}, secs...)
		adds = append(adds, signAdd{"src/a.go", 1, need})
		for i := 0; i < decisions; i++ {
			decs = append(decs, threeWay(fmt.Sprintf("d%d", i+1), "s1", "src/a.go", i+1))
		}
	}
	return signBrief("The change.", secs, decs...), signPatch(adds...)
}

// SIGN-038: The lane of a review
func TestSIGN_038(t *testing.T) {
	brine.ScenarioRows(t, specs.SIGN_038, "2f45", func(row *brine.RowSpec) *brine.Steps {
		w := newSign(t)
		var lane string
		return brine.NewSteps().
			Given("a review with status {status}, {decisions} decisions and {need} changed lines in judgment sections", func(s *brine.Step) {
				b, p := laneBrief(s.Int("decisions"), s.Int("need"))
				switch st := s.Str("status"); st {
				case "queued":
					// Listed but never picked up: no workers run.
					w.add(signKey, "aaa111", b, p)
					w.sync()
					w.waitView(signKey, "queued", func(v *review.View) bool { return v.Status == "queued" })
				case "reading":
					w.add(signKey, "aaa111", b, p)
					w.hold(signKey, "aaa111")
					w.start()
					w.waitView(signKey, "reading", func(v *review.View) bool { return v.Status == "reading" })
				case "failed":
					w.add(signKey, "aaa111", b, p)
					w.prep.mu.Lock()
					w.prep.fail[signKey] = errors.New("could not check out the pull request")
					w.prep.mu.Unlock()
					w.start()
					w.waitView(signKey, "failed", func(v *review.View) bool { return v.Status == "failed" })
				case "ready":
					w.ready(signKey, "aaa111", b, p)
				case "posted":
					v := w.ready(signKey, "aaa111", b, p)
					for _, d := range v.Brief.Decisions {
						if err := w.answer(signKey, d.ID, "accept", ""); err != nil {
							t.Fatalf("setup: %v", err)
						}
					}
					if _, err := w.post(signKey, review.PostInput{Event: "APPROVE"}); err != nil {
						t.Fatalf("setup: post: %v", err)
					}
				default:
					t.Fatalf("setup: status %q", st)
				}
			}).
			When("the queue is listed", func(s *brine.Step) {
				lane = w.summary(signKey).Lane
			}).
			Then("its lane is {lane}", func(s *brine.Step) {
				s.Equal(lane, s.Str("lane"))
			})
	})
}

// SIGN-039: The queue leads with the lane that needs judgment
func TestSIGN_039(t *testing.T) {
	w := newSign(t)
	var order string
	brine.Scenario(t, specs.SIGN_039, "411d", brine.NewSteps().
		Given("ready reviews {reviews} in lane {lane}, {text} in lane {lane2} and {text2} in lane {lane3}, and {text3} posted", func(s *brine.Step) {
			// Briefs that put a review in each lane, as SIGN-038 sets them.
			byLane := map[string][2]int{"judgment": {2, 40}, "skim": {0, 40}, "clear": {0, 0}}
			for _, kl := range [][2]string{{s.Str("reviews"), s.Str("lane")}, {s.Str("text"), s.Str("lane2")}, {s.Str("text2"), s.Str("lane3")}, {s.Str("text3"), "judgment"}} {
				shape, ok := byLane[kl[1]]
				if !ok {
					t.Fatalf("setup: lane %q", kl[1])
				}
				b, p := laneBrief(shape[0], shape[1])
				w.ready(kl[0], "aaa111", b, p)
			}
			posted := s.Str("text3")
			w.answerAll(posted, "d1 accept, d2 accept")
			if _, err := w.post(posted, review.PostInput{Event: "APPROVE"}); err != nil {
				t.Fatalf("setup: post: %v", err)
			}
		}).
		When("the queue is listed", func(s *brine.Step) {
			var keys []string
			for _, r := range w.engine().List().Reviews {
				keys = append(keys, r.Key)
			}
			order = strings.Join(keys, ", ")
		}).
		Then("the order is {text}", func(s *brine.Step) {
			s.Equal(order, s.Str("text"))
		}))
}

// signStateFile finds the saved state file of a review.
func (w *signWorld) signStateFile(key string) string {
	w.t.Helper()
	files, _ := filepath.Glob(filepath.Join(w.home, "state", "*.json"))
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var r model.Review
		if json.Unmarshal(raw, &r) == nil && r.PR.Key() == key {
			return f
		}
	}
	w.t.Fatalf("setup: no saved state for %s among %v", key, files)
	return ""
}

// SIGN-040: A reading cut off by quitting starts over
func TestSIGN_040(t *testing.T) {
	w := newSign(t)
	var key string
	var again *review.Engine
	brine.Scenario(t, specs.SIGN_040, "91b1", brine.NewSteps().
		Given("Docket's saved state has review {review} with status {status} and activity {activity}", func(s *brine.Step) {
			key = s.Str("review")
			b, p := threeDecisions("d1")
			w.ready(key, "aaa111", b, p)
			w.stop()
			f := w.signStateFile(key)
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			doc["status"] = s.Str("status")
			doc["activity"] = s.Str("activity")
			raw, _ = json.Marshal(doc)
			if err := os.WriteFile(f, raw, 0o644); err != nil {
				t.Fatal(err)
			}
		}).
		When("Docket starts again", func(s *brine.Step) {
			again = review.New(w.home, w.gh, w.prep, w.rs)
		}).
		Then("the review's status is {text} and its activity is {text2}", func(s *brine.Step) {
			v, ok := again.Get(key)
			s.Assert(ok, "the review is still there")
			if ok {
				s.Equal(v.Status, s.Str("text"))
				s.Equal(v.Activity, s.Str("text2"))
			}
		}))
}

// SIGN-041: A failed first reading is retried at the next sync
func TestSIGN_041(t *testing.T) {
	w := newSign(t)
	var key string
	brine.Scenario(t, specs.SIGN_041, "9f27", brine.NewSteps().
		Given("review {review} failed with {text} before any brief", func(s *brine.Step) {
			key = s.Str("review")
			b, p := threeDecisions("d1")
			w.add(key, "aaa111", b, p)
			w.prep.mu.Lock()
			w.prep.fail[key] = errors.New(s.Str("text"))
			w.prep.mu.Unlock()
			w.start()
			w.waitView(key, "failed", func(v *review.View) bool { return v.Status == "failed" })
		}).
		When("GitHub next reports it waiting on the reviewer", func(s *brine.Step) {
			// The workers are stopped first, so the new reading stays queued.
			w.stop()
			w.sync()
		}).
		Then("the review's status becomes {becomes} and its error is {text}", func(s *brine.Step) {
			v := w.view(key)
			s.Equal(v.Status, s.Str("becomes"))
			s.Equal(v.Error, s.Str("text"))
		}))
}

// SIGN-042: Answering a decision sends an event
func TestSIGN_042(t *testing.T) {
	w := newSign(t)
	var key string
	var events <-chan review.Event
	brine.Scenario(t, specs.SIGN_042, "2b92", brine.NewSteps().
		Given("a window subscribed to events and a ready review of {text}", func(s *brine.Step) {
			key = s.Str("text")
			b, p := threeDecisions("d1")
			w.ready(key, "aaa111", b, p)
			ch, stop := w.engine().Hub.Subscribe()
			t.Cleanup(stop)
			events = ch
			// Let what the reading itself sent go by.
			for drained := false; !drained; {
				select {
				case <-events:
				case <-time.After(300 * time.Millisecond):
					drained = true
				}
			}
		}).
		When("the reviewer answers decision {decision} with option {option}", func(s *brine.Step) {
			if err := w.answer(key, s.Str("decision"), s.Str("option"), ""); err != nil {
				t.Fatalf("answer: %v", err)
			}
		}).
		Then("the window hears an event of type {text} for key {key}", func(s *brine.Step) {
			want, wantKey := s.Str("text"), s.Str("key")
			heard := false
			timeout := time.After(3 * time.Second)
			for !heard {
				select {
				case e := <-events:
					heard = e.Type == want && e.Key == wantKey
				case <-timeout:
					s.Assert(false, fmt.Sprintf("heard a %q event for %q", want, wantKey))
					return
				}
			}
			s.Assert(heard, fmt.Sprintf("heard a %q event for %q", want, wantKey))
		}))
}

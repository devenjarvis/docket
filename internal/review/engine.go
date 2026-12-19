// Package review is Docket's core loop: find the pull requests waiting on
// the user, have an agent read each one, keep the reviewer's decisions, and
// post the review they sign.
package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/gh"
	"github.com/devenjarvis/docket/internal/index"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
)

// Engine owns every review.
type Engine struct {
	Home string
	GH   gh.Client
	Prep repo.Preparer
	// Inbox, when set, watches the user's own pull requests and acts on any
	// pull request's conversation. Set it before Start.
	Inbox gh.Inbox
	// Branches, when set, gives the agent writable checkouts of the user's
	// own branches, so it can work on a pull request the user hands it. Set
	// it before Start.
	Branches repo.Brancher
	Hub      *Hub
	// Agent returns the command that starts the user's ACP agent and its
	// display name; an empty command means none is set up.
	Agent func() (command, name string)
	// RunCode reports whether the agent may execute a repository's code.
	RunCode func(repo string) bool
	// Instructions, when set, returns the user's standing instructions for
	// every session of the agent.
	Instructions func() string
	// Voice, when set, returns the user's writing voice (config.Voice) for
	// anything the agent drafts that the user posts under their own name.
	Voice func() string
	// RepoOff, when set, reports whether the user turned Docket off for a
	// repository: its pull requests are then not read, listed or worked on.
	RepoOff func(repo string) bool
	// Notify, when set, raises a desktop notification.
	Notify func(title, body, key string)
	// Notifies, when set, says whether notifications of a kind (see
	// config.Notify*) are on.
	Notifies func(kind string) bool
	// Indexer, when set, makes SCIP indexes of each pull request's base and
	// head commits before the agent reads it, for the map of the change.
	// Nil leaves the map to the import statements and a checkout's own
	// index.scip.
	Indexer *index.Indexer
	// Logf receives one line per notable event.
	Logf func(format string, args ...any)

	wg       sync.WaitGroup
	mu       sync.Mutex
	reviews  map[string]*model.Review
	diffs    map[string][]diff.File // key@sha → parsed diff
	queue    chan string
	queued   map[string]bool
	cancels  map[string]context.CancelFunc
	readSeq  map[string]uint64 // which read of a key owns its entry in cancels
	sweeping map[string]bool   // pull requests whose old checkouts a sweep is removing
	viewer   string
	syncErr  string
	lastSync time.Time
	// mine is the user's own open pull requests; nil until first loaded.
	mine     map[string]*model.Mine
	mineSeen bool
	mineErr  string
	// running holds the user's own pull requests their agent is working on.
	running map[string]bool
	runCtx  context.Context
	// snoozes is what the user put aside, by key; nil until first loaded.
	snoozes map[string]Snooze
}

// New loads saved reviews from home.
func New(home string, ghc gh.Client, prep repo.Preparer) *Engine {
	e := &Engine{
		Home: home, GH: ghc, Prep: prep, Hub: NewHub(),
		reviews: map[string]*model.Review{}, diffs: map[string][]diff.File{},
		queue: make(chan string, 256), queued: map[string]bool{}, sweeping: map[string]bool{},
		cancels: map[string]context.CancelFunc{}, running: map[string]bool{},
		RunCode: func(string) bool { return true },
		Logf:    func(string, ...any) {},
	}
	entries, _ := os.ReadDir(e.stateDir())
	for _, en := range entries {
		if !strings.HasSuffix(en.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(e.stateDir(), en.Name()))
		if err != nil {
			continue
		}
		var r model.Review
		if json.Unmarshal(b, &r) != nil || r.PR.Number == 0 {
			continue
		}
		if selfReview(b) {
			// A self-review of the user's own pull request, from a Docket
			// that had them. Their own pull requests are not read now.
			_ = os.Remove(filepath.Join(e.stateDir(), en.Name()))
			continue
		}
		fix(&r)
		// A read that was under way when the app last quit starts over.
		if r.Status == "reading" || r.Status == "queued" {
			r.Status = "queued"
			r.Activity = ""
		}
		e.reviews[r.PR.Key()] = &r
	}
	return e
}

// selfReview reports whether a saved review was a self-review, which an
// earlier Docket kept for the user's own pull requests.
func selfReview(b []byte) bool {
	var old struct {
		Self bool `json:"self"`
	}
	return json.Unmarshal(b, &old) == nil && old.Self
}

// repoOf is the owner/name part of a pull request key.
func repoOf(key string) string {
	if i := strings.LastIndexByte(key, '#'); i >= 0 {
		return key[:i]
	}
	return key
}

// numberOf is the pull request number in a key, or 0.
func numberOf(key string) int {
	n := 0
	if i := strings.LastIndexByte(key, '#'); i >= 0 {
		fmt.Sscanf(key[i+1:], "%d", &n)
	}
	return n
}

func (e *Engine) off(repo string) bool { return e.RepoOff != nil && e.RepoOff(repo) }

func (e *Engine) runsIn(repo string) bool { return e.RunCode == nil || e.RunCode(repo) }

// notify raises a notification of kind, unless the user turned that kind off.
func (e *Engine) notify(kind, title, body, key string) {
	if e.Notify == nil || (e.Notifies != nil && !e.Notifies(kind)) {
		return
	}
	e.Notify(title, body, key)
}

func fix(r *model.Review) {
	if r.Answers == nil {
		r.Answers = map[string]model.Answer{}
	}
}

func (e *Engine) stateDir() string { return filepath.Join(e.Home, "state") }

func (e *Engine) statePath(pr model.PR) string {
	return filepath.Join(e.stateDir(), fmt.Sprintf("%s__%s__%d.json", pr.Owner, pr.Repo, pr.Number))
}

// save persists r and tells the UI. The caller holds e.mu.
func (e *Engine) save(r *model.Review) {
	if err := config.WriteJSON(e.statePath(r.PR), r); err != nil {
		e.Logf("could not save %s: %v", r.PR.Key(), err)
	}
	e.Hub.Send(Event{Type: "review", Key: r.PR.Key()})
}

// Start runs the poller and the reading workers until ctx ends.
func (e *Engine) Start(ctx context.Context, workers int, poll time.Duration) {
	e.mu.Lock()
	e.runCtx = ctx
	e.mu.Unlock()
	for i := 0; i < workers; i++ {
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case key := <-e.queue:
					e.mu.Lock()
					delete(e.queued, key)
					e.mu.Unlock()
					e.read(ctx, key)
				}
			}
		}()
	}
	e.mu.Lock()
	for k, r := range e.reviews {
		if r.Status == "queued" && !heldDraft(r) {
			e.enqueueLocked(k)
		}
	}
	e.mu.Unlock()
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		_ = e.Sync(ctx)
		t := time.NewTicker(poll)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_ = e.Sync(ctx)
			}
		}
	}()
}

// Wait blocks until the goroutines Start began have returned, which they do
// once Start's context ends.
func (e *Engine) Wait() { e.wg.Wait() }

func (e *Engine) enqueueLocked(key string) {
	if e.queued[key] {
		return
	}
	select {
	case e.queue <- key:
		e.queued[key] = true
	default:
		// The queue is full. Sync queues whatever is still waiting again.
	}
}

// requeueWaiting queues every review that waits to be read and is not in the
// queue: one that found the queue full when it was first queued.
func (e *Engine) requeueWaiting() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for key, r := range e.reviews {
		if r.Status == "queued" && e.cancels[key] == nil && !heldDraft(r) {
			e.enqueueLocked(key)
		}
	}
}

// Sync asks GitHub which pull requests wait on the user and queues a read
// for each new one and each one whose author has pushed since it was read.
func (e *Engine) Sync(ctx context.Context) error {
	err := e.sync(ctx)
	if err == nil {
		e.sweep(ctx)
	}
	e.requeueWaiting()
	var mineErr error
	if err == nil {
		mineErr = e.syncMine(ctx)
	}
	e.mu.Lock()
	e.lastSync = time.Now()
	prevSync, prevMine := e.syncErr, e.mineErr
	e.syncErr, e.mineErr = "", ""
	if err != nil {
		e.syncErr = err.Error()
	}
	if mineErr != nil {
		e.mineErr = mineErr.Error()
	}
	// Log a failure when it starts or changes, not on every poll.
	if e.syncErr != "" && e.syncErr != prevSync {
		e.Logf("could not ask GitHub for pull requests to review: %s", e.syncErr)
	}
	if e.mineErr != "" && e.mineErr != prevMine {
		e.Logf("could not load your own pull requests: %s", e.mineErr)
	}
	e.mu.Unlock()
	e.Hub.Send(Event{Type: "queue"})
	return errors.Join(err, mineErr)
}

func (e *Engine) sync(ctx context.Context) error {
	if e.Viewer() == "" {
		v, err := e.GH.Viewer(ctx)
		if err != nil {
			return err
		}
		e.mu.Lock()
		e.viewer = v
		e.mu.Unlock()
	}
	list, err := e.GH.Assigned(ctx)
	if err != nil {
		return err
	}
	waiting := map[string]bool{}
	for _, found := range list {
		key := found.Key()
		if e.off(found.Owner + "/" + found.Repo) {
			continue
		}
		waiting[key] = true
		e.mu.Lock()
		cur := e.reviews[key]
		// Skip the detail call when nothing has changed since the last look,
		// unless the first reading failed: that one is tried again.
		retry := cur != nil && cur.Status == "failed" && cur.ReadSHA == ""
		fresh := cur != nil && !retry && cur.PR.HeadSHA != "" && cur.PR.UpdatedAt.Equal(found.UpdatedAt)
		e.mu.Unlock()
		if fresh {
			continue
		}
		full, err := e.GH.PR(ctx, found.Owner, found.Repo, found.Number)
		if err != nil {
			e.Logf("could not load %s: %v", key, err)
			continue
		}
		full.Why = found.Why
		e.upsert(full)
	}
	// A PR that no longer waits on the user leaves the queue, unless they
	// are partway through it or added it by hand.
	var held []model.PR
	e.mu.Lock()
	for key, r := range e.reviews {
		off := e.off(r.PR.Owner + "/" + r.PR.Repo)
		if !off && waiting[key] {
			continue
		}
		if !off && contains(r.PR.Why, "added by hand") {
			held = append(held, r.PR)
			continue
		}
		if off {
			// The user turned the repository off: everything in it goes.
			if c := e.cancels[key]; c != nil {
				c()
			}
			delete(e.reviews, key)
			_ = os.Remove(e.statePath(r.PR))
			continue
		}
		if r.Status == "posted" || len(r.Answers) == 0 {
			if c := e.cancels[key]; c != nil {
				c()
			}
			delete(e.reviews, key)
			_ = os.Remove(e.statePath(r.PR))
			continue
		}
		held = append(held, r.PR)
	}
	e.mu.Unlock()
	e.dropClosed(ctx, held, waiting)
	return nil
}

// dropClosed asks GitHub about each review the queue keeps after it left the
// search results, and removes the ones whose pull request has merged or closed.
func (e *Engine) dropClosed(ctx context.Context, held []model.PR, waiting map[string]bool) {
	for _, pr := range held {
		key := pr.Key()
		cur, err := e.GH.PR(ctx, pr.Owner, pr.Repo, pr.Number)
		if err != nil {
			e.Logf("could not check whether %s is still open: %v", key, err)
			continue
		}
		if cur.State == "" || cur.State == "open" {
			continue
		}
		e.mu.Lock()
		if r := e.reviews[key]; r != nil && !waiting[key] {
			if c := e.cancels[key]; c != nil {
				c()
			}
			delete(e.reviews, key)
			_ = os.Remove(e.statePath(r.PR))
			e.Logf("removed %s from the queue: it is %s", key, cur.State)
		}
		e.mu.Unlock()
	}
}

// heldDraft reports whether r is someone else's draft the agent leaves alone
// until it is marked ready: one not added by hand.
func heldDraft(r *model.Review) bool { return draftHeld(r.PR) }

func draftHeld(pr model.PR) bool {
	return pr.Draft && !contains(pr.Why, "added by hand")
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// upsert records pr and queues a read when its head is new. Someone else's
// draft waits unread, with any brief and answers it has, until it is marked
// ready, unless the user added it by hand.
func (e *Engine) upsert(pr model.PR) {
	e.mu.Lock()
	defer e.mu.Unlock()
	key := pr.Key()
	r := e.reviews[key]
	if r == nil {
		r = &model.Review{PR: pr, Status: "queued", FoundAt: time.Now()}
		fix(r)
		e.reviews[key] = r
		e.save(r)
		if !heldDraft(r) {
			e.enqueueLocked(key)
		}
		return
	}
	pushed := r.ReadSHA != "" && r.ReadSHA != pr.HeadSHA
	if len(pr.Why) == 0 {
		pr.Why = r.PR.Why
	} else if contains(r.PR.Why, "added by hand") && !contains(pr.Why, "added by hand") {
		// The user asked for it by name; a sync does not forget that.
		pr.Why = append(append([]string(nil), pr.Why...), "added by hand")
	}
	r.PR = pr
	if heldDraft(r) {
		e.save(r)
		return
	}
	if r.Status == "queued" && e.cancels[key] == nil {
		// A draft held unread until now: marked ready or added by hand.
		e.enqueueLocked(key)
	}
	if pushed || (r.Status == "failed" && r.ReadSHA == "") {
		if c := e.cancels[key]; c != nil {
			c()
		}
		r.Status = "queued"
		r.Error = ""
		r.Posted = nil
		e.enqueueLocked(key)
	}
	e.save(r)
}

// Add queues a pull request the user named by hand.
func (e *Engine) Add(ctx context.Context, ref string) (string, error) {
	owner, name, n, ok := model.ParseRef(strings.TrimSpace(ref))
	if !ok {
		return "", errors.New("that does not look like a pull request: use owner/repo#123 or its URL")
	}
	if e.off(owner + "/" + name) {
		return "", fmt.Errorf("Docket is turned off for %s/%s: turn it on in Settings, under Policy", owner, name)
	}
	pr, err := e.GH.PR(ctx, owner, name, n)
	if err != nil {
		return "", err
	}
	if v := e.Viewer(); v != "" && pr.Author == v {
		// One of the user's own: it is listed with the others, not read.
		return pr.Key(), e.addMine(ctx, pr)
	}
	e.mu.Lock()
	if cur := e.reviews[pr.Key()]; cur != nil {
		pr.Why = cur.PR.Why
	}
	e.mu.Unlock()
	if !contains(pr.Why, "added by hand") {
		pr.Why = append(pr.Why, "added by hand")
	}
	e.upsert(pr)
	return pr.Key(), nil
}

// Reread queues a fresh read of a PR, keeping the reviewer's answers.
func (e *Engine) Reread(key string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.reviews[key]
	if r == nil {
		return errors.New("no such review")
	}
	if c := e.cancels[key]; c != nil {
		c()
	}
	r.Status, r.Error, r.Activity = "queued", "", ""
	e.save(r)
	e.enqueueLocked(key)
	return nil
}

// Remove drops a review from the queue.
func (e *Engine) Remove(key string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.reviews[key]
	if r == nil {
		return
	}
	if c := e.cancels[key]; c != nil {
		c()
	}
	delete(e.reviews, key)
	_ = os.Remove(e.statePath(r.PR))
	e.Hub.Send(Event{Type: "queue"})
}

// Viewer is the signed-in GitHub login, once known.
func (e *Engine) Viewer() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.viewer
}

// Summary is one row of the queue.
type Summary struct {
	Key       string   `json:"key"`
	PR        model.PR `json:"pr"`
	Status    string   `json:"status"`
	Error     string   `json:"error,omitempty"`
	Activity  string   `json:"activity,omitempty"`
	Decisions int      `json:"decisions"`
	Answered  int      `json:"answered"`
	// Read counts the files the brief marks for a person to read, and
	// TotalLines every changed line.
	Read       int `json:"read"`
	TotalLines int `json:"totalLines"`
	// Minutes is the brief's estimate of the reviewer's time.
	Minutes int    `json:"minutes"`
	Contra  int    `json:"contradicted"`
	Pushed  bool   `json:"pushed"`
	Lane    string `json:"lane"`
	// Reread is true when the brief is a read after the author pushed, with
	// the reviewer's earlier answers carried over.
	Reread bool `json:"reread"`
	// Found is when the author's wait on the reviewer began, as near as
	// Docket knows: when it first saw the request.
	Found time.Time `json:"found"`
	// Risk is the read's risk, nil when the brief gives none.
	Risk *model.Risk `json:"risk,omitempty"`
	// Call is the agent's suggested verdict (model.CallApprove, ...) and
	// CallWhy its sentence on what the reviewer needs to do and why, as the
	// brief gives them.
	Call    string `json:"call,omitempty"`
	CallWhy string `json:"callWhy,omitempty"`
	// Size is how much of the diff that was read is logic, tests, config
	// and docs, or generated; nil until the review has been read.
	Size *diff.Size `json:"size,omitempty"`
}

// Status is everything the queue screen shows.
type Status struct {
	Viewer   string    `json:"viewer"`
	SyncErr  string    `json:"syncError,omitempty"`
	MineErr  string    `json:"mineError,omitempty"`
	LastSync time.Time `json:"lastSync"`
	Reviews  []Summary `json:"reviews"`
}

func summarize(r *model.Review) Summary {
	s := Summary{Key: r.PR.Key(), PR: r.PR, Status: r.Status, Error: r.Error, Activity: r.Activity}
	s.TotalLines = r.PR.Additions + r.PR.Deletions
	s.Pushed = r.ReadSHA != "" && r.ReadSHA != r.PR.HeadSHA
	s.Found = r.FoundAt
	if s.Found.IsZero() {
		// Reviews kept from before Docket recorded it: the read is the
		// nearest time it has.
		s.Found = r.ReadAt
	}
	if s.Found.IsZero() {
		s.Found = r.PR.UpdatedAt
	}
	if b := r.Brief; b != nil {
		s.Risk = b.Risk
		s.Call, s.CallWhy = b.Call, b.CallWhy
		s.Decisions = len(b.Decisions)
		for _, d := range b.Decisions {
			if a, ok := r.Answers[d.ID]; ok && a.Option != "" {
				s.Answered++
			}
		}
		s.Minutes = b.Minutes
		for _, f := range b.Files {
			if f.Look == model.LookRead {
				s.Read++
			}
		}
		for _, c := range b.Claims {
			if c.Status == model.Contradicted {
				s.Contra++
			}
		}
		s.Reread = b.Since != nil
	}
	switch {
	case r.Status == "posted":
		s.Lane = "done"
	case r.Status == "failed":
		s.Lane = "failed"
	case r.Status != "ready":
		s.Lane = "reading"
	case s.Decisions > 0:
		s.Lane = "judgment"
	case s.Read > 0:
		s.Lane = "skim"
	default:
		s.Lane = "clear"
	}
	return s
}

// List returns the queue, most pressing first.
func (e *Engine) List() Status {
	e.mu.Lock()
	st := Status{Viewer: e.viewer, SyncErr: e.syncErr, MineErr: e.mineErr, LastSync: e.lastSync}
	// Sizes come from the diff that was read, which may have to be read from
	// disk: note what each needs here and work them out after unlocking.
	read := map[int]*model.Review{}
	for _, r := range e.reviews {
		if r.Brief != nil && r.ReadSHA != "" {
			read[len(st.Reviews)] = &model.Review{PR: r.PR, ReadSHA: r.ReadSHA}
		}
		st.Reviews = append(st.Reviews, summarize(r))
	}
	e.mu.Unlock()
	for i, r := range read {
		st.Reviews[i].Size = sizeOf(e.files(r))
	}
	rank := map[string]int{"judgment": 0, "skim": 1, "clear": 2, "reading": 3, "failed": 4, "done": 5}
	sort.Slice(st.Reviews, func(i, j int) bool {
		a, b := st.Reviews[i], st.Reviews[j]
		if rank[a.Lane] != rank[b.Lane] {
			return rank[a.Lane] < rank[b.Lane]
		}
		if a.Contra != b.Contra {
			return a.Contra > b.Contra
		}
		if a.Decisions != b.Decisions {
			return a.Decisions > b.Decisions
		}
		return a.PR.UpdatedAt.After(b.PR.UpdatedAt)
	})
	return st
}

// FileText is one changed file in full: every hunk of its diff, and its text
// at the commit that was read. With both, a diff can show any line between
// the ones a brief points at, changed or not.
type FileText struct {
	FileDiff
	// Lines is the file at the head that was read, or nil when it has none
	// there (it was deleted) or it cannot be read; Missing says why.
	Lines   []string `json:"lines"`
	Missing string   `json:"missing,omitempty"`
}

// File returns one file of a review's diff in full. Only a path in the diff
// is served, so this reads nothing the pull request did not change.
func (e *Engine) File(ctx context.Context, key, path string) (*FileText, error) {
	r, ok := e.get(key)
	if !ok {
		return nil, fmt.Errorf("no such review")
	}
	f, ok := diff.Find(e.files(r), path)
	if !ok || f.Path != path {
		return nil, fmt.Errorf("%s is not in this pull request's diff", path)
	}
	out := &FileText{FileDiff: fileDiff(f, f.Hunks)}
	sh, ok := e.Prep.(repo.Shower)
	switch {
	case f.Binary:
		out.Missing = "It is a binary file."
	case f.Status == "deleted":
		out.Missing = "The pull request deletes it."
	case !ok:
		out.Missing = "Docket cannot read files here."
	default:
		b, err := sh.Show(ctx, r.PR, r.ReadSHA, f.Path)
		switch {
		case errors.Is(err, repo.ErrTooBig):
			out.Missing = "It is over 2 MB."
		case err != nil:
			out.Missing = "Docket could not read it: " + err.Error()
		default:
			t := strings.TrimSuffix(string(b), "\n")
			out.Lines = strings.Split(t, "\n")
		}
	}
	return out, nil
}

// FileDiff is part of one file's diff, ready to draw.
type FileDiff struct {
	Path    string `json:"path"`
	OldPath string `json:"oldPath,omitempty"`
	Status  string `json:"status"`
	Binary  bool   `json:"binary,omitempty"`
	// Additions and Deletions count the whole file's change, not the part
	// drawn.
	Additions int         `json:"additions"`
	Deletions int         `json:"deletions"`
	Hunks     []diff.Hunk `json:"hunks"`
}

func fileDiff(f diff.File, hunks []diff.Hunk) FileDiff {
	return FileDiff{Path: f.Path, OldPath: f.OldPath, Status: f.Status, Binary: f.Binary,
		Additions: f.Additions, Deletions: f.Deletions, Hunks: hunks}
}

// View is one review with the diff of the lines each decision points at,
// and every changed file's counts.
type View struct {
	model.Review
	Key     string                `json:"key"`
	Summary Summary               `json:"summary"`
	Hot     map[string][]FileDiff `json:"hotDiffs"`
	// Files is every file in the diff, without its hunks: its path, status
	// and counts.
	Files  []FileDiff `json:"files"`
	OutDir string     `json:"outDir"`
	// FullText says whether File can show the lines around a change.
	FullText bool `json:"fullText"`
}

// sizeOf is the size of a review's diff, nil when there is no diff to
// size (it was never read, or its patch is gone).
func sizeOf(files []diff.File) *diff.Size {
	if len(files) == 0 {
		return nil
	}
	sz := diff.SizeOf(files)
	return &sz
}

func (e *Engine) files(r *model.Review) []diff.File {
	sha := r.ReadSHA
	if sha == "" {
		return nil
	}
	ck := r.PR.Key() + "@" + sha
	e.mu.Lock()
	f, ok := e.diffs[ck]
	e.mu.Unlock()
	if ok {
		return f
	}
	pr := r.PR
	pr.HeadSHA = sha
	b, err := os.ReadFile(filepath.Join(repo.Layout(e.Home, pr).Dir, "diff.patch"))
	if err != nil {
		return nil
	}
	f = diff.Parse(string(b))
	e.mu.Lock()
	e.diffs[ck] = f
	e.mu.Unlock()
	return f
}

func (e *Engine) get(key string) (*model.Review, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.reviews[key]
	if !ok {
		return nil, false
	}
	// The copy is read outside the lock (composed, encoded as JSON) while
	// the live review's maps and slices keep changing: copy those too.
	cp := *r
	cp.Answers = maps.Clone(r.Answers)
	cp.Notes = slices.Clone(r.Notes)
	cp.Asks = slices.Clone(r.Asks)
	return &cp, true
}

// Get returns one review with its diffs.
func (e *Engine) Get(key string) (*View, bool) {
	r, ok := e.get(key)
	if !ok {
		return nil, false
	}
	v := &View{Review: *r, Key: key, Summary: summarize(r), Hot: map[string][]FileDiff{}, Files: []FileDiff{}}
	pr := r.PR
	if r.ReadSHA != "" {
		pr.HeadSHA = r.ReadSHA
	}
	v.OutDir = repo.Layout(e.Home, pr).Out
	_, v.FullText = e.Prep.(repo.Shower)
	files := e.files(r)
	for _, f := range files {
		v.Files = append(v.Files, fileDiff(f, nil))
	}
	if r.Brief != nil {
		v.Summary.Size = sizeOf(files)
	}
	if b := r.Brief; b != nil {
		for _, d := range b.Decisions {
			for _, fr := range d.Hot {
				if f, ok := diff.Find(files, fr.Path); ok {
					v.Hot[d.ID] = append(v.Hot[d.ID], fileDiff(f, diff.Mark(diff.Slice(f, fr.Ranges, 4), fr.Ranges)))
				}
			}
		}
	}
	return v, true
}

// SetAnswer records the reviewer's choice on a decision.
func (e *Engine) SetAnswer(key, decision string, a model.Answer) error {
	e.mu.Lock()
	r := e.reviews[key]
	if r == nil || r.Brief == nil {
		e.mu.Unlock()
		return errors.New("no such review")
	}
	var d *model.Decision
	for i := range r.Brief.Decisions {
		if r.Brief.Decisions[i].ID == decision {
			d = &r.Brief.Decisions[i]
		}
	}
	if d == nil {
		e.mu.Unlock()
		return errors.New("no such decision")
	}
	a.At = time.Now()
	if a.Option == "" {
		delete(r.Answers, decision)
	} else {
		r.Answers[decision] = a
	}
	if r.Status == "posted" {
		r.Status = "ready"
	}
	e.save(r)
	e.mu.Unlock()
	return nil
}

// SetNotes replaces the reviewer's free comments.
func (e *Engine) SetNotes(key string, notes []model.Note) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.reviews[key]
	if r == nil {
		return
	}
	r.Notes = notes
	e.save(r)
}

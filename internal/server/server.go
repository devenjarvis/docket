// Package server is Docket's HTTP face: the JSON API the UI calls and the
// static files it is made of. The desktop app serves it straight into its
// window; `docket serve` serves it on a local port for a browser.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/devenjarvis/docket/internal/agents"
	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/internal/rules"
	"github.com/devenjarvis/docket/internal/web"
)

type Server struct {
	Eng   *review.Engine
	Rules *rules.Store
	Home  string
	// Demo is set when the sample pull requests and scripted agent are in
	// use; the UI says so.
	Demo bool
	// DemoAgent, in demo mode, is the command for the scripted agent.
	DemoAgent string
	// OpenURL opens a link in the user's browser. The desktop app sets it.
	OpenURL func(url string)
	// StartedPoll and StartedWorkers are the poll interval and the number
	// of readers the engine was started with; a change takes effect at the
	// next start.
	StartedPoll, StartedWorkers int

	// resyncs counts the background syncs a settings change started, so
	// Wait can let them finish before the home directory goes away.
	resyncs sync.WaitGroup

	mux *http.ServeMux
}

func New(eng *review.Engine, rs *rules.Store, home string) *Server {
	s := &Server{Eng: eng, Rules: rs, Home: home, mux: http.NewServeMux()}
	static, _ := fs.Sub(web.FS(), ".")
	fileServer := http.FileServer(http.FS(static))
	s.mux.Handle("/static/", http.StripPrefix("/static/", fileServer))
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, err := fs.ReadFile(static, "index.html")
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
	})
	s.mux.HandleFunc("GET /api/state", s.state)
	s.mux.HandleFunc("GET /api/review", s.review)
	s.mux.HandleFunc("GET /api/draft", s.draft)
	s.mux.HandleFunc("GET /api/events", s.events)
	s.mux.HandleFunc("GET /api/rules", s.rules)
	s.mux.HandleFunc("GET /api/out", s.out)
	s.mux.HandleFunc("GET /api/file", s.file)
	s.mux.HandleFunc("POST /api/sync", s.sync)
	s.mux.HandleFunc("POST /api/add", s.add)
	s.mux.HandleFunc("POST /api/reread", s.reread)
	s.mux.HandleFunc("POST /api/remove", s.remove)
	s.mux.HandleFunc("POST /api/snooze", s.snooze)
	s.mux.HandleFunc("POST /api/answer", s.answer)
	s.mux.HandleFunc("POST /api/time", s.time)
	s.mux.HandleFunc("POST /api/audit", s.audit)
	s.mux.HandleFunc("POST /api/notes", s.notes)
	s.mux.HandleFunc("POST /api/ask", s.ask)
	s.mux.HandleFunc("POST /api/post", s.post)
	s.mux.HandleFunc("POST /api/rule", s.saveRule)
	s.mux.HandleFunc("POST /api/settings", s.settings)
	s.mux.HandleFunc("POST /api/open", s.open)
	s.mux.HandleFunc("GET /api/mine", s.mine)
	s.mux.HandleFunc("GET /api/mine/pr", s.minePR)
	s.mux.HandleFunc("GET /api/conversation", s.conversation)
	s.mux.HandleFunc("GET /api/log", s.failedLog)
	s.mux.HandleFunc("POST /api/act", s.act)
	s.mux.HandleFunc("POST /api/tend", s.tend)
	s.mux.HandleFunc("POST /api/decide", s.decide)
	s.mux.HandleFunc("POST /api/undo", s.undo)
	s.mux.HandleFunc("POST /api/self", s.self)
	s.mux.HandleFunc("POST /api/handoff", s.handoff)
	s.settingsRoutes()
	return s
}

// Handler is the API and the UI. Every answer tells the browser not to guess
// a content type and not to show Docket inside another site's frame.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		s.mux.ServeHTTP(w, r)
	})
}

// badRequest marks an error as the caller's: a 400, not a 500.
type badRequest struct{ error }

// AgentCommand resolves the agent to run: the scripted one in demo mode, the
// configured one, else the first that is ready on this machine.
func (s *Server) AgentCommand() (command, name string) {
	if s.Demo {
		return s.DemoAgent, "Scripted demo agent"
	}
	c, _ := config.Read()
	if c.AgentCommand != "" {
		return c.AgentCommand, agents.DisplayName(c.AgentCommand)
	}
	if a, ok := agents.ByID(c.Agent); ok {
		return a.Command, a.Name
	}
	for _, d := range agents.Detect(exec.LookPath, "") {
		if d.Ready {
			return d.Command, d.Name
		}
	}
	return "", ""
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func read[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	var v T
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&v); err != nil {
		fail(w, 400, fmt.Errorf("bad request: %w", err))
		return v, false
	}
	return v, true
}

func (s *Server) state(w http.ResponseWriter, _ *http.Request) {
	c, _ := config.Read()
	cmd, name := s.AgentCommand()
	all, _ := s.Rules.List()
	active := 0
	for _, r := range all {
		if r.Status != "retired" {
			active++
		}
	}
	queue, mine := s.Eng.List(), s.Eng.Mine()
	voice, _ := config.ReadVoice()
	writeJSON(w, map[string]any{
		"queue":  queue,
		"inbox":  s.Eng.Unified(time.Now()),
		"agent":  map[string]any{"command": cmd, "name": name},
		"agents": agents.Detect(exec.LookPath, ""),
		"config": map[string]any{
			"agent": c.Agent, "agentCommand": c.AgentCommand, "pollSeconds": c.Poll(),
			"theme": c.Theme, "receipt": c.Receipt(), "runCode": c.Runs(), "tend": c.TendMode(), "selfReview": c.SelfMode(),
			"agentPath": nonNil(c.AgentPath), "concurrency": c.Workers(), "notifyOff": nonNil(c.NotifyOff),
			"prices": c.Prices, "strategy": c.StrategyMode(), "instructions": c.Instructions, "pairLines": c.Pair(),
			"voice": voice, "voiceMax": config.MaxVoice, "floors": nonNil(c.Floors),
		},
		"strategies":  config.Strategies,
		"notifyKinds": config.NotifyKinds,
		// Poll and concurrency are read once, when Docket starts.
		"started": map[string]int{"pollSeconds": s.StartedPoll, "concurrency": s.StartedWorkers},
		"rules":   active,
		"mine":    mine,
		"demo":    s.Demo,
		"home":    s.Home,
	})
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) {
	v, ok := s.Eng.Get(r.URL.Query().Get("key"))
	if !ok {
		fail(w, 404, fmt.Errorf("no such review"))
		return
	}
	writeJSON(w, v)
}

func (s *Server) draft(w http.ResponseWriter, r *http.Request) {
	c, _ := config.Read()
	d, err := s.Eng.Compose(r.URL.Query().Get("key"), c.Receipt())
	if err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, d)
}

// events is a server-sent event stream of everything that changes.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", 500)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	ch, stop := s.Eng.Hub.Subscribe()
	defer stop()
	fmt.Fprint(w, ": hello\n\n")
	fl.Flush()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
		case e := <-ch:
			b, _ := json.Marshal(e)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		fl.Flush()
	}
}

func (s *Server) sync(w http.ResponseWriter, r *http.Request) {
	if err := s.Eng.Sync(r.Context()); err != nil {
		fail(w, 502, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) add(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct{ Ref string }](w, r)
	if !ok {
		return
	}
	key, err := s.Eng.Add(r.Context(), in.Ref)
	if err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, map[string]string{"key": key})
}

type keyed struct {
	Key string `json:"key"`
}

func (s *Server) reread(w http.ResponseWriter, r *http.Request) {
	in, ok := read[keyed](w, r)
	if !ok {
		return
	}
	if err := s.Eng.Reread(in.Key); err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) remove(w http.ResponseWriter, r *http.Request) {
	in, ok := read[keyed](w, r)
	if !ok {
		return
	}
	s.Eng.Remove(in.Key)
	writeJSON(w, map[string]bool{"ok": true})
}

// snooze puts a pull request aside: until it changes, until tomorrow, or,
// with no kind, not any more.
func (s *Server) snooze(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		Key  string `json:"key"`
		Kind string `json:"kind"`
	}](w, r)
	if !ok {
		return
	}
	if err := s.Eng.SnoozeKey(in.Key, in.Kind, time.Now()); err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) answer(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		Key      string `json:"key"`
		Decision string `json:"decision"`
		model.Answer
	}](w, r)
	if !ok {
		return
	}
	if err := s.Eng.SetAnswer(in.Key, in.Decision, in.Answer); err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) time(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		Key     string `json:"key"`
		ID      string `json:"id"`
		Seconds int    `json:"seconds"`
	}](w, r)
	if !ok {
		return
	}
	s.Eng.AddTime(in.Key, in.ID, in.Seconds)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) audit(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		Key     string `json:"key"`
		Section string `json:"section"`
		Done    bool   `json:"done"`
	}](w, r)
	if !ok {
		return
	}
	s.Eng.Audit(in.Key, in.Section, in.Done)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) notes(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		Key   string       `json:"key"`
		Notes []model.Note `json:"notes"`
	}](w, r)
	if !ok {
		return
	}
	s.Eng.SetNotes(in.Key, in.Notes)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		Key      string `json:"key"`
		Decision string `json:"decision"`
		Question string `json:"question"`
	}](w, r)
	if !ok {
		return
	}
	id, err := s.Eng.Ask(r.Context(), in.Key, in.Decision, in.Question)
	if err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, map[string]string{"id": id})
}

func (s *Server) post(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		Key string `json:"key"`
		review.PostInput
	}](w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	url, err := s.Eng.Post(ctx, in.Key, in.PostInput)
	if err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, map[string]string{"url": url})
}

func (s *Server) rules(w http.ResponseWriter, _ *http.Request) {
	all, err := s.Rules.List()
	if err != nil {
		fail(w, 500, err)
		return
	}
	type row struct {
		model.Rule
		Fading bool `json:"fading"`
	}
	out := make([]row, 0, len(all))
	for _, r := range all {
		out = append(out, row{r, r.Fading()})
	}
	writeJSON(w, map[string]any{"rules": out, "history": s.Rules.History(12), "dir": s.Rules.Dir()})
}

func (s *Server) saveRule(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		model.Rule
		Why string `json:"why"`
	}](w, r)
	if !ok {
		return
	}
	if in.ID != "" {
		// Keep what the form does not send.
		if cur, ok := s.Rules.Get(in.ID); ok {
			if in.Origin == "" {
				in.Rule.Origin = cur.Origin
			}
			if in.Created.IsZero() {
				in.Rule.Created = cur.Created
			}
		}
	}
	if in.Rule.Origin == "" {
		in.Rule.Origin = "Written by you"
	}
	saved, err := s.Rules.Save(in.Rule, in.Why)
	if err != nil {
		fail(w, 400, err)
		return
	}
	s.Eng.Hub.Send(review.Event{Type: "rules"})
	writeJSON(w, saved)
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		Agent        *string                  `json:"agent"`
		AgentCommand *string                  `json:"agentCommand"`
		PollSeconds  *int                     `json:"pollSeconds"`
		Theme        *string                  `json:"theme"`
		Receipt      *bool                    `json:"receipt"`
		RunCode      *bool                    `json:"runCode"`
		Tend         *string                  `json:"tend"`
		SelfReview   *string                  `json:"selfReview"`
		Strategy     *string                  `json:"strategy"`
		Instructions *string                  `json:"instructions"`
		Voice        *string                  `json:"voice"`
		AgentPath    *[]string                `json:"agentPath"`
		Concurrency  *int                     `json:"concurrency"`
		PairLines    *int                     `json:"pairLines"`
		NotifyOff    *[]string                `json:"notifyOff"`
		Prices       *map[string]config.Price `json:"prices"`
		// Floors replaces the floor rules for every repository.
		Floors *[]model.FloorRule `json:"floors"`
	}](w, r)
	if !ok {
		return
	}
	err := config.Update(func(c *config.Config) error {
		if in.Agent != nil {
			c.Agent = *in.Agent
			c.AgentCommand = ""
		}
		if in.AgentCommand != nil {
			c.AgentCommand = strings.TrimSpace(*in.AgentCommand)
		}
		if in.PollSeconds != nil {
			if *in.PollSeconds < 30 {
				return badRequest{fmt.Errorf("check GitHub at most every 30 seconds")}
			}
			c.PollSeconds = *in.PollSeconds
		}
		if in.AgentPath != nil {
			var dirs []string
			for _, d := range *in.AgentPath {
				if d = strings.TrimSpace(d); d != "" {
					dirs = append(dirs, d)
				}
			}
			c.AgentPath = dirs
		}
		if in.Concurrency != nil {
			if *in.Concurrency < 1 || *in.Concurrency > 6 {
				return badRequest{fmt.Errorf("read between 1 and 6 pull requests at once")}
			}
			c.Concurrency = *in.Concurrency
		}
		if in.PairLines != nil {
			if *in.PairLines < 0 {
				return badRequest{fmt.Errorf("the pair's line limit is 0 or more")}
			}
			n := *in.PairLines
			c.PairLines = &n
		}
		if in.NotifyOff != nil {
			c.NotifyOff = *in.NotifyOff
		}
		if in.Prices != nil {
			for m, p := range *in.Prices {
				if p.Input < 0 || p.Output < 0 || p.CacheRead < 0 || p.CacheWrite < 0 {
					return badRequest{fmt.Errorf("a price for %s is below zero", m)}
				}
			}
			c.Prices = *in.Prices
			if len(c.Prices) == 0 {
				c.Prices = nil
			}
		}
		if in.Floors != nil {
			floors, err := config.CleanFloors(*in.Floors)
			if err != nil {
				return badRequest{err}
			}
			c.Floors = floors
		}
		if in.Theme != nil {
			c.Theme = *in.Theme
		}
		if in.Receipt != nil {
			c.ReceiptInReview = in.Receipt
		}
		if in.RunCode != nil {
			c.RunCode = in.RunCode
		}
		if in.Tend != nil {
			switch *in.Tend {
			case "auto", "ask", "off":
				c.Tend = *in.Tend
			default:
				return badRequest{fmt.Errorf("tend must be auto, ask or off")}
			}
		}
		if in.SelfReview != nil {
			switch *in.SelfReview {
			case "auto", "ask", "off":
				c.SelfReview = *in.SelfReview
			default:
				return badRequest{fmt.Errorf("selfReview must be auto, ask or off")}
			}
		}
		if in.Strategy != nil {
			if !config.ValidStrategy(*in.Strategy) {
				return badRequest{fmt.Errorf("strategy must be one of %s", strings.Join(config.Strategies, ", "))}
			}
			c.Strategy = *in.Strategy
		}
		if in.Instructions != nil {
			v := strings.TrimSpace(*in.Instructions)
			if n := utf8.RuneCountInString(v); n > config.MaxInstructions {
				return badRequest{fmt.Errorf("keep standing instructions under %d characters; these are %d", config.MaxInstructions, n)}
			}
			c.Instructions = v
		}
		if in.Voice != nil {
			if n := utf8.RuneCountInString(strings.TrimSpace(*in.Voice)); n > config.MaxVoice {
				return badRequest{fmt.Errorf("keep your voice under %d characters; this is %d", config.MaxVoice, n)}
			}
		}
		return nil
	})
	var bad badRequest
	if errors.As(err, &bad) {
		fail(w, 400, bad)
		return
	}
	if err != nil {
		fail(w, 500, err)
		return
	}
	if in.Voice != nil {
		if err := config.WriteVoice(*in.Voice); err != nil {
			fail(w, 500, err)
			return
		}
	}
	if in.SelfReview != nil {
		s.resync()
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// resync looks at GitHub again in the background, so a setting that changes
// what Docket reads takes effect now, not at the next poll.
func (s *Server) resync() {
	s.resyncs.Add(1)
	go func() {
		defer s.resyncs.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_ = s.Eng.Sync(ctx)
	}()
}

// Wait blocks until the background syncs started by settings changes have
// returned.
func (s *Server) Wait() { s.resyncs.Wait() }

// outTypes are the kinds of file /api/out serves, by extension: pictures the
// UI shows in an <img>. The agent writes the out directory while it runs a
// pull request's code, so nothing in it may reach the browser as a page or a
// script on Docket's own origin.
var outTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
}

// out serves a picture the agent saved for a review (a screenshot, a probe).
func (s *Server) out(w http.ResponseWriter, r *http.Request) {
	v, ok := s.Eng.Get(r.URL.Query().Get("key"))
	name := filepath.Base(r.URL.Query().Get("file"))
	ct, known := outTypes[strings.ToLower(filepath.Ext(name))]
	if !ok || !known || v.OutDir == "" {
		http.NotFound(w, r)
		return
	}
	p := filepath.Join(v.OutDir, name)
	// Lstat, not Stat: a symlink in the out directory could point anywhere.
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	http.ServeFile(w, r, p)
}

// file is one changed file in full, so a diff can show the lines around a
// change.
func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f, err := s.Eng.File(r.Context(), q.Get("key"), q.Get("path"))
	if err != nil {
		fail(w, 404, err)
		return
	}
	writeJSON(w, f)
}

func (s *Server) open(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct{ URL string }](w, r)
	if !ok {
		return
	}
	if !strings.HasPrefix(in.URL, "https://") {
		fail(w, 400, fmt.Errorf("only https links can be opened"))
		return
	}
	if s.OpenURL != nil {
		s.OpenURL(in.URL)
	}
	writeJSON(w, map[string]bool{"native": s.OpenURL != nil})
}

func (s *Server) mine(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"mine": s.Eng.Mine(), "error": s.Eng.List().MineErr})
}

func (s *Server) minePR(w http.ResponseWriter, r *http.Request) {
	m, ok := s.Eng.MineOne(r.URL.Query().Get("key"))
	if !ok {
		fail(w, 404, fmt.Errorf("no such pull request of yours"))
		return
	}
	writeJSON(w, m)
}

func (s *Server) conversation(w http.ResponseWriter, r *http.Request) {
	conv, err := s.Eng.Conversation(r.Context(), r.URL.Query().Get("key"))
	if err != nil {
		fail(w, 502, err)
		return
	}
	writeJSON(w, conv)
}

func (s *Server) failedLog(w http.ResponseWriter, r *http.Request) {
	job, err := strconv.ParseInt(r.URL.Query().Get("job"), 10, 64)
	if err != nil {
		fail(w, 400, fmt.Errorf("bad job id"))
		return
	}
	text, err := s.Eng.FailedLog(r.Context(), r.URL.Query().Get("key"), job)
	if err != nil {
		fail(w, 502, err)
		return
	}
	writeJSON(w, map[string]string{"log": text})
}

func (s *Server) act(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		Key     string `json:"key"`
		Confirm bool   `json:"confirm"`
		review.Action
	}](w, r)
	if !ok {
		return
	}
	// Merging is the one action that cannot be taken back, so the page must
	// say the user confirmed it.
	if in.Kind == "merge" && !in.Confirm {
		fail(w, 400, fmt.Errorf("a merge needs confirm: true"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	if err := s.Eng.Act(ctx, in.Key, in.Action); err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) tend(w http.ResponseWriter, r *http.Request) {
	in, ok := read[keyed](w, r)
	if !ok {
		return
	}
	if err := s.Eng.Tend(in.Key); err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		Key    string `json:"key"`
		Action string `json:"action"`
		Choice string `json:"choice"`
		Body   string `json:"body"`
		Note   string `json:"note"`
	}](w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	if err := s.Eng.Decide(ctx, in.Key, in.Action, in.Choice, in.Body, in.Note); err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) undo(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		Key    string `json:"key"`
		Action string `json:"action"`
	}](w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	if err := s.Eng.Undo(ctx, in.Key, in.Action); err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// self starts a self-review of one of the user's own pull requests, or reads
// it again.
func (s *Server) self(w http.ResponseWriter, r *http.Request) {
	in, ok := read[keyed](w, r)
	if !ok {
		return
	}
	if err := s.Eng.SelfReview(in.Key); err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// handoff settles the findings of a self-review the author chose to fix:
// "agent" starts a run that makes them, "you" notes they will do it.
func (s *Server) handoff(w http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		Key string `json:"key"`
		By  string `json:"by"`
	}](w, r)
	if !ok {
		return
	}
	if err := s.Eng.HandOff(in.Key, in.By); err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

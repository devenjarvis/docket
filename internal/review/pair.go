package review

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/devenjarvis/docket/internal/acp"
	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
)

// Merge outcomes, as model.PairRun.Merge records them.
const (
	mergeRan    = "ran"
	mergeAbsent = "absent"
	mergeFailed = "failed"
	stoodMerged = "merged"
)

// pairLines is the pair's line limit, with its default.
func (e *Engine) pairLines() int {
	if e.PairLines == nil {
		return config.DefaultPairLines
	}
	if n := e.PairLines(); n >= 0 {
		return n
	}
	return config.DefaultPairLines
}

// pairJob is what a pair read works from: the read's own client, session
// and workspace, and the inputs already written there.
type pairJob struct {
	key       string
	agentName string
	client    *acp.Client
	// session is the read's own session, on the agent's own model: the
	// merge runs in it, or the one reader of a small change.
	session string
	ws      repo.Workspace
	pr      model.PR
	inputs  map[string]any
	files   []diff.File
	ruleIDs map[string]bool
	// floors are the floor rules that apply to the change.
	floors []model.FloorRule
	h      *handler

	runCode, self, slice, previous bool
}

// pairResult is what a pair read hands back to read.
type pairResult struct {
	brief *model.Brief
	run   *model.PairRun
	// model wrote the brief that stood.
	model string
	// tries counts the turns it took to get usable briefs: one, plus each
	// send-back in any session.
	tries int
}

// runPair reads a change under the pair strategy. A change under the pair's
// line limit gets one sighted reader on the smallest model. A larger one is
// read by the blind and the sighted reader at once, each on the smallest
// model in a workspace of its own, then the merge writes the brief from
// theirs in the read's own session. The brief that stands is left at
// ws.Out/brief.json. An error fails the read; res.run says what happened
// either way.
func (e *Engine) runPair(ctx context.Context, j pairJob) (res pairResult, err error) {
	res.run = &model.PairRun{}
	if j.pr.Additions+j.pr.Deletions < e.pairLines() {
		return e.runOneReader(ctx, j)
	}

	readers := []string{model.ReaderBlind, model.ReaderSighted}
	type outcome struct {
		ws     repo.Workspace
		reader model.PairReader
		brief  *model.Brief
		tries  int
		err    error
		// own says the checkouts were made for this read and are released
		// at its end.
		own bool
	}
	outs := make([]*outcome, len(readers))
	for i, role := range readers {
		rws := repo.Beside(j.ws, role)
		outs[i] = &outcome{ws: rws, reader: model.PairReader{Role: role, Dir: rws.Dir, Head: rws.Head}}
	}
	defer func() {
		// The readers' checkouts are only for this read; their pr.json and
		// briefs stay.
		for _, o := range outs {
			if o.own {
				e.releaseBeside(j.pr, o.ws)
			}
		}
	}()

	e.setActivity(j.key, "Two readers are reading the change")
	var wg sync.WaitGroup
	for _, o := range outs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			o.own = true
			if err := e.prepareBeside(ctx, j, o.reader.Role, o.ws); err != nil {
				o.reader.Failed, o.reader.Error = true, err.Error()
				return
			}
			var rerr error
			o.brief, o.reader.Model, o.tries, rerr = e.runReader(ctx, j, o.reader.Role, o.ws)
			if rerr != nil {
				o.err = rerr
				o.reader.Failed, o.reader.Error = true, rerr.Error()
				return
			}
			o.reader.Decisions = len(o.brief.Decisions)
		}()
	}
	wg.Wait()
	res.tries = 1
	for _, o := range outs {
		res.run.Readers = append(res.run.Readers, o.reader)
		res.tries += max(o.tries-1, 0)
	}
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	// An agent that is not signed in fails both readers the same way: say
	// so once, rather than as two readers' failures.
	for _, o := range outs {
		if errors.Is(o.err, acp.ErrAuthRequired) {
			return res, o.err
		}
	}

	// Keep each finished reader's brief beside the brief.
	finished := map[string]*outcome{}
	var why []string
	for _, o := range outs {
		kept := filepath.Join(j.ws.Out, o.reader.Role+"-brief.json")
		_ = os.Remove(kept)
		if o.reader.Failed {
			e.Logf("%s: the %s reader could not finish: %s", j.key, o.reader.Role, o.reader.Error)
			why = append(why, fmt.Sprintf("the %s reader %s", o.reader.Role, o.reader.Error))
			continue
		}
		raw, err := os.ReadFile(filepath.Join(o.ws.Out, "brief.json"))
		if err == nil {
			err = os.WriteFile(kept, raw, 0o644)
		}
		if err != nil {
			return res, err
		}
		finished[o.reader.Role] = o
	}
	if len(finished) == 0 {
		return res, fmt.Errorf("neither reader finished: %s", strings.Join(why, "; "))
	}

	// The merge, on the agent's own model.
	e.setActivity(j.key, "Merging the two briefs")
	briefPath := filepath.Join(j.ws.Out, "brief.json")
	_ = os.Remove(briefPath)
	md := brief.MergeData{Workspace: j.ws, RunCode: j.runCode, Self: j.self, Previous: j.previous,
		Instructions: e.instructions(), Voice: e.voice(), Floors: j.floors}
	if o := finished[model.ReaderBlind]; o != nil {
		md.Blind = filepath.Join(o.ws.Out, "brief.json")
	}
	if o := finished[model.ReaderSighted]; o != nil {
		md.Sighted = filepath.Join(o.ws.Out, "brief.json")
	}
	h := &handler{runCode: j.runCode, onActivity: func(s string) { e.setActivity(j.key, "Merge: "+s) }}
	// The merge may keep a figure a reader recorded: its recording is then
	// in that reader's out directory.
	var readerOuts []string
	for _, o := range outs {
		if finished[o.reader.Role] != nil {
			readerOuts = append(readerOuts, o.ws.Out)
		}
	}
	b, tries, err := briefTurns(ctx, j.client, j.session, brief.MergePrompt(md), j.ws.Out, h, func(b *model.Brief) []string {
		found := settle(b, j.ws, j.files, readerOuts...)
		problems := append(brief.Validate(b, j.files, j.ruleIDs), brief.ValidateLenses(b, nil)...)
		problems = append(problems, brief.ValidateReaders(b)...)
		problems = append(problems, brief.CheckRisk(b, j.files, j.floors)...)
		return append(problems, found...)
	})
	res.tries += max(tries-1, 0)
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	if err == nil {
		res.brief, res.model = b, sessionModel(j.client, j.session)
		res.run.Merge, res.run.Stood = mergeRan, stoodMerged
		return res, nil
	}

	// The merge failed: the sighted reader's brief stands, or the blind
	// reader's when it alone finished.
	res.run.Merge, res.run.MergeError = mergeFailed, err.Error()
	stand := finished[model.ReaderSighted]
	if stand == nil {
		stand = finished[model.ReaderBlind]
	}
	e.Logf("%s: the merge could not finish, so the %s reader's brief stands: %v", j.key, stand.reader.Role, err)
	raw, rerr := os.ReadFile(filepath.Join(stand.ws.Out, "brief.json"))
	if rerr == nil {
		rerr = os.WriteFile(briefPath, raw, 0o644)
	}
	if rerr != nil {
		return res, rerr
	}
	keepRecordings(stand.brief, stand.ws.Out, j.ws.Out)
	res.brief, res.model, res.run.Stood = stand.brief, stand.reader.Model, stand.reader.Role
	return res, nil
}

// runOneReader reads a small change with one sighted reader: the read's own
// session, on the smallest model, with the plain reading prompt and no merge.
func (e *Engine) runOneReader(ctx context.Context, j pairJob) (pairResult, error) {
	res := pairResult{run: &model.PairRun{Merge: mergeAbsent}}
	useSmallest(ctx, j.client, j.session)
	rd := model.PairReader{Role: model.ReaderSighted, Model: sessionModel(j.client, j.session), Dir: j.ws.Dir, Head: j.ws.Head}
	e.setActivity(j.key, "Reading the change")
	prompt := brief.Prompt(brief.PromptData{Workspace: j.ws, RunCode: j.runCode, Slice: j.slice, Previous: j.previous, Self: j.self,
		Instructions: e.instructions(), Voice: e.voice(), Floors: j.floors, Tool: e.Tool})
	b, tries, err := briefTurns(ctx, j.client, j.session, prompt, j.ws.Out, j.h, func(b *model.Brief) []string {
		found := settle(b, j.ws, j.files)
		problems := append(brief.Validate(b, j.files, j.ruleIDs), brief.ValidateLenses(b, nil)...)
		problems = append(problems, brief.CheckRisk(b, j.files, j.floors)...)
		return append(problems, found...)
	})
	res.tries = max(tries, 1)
	if err != nil {
		if errors.Is(err, acp.ErrAuthRequired) {
			err = signInError{agent: j.agentName, err: err}
			rd.Failed, rd.Error = true, err.Error()
			res.run.Readers = []model.PairReader{rd}
			return res, err
		}
		rd.Failed, rd.Error = true, err.Error()
		res.run.Readers = []model.PairReader{rd}
		return res, fmt.Errorf("%s %w", j.agentName, err)
	}
	rd.Decisions = len(b.Decisions)
	res.run.Readers = []model.PairReader{rd}
	res.brief, res.model, res.run.Stood = b, rd.Model, model.ReaderSighted
	return res, nil
}

// prepareBeside gives a reader its own workspace beside the read's: its own
// checkouts, and the read's inputs, with no description for the blind
// reader.
func (e *Engine) prepareBeside(ctx context.Context, j pairJob, role string, rws repo.Workspace) error {
	if a, ok := e.Prep.(repo.Againer); ok {
		if err := a.PrepareAgain(ctx, j.pr, rws); err != nil {
			return fmt.Errorf("could not check out the pull request: %w", err)
		}
	} else if err := copyCheckouts(j.ws, rws); err != nil {
		return fmt.Errorf("could not copy the checkouts: %w", err)
	}
	for name, v := range j.inputs {
		if name == "pr.json" && role == model.ReaderBlind {
			if m, ok := v.(map[string]any); ok {
				cp := make(map[string]any, len(m))
				for k, x := range m {
					cp[k] = x
				}
				cp["description"] = ""
				v = cp
			}
		}
		p := filepath.Join(rws.Dir, name)
		var err error
		if s, ok := v.(string); ok {
			err = os.WriteFile(p, []byte(s), 0o644)
		} else {
			err = config.WriteJSON(p, v)
		}
		if err != nil {
			return err
		}
	}
	_ = os.Remove(filepath.Join(rws.Out, "brief.json"))
	return nil
}

// releaseBeside removes a reader's checkouts and scratch files.
func (e *Engine) releaseBeside(pr model.PR, rws repo.Workspace) {
	if _, ok := e.Prep.(repo.Againer); ok {
		e.Prep.Release(context.Background(), pr, rws)
		return
	}
	for _, d := range []string{rws.Head, rws.Base, rws.Scratch} {
		_ = os.RemoveAll(d)
	}
}

// runReader runs one reader of a pair in a session of its own, on the
// smallest model, confined to its own workspace. It returns the reader's
// brief, the model it ran on and how many turns it took.
func (e *Engine) runReader(ctx context.Context, j pairJob, role string, rws repo.Workspace) (*model.Brief, string, int, error) {
	session, err := j.client.NewSession(ctx, rws.Head)
	if err != nil {
		return nil, "", 0, fmt.Errorf("would not open a session: %w", err)
	}
	j.client.SetPolicy(session, runsCode(acp.ReviewPolicy(rws.Dir, rws.Head, rws.Base, rws.Scratch, rws.Out), j.runCode))
	useSmallest(ctx, j.client, session)
	modelName := sessionModel(j.client, session)
	name := strings.ToUpper(role[:1]) + role[1:]
	h := &handler{runCode: j.runCode, onActivity: func(s string) { e.setActivity(j.key, name+" reader: "+s) }}
	prompt := brief.Prompt(brief.PromptData{Workspace: rws, RunCode: j.runCode, Slice: j.slice, Previous: j.previous, Self: j.self,
		Instructions: e.instructions(), Voice: e.voice(), Reader: role, Floors: j.floors, Tool: e.Tool})
	b, tries, err := briefTurns(ctx, j.client, session, prompt, rws.Out, h, func(b *model.Brief) []string {
		found := settle(b, rws, j.files)
		problems := append(brief.Validate(b, j.files, j.ruleIDs), brief.ValidateLenses(b, nil)...)
		problems = append(problems, brief.CheckRisk(b, j.files, j.floors)...)
		return append(problems, found...)
	})
	if errors.Is(err, acp.ErrAuthRequired) {
		err = signInError{agent: j.agentName, err: err}
	}
	return b, modelName, tries, err
}

// briefTurns prompts session and reads back out/brief.json, sending it back
// with its problems until it passes check or maxRetries send-backs are
// spent. It returns the brief and how many turns it took.
func briefTurns(ctx context.Context, client *acp.Client, session, prompt, out string, h *handler, check func(*model.Brief) []string) (*model.Brief, int, error) {
	briefPath := filepath.Join(out, "brief.json")
	for attempt := 0; ; attempt++ {
		stop, err := client.Prompt(ctx, session, prompt, h)
		if err != nil {
			return nil, attempt + 1, fmt.Errorf("stopped before finishing: %w", err)
		}
		var problems []string
		var b *model.Brief
		raw, rerr := os.ReadFile(briefPath)
		switch {
		case rerr != nil:
			problems = []string{"there is no file at " + briefPath + " (the agent stopped with: " + stop + ")"}
		default:
			b, err = brief.Parse(raw)
			if err != nil {
				problems = []string{err.Error()}
			} else {
				problems = check(b)
			}
		}
		if len(problems) == 0 {
			return b, attempt + 1, nil
		}
		if attempt >= maxRetries {
			return nil, attempt + 1, fmt.Errorf("wrote a brief Docket could not use after %d tries: %s", attempt+1, strings.Join(problems, "; "))
		}
		prompt = brief.RetryPrompt(out, problems)
	}
}

// sessionModel is the model session runs on, else the client's.
func sessionModel(client *acp.Client, session string) string {
	if m := client.SessionModel(session); m != "" {
		return m
	}
	return client.Model()
}

// pairCounts counts a merged brief's decisions by the readers that raised
// them. A decision with no reader is the merge's own and counts toward none.
func pairCounts(b *model.Brief) (onlyBlind, onlySighted, both int) {
	for _, d := range b.Decisions {
		var blind, sighted bool
		for _, r := range d.Readers {
			switch r {
			case model.ReaderBlind:
				blind = true
			case model.ReaderSighted:
				sighted = true
			}
		}
		switch {
		case blind && sighted:
			both++
		case blind:
			onlyBlind++
		case sighted:
			onlySighted++
		}
	}
	return onlyBlind, onlySighted, both
}

// copyCheckouts copies ws's head and base checkouts into rws, for a
// Preparer that cannot check a pull request out twice.
func copyCheckouts(ws, rws repo.Workspace) error {
	for _, d := range []string{rws.Scratch, rws.Out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	for _, p := range [][2]string{{ws.Head, rws.Head}, {ws.Base, rws.Base}} {
		_ = os.RemoveAll(p[1])
		if err := copyTree(p[0], p[1]); err != nil {
			return err
		}
	}
	return nil
}

// copyTree copies the directory src to dst, keeping symbolic links as links
// and file modes.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) && path == src {
				return os.MkdirAll(dst, 0o755)
			}
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(to, info.Mode().Perm()|0o700)
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(target, to)
		case info.Mode().IsRegular():
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(to, b, info.Mode().Perm())
		}
		return nil // sockets, devices and pipes are not part of a checkout
	})
}

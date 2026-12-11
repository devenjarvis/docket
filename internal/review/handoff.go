package review

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/devenjarvis/docket/internal/acp"
	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/internal/handoff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
)

// runTimeout bounds one run of the agent on a pull request of the user's.
const runTimeout = 45 * time.Minute

// maxNote bounds the note the user hands over with a pull request.
const maxNote = 4000

// maxRunPatch bounds the diff of a run kept for the page to show.
const maxRunPatch = 200 << 10

// logLines is how much of a failed check's log the agent is shown.
const logLines = 80

// ErrRunning refuses a second run on a pull request while one is under way.
var ErrRunning = errors.New("your agent is already working on this pull request")

// errMoved is a run's error when someone pushed to the branch while the
// agent worked.
const errMoved = "the pull request's branch moved while your agent worked; nothing was pushed"

// HandToAgent starts one run of the user's agent on one of their own pull
// requests: a session in a writable checkout of its branch, with note, the
// unresolved threads and the failing checks. When the session ends, the
// commits it made are pushed on top of the branch, as a fast-forward only.
// It returns once the run has started; the run shows on the pull request
// (model.Mine.Run). Only the user starts a run, and one at a time.
func (e *Engine) HandToAgent(key, note string) error {
	note = strings.TrimSpace(note)
	if n := len([]rune(note)); n > maxNote {
		return fmt.Errorf("keep the note under %d characters; this is %d", maxNote, n)
	}
	if e.off(repoOf(key)) {
		return errors.New("Docket is turned off for this repository: change it in Settings")
	}
	if e.Branches == nil || e.Inbox == nil {
		return errors.New("this build cannot work on pull requests")
	}
	command, agentName := "", ""
	if e.Agent != nil {
		command, agentName = e.Agent()
	}
	if command == "" {
		return errors.New("no agent is set up: pick one in Settings")
	}
	e.mu.Lock()
	e.loadMineLocked()
	m := e.mine[key]
	if m == nil {
		e.mu.Unlock()
		return errors.New("no such pull request of yours")
	}
	if e.running[key] {
		e.mu.Unlock()
		return ErrRunning
	}
	e.running[key] = true
	trigger := note
	if trigger == "" {
		trigger = blockerWords(m.Blockers)
	}
	m.Run = &model.Run{Status: model.RunRunning, Note: note, Trigger: trigger, Head: m.PR.HeadSHA,
		Agent: agentName, Activity: "Starting", At: time.Now()}
	e.saveMineLocked(m)
	snapshot := clone(m)
	ctx := e.runCtx
	e.mu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.runAgent(ctx, key, snapshot, command, agentName)
	}()
	return nil
}

// blockerWords is what stands in the way that is the user's to move, in
// words.
func blockerWords(bs []model.Blocker) string {
	var parts []string
	for _, b := range bs {
		if b.OnYou {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, " ")
}

func (e *Engine) saveMineLocked(m *model.Mine) {
	if err := config.WriteJSON(e.minePath(m.PR), m); err != nil {
		e.Logf("could not save %s: %v", m.PR.Key(), err)
	}
	e.Hub.Send(Event{Type: "mine", Key: m.PR.Key()})
}

// updateRun changes the run on key under the lock and saves it.
func (e *Engine) updateRun(key string, f func(r *model.Run)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if m := e.mine[key]; m != nil && m.Run != nil {
		f(m.Run)
		e.saveMineLocked(m)
	}
}

// runActivity is the agent's latest progress line, sent to the page as it
// happens and kept on the run.
func (e *Engine) runActivity(key, text string) {
	text = strings.TrimSpace(text)
	if len(text) > 140 {
		text = text[:140] + "…"
	}
	e.mu.Lock()
	if m := e.mine[key]; m != nil && m.Run != nil {
		m.Run.Activity = text
	}
	e.mu.Unlock()
	e.Hub.Send(Event{Type: "activity", Key: key, Text: text})
}

// handPolicy lets the agent read its inputs and the checkout, and write and
// run commands only in the checkout and its scratch directory.
func handPolicy(b repo.Branch, runCode bool) *acp.Policy {
	return runsCode(&acp.Policy{Job: "hand-off", Read: []string{b.Dir}, Write: []string{b.Work, b.Scratch, b.Out}, Exec: []string{b.Work, b.Scratch}}, runCode)
}

// runAgent is one run, from the checkout to the push.
func (e *Engine) runAgent(parent context.Context, key string, m model.Mine, command, agentName string) {
	ctx, cancel := context.WithTimeout(parent, runTimeout)
	defer cancel()
	pr := m.PR
	title := fmt.Sprintf("%s/%s #%d", pr.Owner, pr.Repo, pr.Number)
	// end records how the run ended and frees the pull request for the
	// next one, in one step.
	ended := false
	end := func(f func(r *model.Run)) {
		e.mu.Lock()
		if cur := e.mine[key]; cur != nil && cur.Run != nil {
			f(cur.Run)
			cur.Run.Activity, cur.Run.Ended = "", time.Now()
			e.saveMineLocked(cur)
		}
		delete(e.running, key)
		ended = true
		e.mu.Unlock()
	}
	failed := func(err error) {
		e.Logf("%s: hand-off: %v", key, err)
		end(func(r *model.Run) { r.Status, r.Error = model.RunFailed, err.Error() })
		if parent.Err() == nil {
			e.notify(config.NotifyActivity, title, "Your agent's run failed: "+err.Error(), key)
		}
	}
	defer func() {
		if !ended {
			failed(errors.New("the run stopped before it finished"))
		}
	}()

	runCode := e.runsIn(pr.Owner + "/" + pr.Repo)
	e.runActivity(key, "Checking out the branch")
	b, err := e.Branches.PrepareBranch(ctx, pr, m.State)
	if err != nil {
		failed(fmt.Errorf("could not check out the branch: %w", err))
		return
	}
	defer e.Branches.ReleaseBranch(context.Background(), pr, b)

	threads, checks, rows := e.runInputs(ctx, m)
	inputs := map[string]any{
		"pr.json": map[string]any{
			"repository": pr.Owner + "/" + pr.Repo, "number": pr.Number, "title": pr.Title, "description": pr.Body,
			"base": pr.BaseRef, "head": pr.HeadRef, "headSha": b.Start, "blockers": m.Blockers,
		},
		"conversation.json": m.Conversation,
		"checks.json":       rows,
	}
	for name, v := range inputs {
		if err := config.WriteJSON(filepath.Join(b.Dir, name), v); err != nil {
			failed(err)
			return
		}
	}

	e.runActivity(key, "Starting "+agentName)
	var stderr bytes.Buffer
	client, err := acp.Start(ctx, command, b.Work, &stderr)
	if err != nil {
		failed(fmt.Errorf("could not start %s: %w%s", agentName, err, tail(stderr.String())))
		return
	}
	defer client.Close()
	session, err := client.NewSession(ctx, b.Work)
	if err != nil {
		failed(agentFailed(agentName, "would not open a session", err, stderr.String()))
		return
	}
	client.SetPolicy(session, handPolicy(b, runCode))
	h := &handler{runCode: runCode, onActivity: func(s string) { e.runActivity(key, s) }}
	prompt := handoff.Prompt(handoff.PromptData{Dir: b.Dir, Work: b.Work, Scratch: b.Scratch,
		Head: b.Start, HeadRef: pr.HeadRef, BaseRef: pr.BaseRef, Note: m.Run.Note, Threads: threads, Checks: checks,
		RunCode: runCode, Instructions: e.instructions(), Voice: e.voice()})
	if _, err := client.Prompt(ctx, session, prompt, h); err != nil {
		failed(agentFailed(agentName, "stopped before finishing", err, stderr.String()))
		return
	}
	summary := h.reply()
	modelName := client.SessionModel(session)
	if modelName == "" {
		modelName = client.Model()
	}
	e.updateRun(key, func(r *model.Run) { r.Summary, r.Model = summary, modelName })
	e.runActivity(key, "Pushing what it committed")

	dirty, err := e.Branches.Uncommitted(ctx, b)
	if err != nil {
		failed(fmt.Errorf("could not read the checkout: %w", err))
		return
	}
	left := false
	if dirty && !runCode {
		// The agent could not run git, so Docket commits what it changed.
		// Nothing ran in the checkout, so only its edits are there.
		if _, err := e.Branches.CommitAll(ctx, b, commitMessage(summary, agentName)); err != nil {
			failed(fmt.Errorf("could not commit what your agent changed: %w", err))
			return
		}
	} else if dirty {
		left = true
	}
	head, err := e.Branches.Head(ctx, b)
	if err != nil {
		failed(err)
		return
	}
	if head == b.Start {
		end(func(r *model.Run) {
			r.Status = model.RunDone
			if left {
				r.Error = "Your agent changed files but committed nothing, so nothing was pushed."
			}
		})
		e.notify(config.NotifyActivity, title, "Your agent finished and committed nothing.", key)
		return
	}
	if !e.Branches.OnTop(ctx, b, head) {
		failed(errors.New("your agent rewrote the branch's history, so nothing was pushed"))
		return
	}
	commits, err := e.Branches.Log(ctx, b, b.Start, head)
	if err != nil {
		failed(err)
		return
	}
	patch, _ := e.Branches.Patch(ctx, b, b.Start, head)
	if len(patch) > maxRunPatch {
		patch = patch[:maxRunPatch] + "\n… (cut: the rest is on GitHub)\n"
	}
	e.updateRun(key, func(r *model.Run) { r.Commits, r.Patch = commits, patch })
	// The push below fast-forwards only, so it fails when the branch moved;
	// asking GitHub first also catches a push that left the branch where
	// the agent's commits would still fast-forward it.
	if cur, err := e.GH.PR(ctx, pr.Owner, pr.Repo, pr.Number); err == nil && cur.HeadSHA != "" && cur.HeadSHA != b.Start {
		failed(errors.New(errMoved))
		return
	}
	if err := e.Branches.Push(ctx, b, pr, b.Start, head); err != nil {
		if errors.Is(err, repo.ErrMoved) {
			err = errors.New(errMoved)
		} else {
			err = fmt.Errorf("could not push your agent's commits: %w", err)
		}
		failed(err)
		return
	}
	end(func(r *model.Run) {
		r.Status, r.Tip, r.Pushed = model.RunDone, head, true
		if left {
			r.Error = "Your agent left changes it did not commit. Docket pushed only its commits."
		}
	})
	e.reread(key)
	e.notify(config.NotifyActivity, title, fmt.Sprintf("Your agent pushed %d commit%s.", len(commits), plural(len(commits))), key)
}

// runInputs is what the agent is shown of the pull request: its unresolved
// threads, its failing checks with the end of their logs, and every check
// for checks.json.
func (e *Engine) runInputs(ctx context.Context, m model.Mine) ([]handoff.Thread, []handoff.Check, []map[string]any) {
	var threads []handoff.Thread
	for _, t := range m.Conversation.Threads {
		if t.Resolved || len(t.Comments) == 0 {
			continue
		}
		where := t.Path
		if t.Line > 0 {
			where = fmt.Sprintf("%s:%d", t.Path, t.Line)
		}
		th := handoff.Thread{Where: where}
		for _, c := range t.Comments {
			th.Comments = append(th.Comments, handoff.Comment{Author: c.Author, Body: c.Body})
		}
		threads = append(threads, th)
	}
	var checks []handoff.Check
	rows := make([]map[string]any, 0, len(m.Checks))
	for _, c := range m.Checks {
		row := map[string]any{"id": c.ID, "name": c.Name, "workflow": c.Workflow, "status": c.Status, "conclusion": c.Conclusion, "required": c.Required}
		if c.Failed() {
			ck := handoff.Check{Name: c.Name, Conclusion: c.Conclusion}
			if c.JobID != 0 {
				if text, err := e.Inbox.FailedLog(ctx, m.PR, c.JobID); err == nil {
					ck.Log = handoff.LogTail(text, logLines)
					row["log"] = text
				} else {
					row["log"] = "Docket could not read this log: " + err.Error()
				}
			}
			checks = append(checks, ck)
		}
		rows = append(rows, row)
	}
	return threads, checks, rows
}

// commitMessage is the message for the commit Docket makes of what the
// agent changed: the first line of what it said it did.
func commitMessage(summary, agentName string) string {
	subject := firstLine(summary)
	if r := []rune(subject); len(r) > 72 {
		subject = strings.TrimSpace(string(r[:71])) + "…"
	}
	if subject == "" {
		subject = "Changes from " + agentName
	}
	return subject + "\n\nMade by " + agentName + " in Docket, at the author's request."
}

// reread reads an own pull request again after Docket changed it.
func (e *Engine) reread(key string) {
	pr, _, ok := e.prFor(key)
	if !ok {
		return
	}
	pr.UpdatedAt = time.Time{}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := e.refreshMine(ctx, pr, false); err != nil {
		e.Logf("could not read %s again: %v", key, err)
	}
}

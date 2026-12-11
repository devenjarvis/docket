package demo

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/devenjarvis/docket/internal/handoff"
)

type frame struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

// ServeAgent is the scripted agent: the agent half of ACP over r and w. For
// a reading prompt it reports believable progress, then writes the sample
// brief through the client's fs/write_text_file, so the same policy checks
// run as with a real agent. For a question it streams a canned answer. Handed
// one of the user's pull requests, it "commits" a scripted fix and says what
// it did.
func ServeAgent(r io.Reader, w io.Writer) error {
	step := 700 * time.Millisecond
	if ms, err := strconv.Atoi(os.Getenv("DOCKET_DEMO_STEP_MS")); err == nil {
		step = time.Duration(ms) * time.Millisecond
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	enc := json.NewEncoder(w)
	send := func(f frame) { f.JSONRPC = "2.0"; _ = enc.Encode(f) }
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	nextID := 0
	sessions := 0

	// backlog holds requests that arrived while call waited for an answer:
	// a client can prompt several sessions at once, and the scripted agent
	// serves them one after another.
	var backlog []frame
	// call sends a request to the client and waits for its answer.
	call := func(method string, params any) (json.RawMessage, string) {
		nextID++
		id := raw(fmt.Sprintf("a%d", nextID))
		send(frame{ID: id, Method: method, Params: raw(params)})
		for sc.Scan() {
			var f frame
			if json.Unmarshal(sc.Bytes(), &f) != nil {
				continue
			}
			if f.Method != "" {
				backlog = append(backlog, f)
				continue
			}
			if string(f.ID) != string(id) {
				continue
			}
			if len(f.Error) > 0 {
				var e struct {
					Message string `json:"message"`
				}
				_ = json.Unmarshal(f.Error, &e)
				return nil, e.Message
			}
			return f.Result, ""
		}
		return nil, "client went away"
	}
	update := func(session string, u map[string]any) {
		send(frame{Method: "session/update", Params: raw(map[string]any{"sessionId": session, "update": u})})
	}
	say := func(session, text string) {
		update(session, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}})
	}
	// finish ends a turn the way an agent that reports usage does: the
	// session's running cost in a usage_update, and the turn's tokens on the
	// prompt response (ACP's draft end-turn usage).
	costs := map[string]float64{}
	finish := func(session string, id json.RawMessage, job string) {
		u := demoUsage[job]
		res := map[string]any{"stopReason": "end_turn", "usage": u.tokens}
		if u.cost > 0 {
			costs[session] += u.cost
			update(session, map[string]any{"sessionUpdate": "usage_update", "used": u.tokens["inputTokens"], "size": 200000,
				"cost": map[string]any{"amount": costs[session], "currency": "USD"}})
		}
		send(frame{ID: id, Result: raw(res)})
	}
	tool := func(session string, n int, title, kind string) {
		id := fmt.Sprintf("t%d", n)
		update(session, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": title, "kind": kind, "status": "in_progress"})
		time.Sleep(step)
		update(session, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"})
	}

	next := func() (frame, bool) {
		for {
			if len(backlog) > 0 {
				f := backlog[0]
				backlog = backlog[1:]
				return f, true
			}
			if !sc.Scan() {
				return frame{}, false
			}
			var f frame
			if json.Unmarshal(sc.Bytes(), &f) == nil {
				return f, true
			}
		}
	}
	for {
		f, ok := next()
		if !ok {
			break
		}
		switch f.Method {
		case "initialize":
			send(frame{ID: f.ID, Result: raw(map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{}, "authMethods": []any{}})})
		case "session/new":
			sessions++
			send(frame{ID: f.ID, Result: raw(map[string]any{
				"sessionId": fmt.Sprintf("demo-%d", sessions),
				"models": map[string]any{"currentModelId": "scripted", "availableModels": []map[string]string{
					{"modelId": "scripted", "name": "Scripted demo agent"}}},
			})})
		case "session/set_model":
			send(frame{ID: f.ID, Result: raw(map[string]any{})})
		case "session/prompt":
			var p struct {
				SessionID string `json:"sessionId"`
				Prompt    []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			}
			_ = json.Unmarshal(f.Params, &p)
			var sb strings.Builder
			for _, b := range p.Prompt {
				sb.WriteString(b.Text)
			}
			prompt := sb.String()
			if strings.HasPrefix(prompt, handoff.Prefix) {
				dir := handDir(prompt)
				var pr struct {
					Number int `json:"number"`
				}
				if b, err := os.ReadFile(filepath.Join(dir, "pr.json")); err == nil {
					_ = json.Unmarshal(b, &pr)
				}
				h := handWork(pr.Number)
				for i, s := range h.steps {
					tool(p.SessionID, i+1, s.title, s.kind)
				}
				if h.commit != "" {
					if _, msg := call("fs/write_text_file", map[string]any{"sessionId": p.SessionID, "path": filepath.Join(dir, "out", headFile), "content": h.commit}); msg != "" {
						h.say = "I could not commit: " + msg
					}
				}
				for _, part := range strings.SplitAfter(h.say, ". ") {
					say(p.SessionID, part)
					time.Sleep(step / 4)
				}
				finish(p.SessionID, f.ID, "hand-off")
				continue
			}
			if strings.HasPrefix(prompt, "A reviewer is reading") {
				time.Sleep(step)
				tool(p.SessionID, 1, "Searching the three receiver repositories", "search")
				for _, part := range []string{
					"Partly. ",
					"I searched the receivers in this organisation that I can read.\n\n",
					"- `billing-sync` dedupes on the event id (`src/consumer.ts:41`, a unique index on `webhook_id`).\n",
					"- `crm-bridge` and `notifier` do not. `notifier` would send the customer email once per delivery (`src/handlers/payment.ts:18`).\n\n",
					"I cannot see what external customers' endpoints do.",
				} {
					say(p.SessionID, part)
					time.Sleep(step / 3)
				}
				finish(p.SessionID, f.ID, "ask")
				continue
			}
			dir, out := dirsFromPrompt(prompt)
			var pr struct {
				Number  int    `json:"number"`
				HeadSHA string `json:"headSha"`
			}
			if b, err := os.ReadFile(filepath.Join(dir, "pr.json")); err == nil {
				_ = json.Unmarshal(b, &pr)
			}
			if !strings.Contains(prompt, "cannot be used yet") {
				for i, s := range []struct{ title, kind string }{
					{"Reading the diff and the description", "read"},
					{"Installing dependencies in both checkouts", "execute"},
					{"Running the tests on head", "execute"},
					{"Writing probes for what the description claims", "edit"},
					{"Running each probe on base and head", "execute"},
					{"Rating the risk", "think"},
					{"Writing the brief", "edit"},
				} {
					tool(p.SessionID, i+1, s.title, s.kind)
				}
			}
			body := fixture(fmt.Sprintf("%d.json", pr.Number))
			if body == "" {
				say(p.SessionID, "The demo agent has no brief for this pull request.")
			} else if _, msg := call("fs/write_text_file", map[string]any{"sessionId": p.SessionID, "path": filepath.Join(out, "brief.json"), "content": body}); msg != "" {
				say(p.SessionID, "Could not write the brief: "+msg)
			}
			finish(p.SessionID, f.ID, "read")
		default:
			if len(f.ID) > 0 && f.Method != "" {
				send(frame{ID: f.ID, Error: raw(map[string]any{"code": -32601, "message": "not supported by the demo agent"})})
			}
		}
	}
	return sc.Err()
}

// handDir pulls the input directory out of a hand-off prompt.
func handDir(prompt string) string {
	for _, ln := range strings.Split(prompt, "\n") {
		if i := strings.Index(ln, "/pr.json"); i >= 0 {
			j := strings.LastIndexAny(ln[:i], "` ")
			return ln[j+1 : i]
		}
	}
	return ""
}

type step struct{ title, kind string }

// handWork is what the scripted agent does with a pull request handed to
// it: its progress, the commit it makes (none for most) and what it says.
func handWork(number int) (h struct {
	steps  []step
	commit string
	say    string
}) {
	switch number {
	case 318:
		h.steps = []step{
			{"Reading the threads and the failed log", "read"},
			{"Running TestSettleUsesCachedMeta", "execute"},
			{"Renaming curMeta and making the map before Refresh fills it", "edit"},
			{"Running the tests again", "execute"},
			{"Committing", "execute"},
		}
		h.commit = commitFix
		h.say = "I renamed `curMeta` to `currencyMeta` in its two uses, as sam-t asked. TestSettleUsesCachedMeta panicked because `Refresh` writes into the map before `Load` has made it, so `Refresh` now makes the map when it is nil, and the tests pass. I left the refresh interval alone: making it configurable means a new setting in the ops config, which is your call, so answer sam-t in that thread."
	case 2230:
		h.steps = []step{
			{"Merging main into the branch", "execute"},
			{"Resolving the conflict in DatePicker.tsx", "edit"},
			{"Running the tests", "execute"},
		}
		h.commit = commitMerge
		h.say = "I merged main into the branch. The one conflict was in `DatePicker.tsx`: I kept the new import path from this branch and the UTC default from main, and the tests pass."
	default:
		h.steps = []step{{"Reading the pull request and its threads", "read"}}
		h.say = "I read the pull request and found nothing I should change, so I committed nothing."
	}
	return h
}

type usage struct {
	tokens map[string]int64
	cost   float64
}

// demoUsage is what one turn of each job reports.
var demoUsage = map[string]usage{
	"read":     {map[string]int64{"totalTokens": 61200, "inputTokens": 52000, "outputTokens": 9200, "cachedReadTokens": 148000}, 0.84},
	"ask":      {map[string]int64{"totalTokens": 13400, "inputTokens": 12000, "outputTokens": 1400, "cachedReadTokens": 30000}, 0.16},
	"hand-off": {map[string]int64{"totalTokens": 40500, "inputTokens": 34000, "outputTokens": 6500, "cachedReadTokens": 90000}, 0.52},
}

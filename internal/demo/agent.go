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

	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/tend"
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
// brief and the recordings its figures name through the client's
// fs/write_text_file, so the same policy checks run as with a real agent. For a question it streams a canned answer.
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
	// prompt response (ACP's draft end-turn usage). The gate's small model
	// reports tokens only, so Settings has something to price.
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
					{"modelId": "scripted", "name": "Scripted demo agent"}, {"modelId": "scripted-small", "name": DemoSmallModel}}},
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
			if strings.HasPrefix(prompt, tend.GatePrefix) {
				say(p.SessionID, gateAnswer(prompt))
				finish(p.SessionID, f.ID, "gate")
				continue
			}
			if strings.HasPrefix(prompt, tend.PromptPrefix) {
				dir, out := tendDirs(prompt)
				var pr struct {
					Number int `json:"number"`
				}
				if b, err := os.ReadFile(filepath.Join(dir, "pr.json")); err == nil {
					_ = json.Unmarshal(b, &pr)
				}
				for i, s := range []struct{ title, kind string }{
					{"Reading the threads and the failed log", "read"},
					{"Running the failing test", "execute"},
					{"Committing the fixes", "edit"},
					{"Running the tests again", "execute"},
					{"Writing the plan", "edit"},
				} {
					tool(p.SessionID, i+1, s.title, s.kind)
				}
				if body := tendPlan(pr.Number); body == "" {
					say(p.SessionID, "The demo agent has nothing to do on this pull request.")
				} else if _, msg := call("fs/write_text_file", map[string]any{"sessionId": p.SessionID, "path": filepath.Join(out, "plan.json"), "content": body}); msg != "" {
					say(p.SessionID, "Could not write the plan: "+msg)
				}
				finish(p.SessionID, f.ID, "tend")
				continue
			}
			if strings.HasPrefix(prompt, brief.LensPrefix) {
				file := lensFile(prompt)
				id := filepath.Base(filepath.Dir(file))
				tool(p.SessionID, 1, "Reading the diff for "+id, "read")
				if _, msg := call("fs/write_text_file", map[string]any{"sessionId": p.SessionID, "path": file, "content": lensFindings(id, prompt)}); msg != "" {
					say(p.SessionID, "Could not write the findings: "+msg)
				}
				finish(p.SessionID, f.ID, "lens")
				continue
			}
			if strings.HasPrefix(prompt, brief.CriticPrefix) {
				_, out := dirsFromPrompt(prompt)
				tool(p.SessionID, 1, "Rerunning the brief's probes", "execute")
				tool(p.SessionID, 2, "Checking each decision against the code", "read")
				if body, err := os.ReadFile(filepath.Join(out, "brief.json")); err == nil {
					if _, msg := call("fs/write_text_file", map[string]any{"sessionId": p.SessionID, "path": filepath.Join(out, "brief.json"), "content": criticize(body)}); msg != "" {
						say(p.SessionID, "Could not write the brief: "+msg)
					}
				}
				finish(p.SessionID, f.ID, "critic")
				continue
			}
			if strings.HasPrefix(prompt, brief.MergePrefix) {
				_, out := dirsFromPrompt(prompt)
				tool(p.SessionID, 1, "Matching the two readers' findings", "think")
				tool(p.SessionID, 2, "Rerunning the probes they cite", "execute")
				tool(p.SessionID, 3, "Writing the merged brief", "edit")
				if body := mergeBriefs(prompt); body == "" {
					say(p.SessionID, "The demo agent found no reader's brief to merge.")
				} else if _, msg := call("fs/write_text_file", map[string]any{"sessionId": p.SessionID, "path": filepath.Join(out, "brief.json"), "content": body}); msg != "" {
					say(p.SessionID, "Could not write the brief: "+msg)
				}
				finish(p.SessionID, f.ID, "merge")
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
					{"Recording each probe on base and head", "execute"},
					{"Checking your rules", "think"},
					{"Writing the brief", "edit"},
				} {
					tool(p.SessionID, i+1, s.title, s.kind)
				}
			}
			body := fixture(fmt.Sprintf("%d.json", pr.Number))
			if f := fixedFixture(pr.Number, pr.HeadSHA, "json"); f != "" {
				body = f
			} else if !strings.Contains(prompt, "cannot be used yet") {
				// What "docket sides" would have saved for each probe the
				// brief's figures name.
				for _, r := range recordings(pr.Number) {
					rec, _ := json.MarshalIndent(r, "", "  ")
					if _, msg := call("fs/write_text_file", map[string]any{"sessionId": p.SessionID, "path": filepath.Join(out, "sides", r.Name+".json"), "content": string(rec) + "\n"}); msg != "" {
						say(p.SessionID, "Could not save the recording "+r.Name+": "+msg)
					}
				}
			}
			if body != "" && strings.Contains(prompt, "/lenses.json` is what a panel") {
				body = credit(body, filepath.Join(dir, "lenses.json"))
			}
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

// tendDirs pulls the input and output directories out of a tend prompt.
func tendDirs(prompt string) (dir, out string) {
	for _, ln := range strings.Split(prompt, "\n") {
		if i := strings.Index(ln, "/pr.json"); i >= 0 && dir == "" {
			j := strings.LastIndexAny(ln[:i], "` ")
			dir = ln[j+1 : i]
		}
		if i := strings.Index(ln, "/plan.json"); i >= 0 && out == "" {
			j := strings.LastIndexAny(ln[:i], "` ")
			out = ln[j+1 : i]
		}
	}
	return dir, out
}

func tendPlan(number int) string {
	var p map[string]any
	switch number {
	case 318:
		p = map[string]any{
			"summary": "Renamed curMeta as sam-t asked, and found the test failure: Refresh writes into a map that is nil until the first load. The fix for that is committed; the refresh interval question is yours.",
			"actions": []map[string]any{
				{"id": "a1", "kind": "fix", "commit": commitRename, "threads": []string{"T_318_1"}, "why": "Renames curMeta to currencyMeta in its two uses. go build and go vet pass."},
				{"id": "a2", "kind": "reply", "thread": "T_318_1", "stance": "agrees", "body": "Renamed to `currencyMeta`.", "why": "Says the rename is done."},
				{"id": "a3", "kind": "resolve", "thread": "T_318_1", "why": "The rename answers the thread fully."},
				{"id": "a4", "kind": "fix", "commit": commitNilMap, "checks": []string{"CR_test"}, "why": "TestSettleUsesCachedMeta panics because Refresh writes into currencyMeta before Load has made it. Refresh now makes the map when it is nil. The test passes locally."},
				{"id": "a5", "kind": "reply", "thread": "T_318_2", "stance": "asks", "body": "The interval is hourly for now. Making it configurable means a new setting in the ops config: in this PR, or a follow-up?", "why": "Making it configurable is a design choice, so this asks instead of changing code."},
			},
		}
	case 4140:
		p = map[string]any{
			"summary": "One commit answers both findings from your self-review: every attempt now sends an idempotency key made from the refund id, and the debug log is gone.",
			"actions": []map[string]any{
				{"id": "a1", "kind": "fix", "commit": commitRefundFix, "tasks": []string{"d1", "d2"}, "why": "Passes the idempotency key to gateway.post on every attempt and removes the console.log. The lost-reply probe now passes, and so do the refund tests."},
			},
		}
	case 2230:
		p = map[string]any{
			"summary": "main renamed DatePicker's zone handling while this moved the helpers. I merged main into the branch and kept both changes.",
			"actions": []map[string]any{
				{"id": "a1", "kind": "merge-base", "commit": commitMerge, "why": "One conflict, in DatePicker.tsx: kept the new import path from this branch and the UTC default from main. The tests pass."},
			},
		}
	default:
		return ""
	}
	b, _ := json.MarshalIndent(p, "", "  ")
	return string(b)
}

// gateAnswer is the scripted classifier: a rename and the notes about it run
// on their own; a change to how the cache starts goes to the author.
func gateAnswer(prompt string) string {
	switch {
	case strings.Contains(prompt, "idempotencyKey"):
		return `{"decision": "ask", "reason": "It changes what is sent to the payment gateway, not only a log line. Worth a look before it goes out."}`
	case strings.Contains(prompt, "make(map"):
		return `{"decision": "ask", "reason": "It changes how the cache starts up, not only something a reviewer named. Worth a look."}`
	case strings.Contains(prompt, "kind: reply"):
		return `{"decision": "auto", "reason": "A short note that the requested rename was made."}`
	case strings.Contains(prompt, "kind: resolve"):
		return `{"decision": "auto", "reason": "The rename answers the thread fully."}`
	default:
		return `{"decision": "auto", "reason": "A rename the reviewer asked for, and nothing else."}`
	}
}

// DemoSmallModel is the scripted agent's small model, which the gate picks.
// It reports tokens and no cost; the demo's settings give it a price.
const DemoSmallModel = "Scripted small model (mini)"

type usage struct {
	tokens map[string]int64
	cost   float64
}

// demoUsage is what one turn of each job reports.
var demoUsage = map[string]usage{
	"read": {map[string]int64{"totalTokens": 61200, "inputTokens": 52000, "outputTokens": 9200, "cachedReadTokens": 148000}, 0.84},
	"ask":  {map[string]int64{"totalTokens": 13400, "inputTokens": 12000, "outputTokens": 1400, "cachedReadTokens": 30000}, 0.16},
	"tend": {map[string]int64{"totalTokens": 40500, "inputTokens": 34000, "outputTokens": 6500, "cachedReadTokens": 90000}, 0.52},
	"gate": {map[string]int64{"totalTokens": 4300, "inputTokens": 4100, "outputTokens": 200}, 0},
	// A lens runs on the small model, which reports tokens and no cost.
	"lens":   {map[string]int64{"totalTokens": 18500, "inputTokens": 17000, "outputTokens": 1500}, 0},
	"critic": {map[string]int64{"totalTokens": 30400, "inputTokens": 27000, "outputTokens": 3400, "cachedReadTokens": 60000}, 0.38},
	"merge":  {map[string]int64{"totalTokens": 34800, "inputTokens": 31000, "outputTokens": 3800, "cachedReadTokens": 52000}, 0.41},
}

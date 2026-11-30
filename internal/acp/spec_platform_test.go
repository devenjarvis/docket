package acp_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/acp"
	"github.com/devenjarvis/docket/internal/acp/acptest"
	"github.com/devenjarvis/docket/specs"
)

// wireAgent plays the agent's half of ACP by hand over a pipe, so a test can
// send the exact fs/*, terminal/* requests and session/update notifications
// an example names, and see the client's answers (codes and messages) as
// they go over the wire.
type wireAgent struct {
	t *testing.T
	c *acp.Client
	w io.Writer

	mu       sync.Mutex
	next     int
	waiting  map[string]chan wireFrame
	sessions []string // ids handed out by session/new, in order; then s1, s2, ...
	given    int
	// onPrompt runs while a session/prompt is open, before it is answered.
	onPrompt func(sessionID string)
}

type wireFrame struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *wireError      `json:"error,omitempty"`
}

type wireError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func newWireAgent(t *testing.T, sessions ...string) *wireAgent {
	t.Helper()
	cr, aw := io.Pipe()
	ar, cw := io.Pipe()
	a := &wireAgent{t: t, w: aw, waiting: map[string]chan wireFrame{}, sessions: sessions}
	go a.serve(ar)
	a.c = acp.NewClient(cr, cw, func() error { _ = aw.Close(); return cw.Close() })
	t.Cleanup(func() { _ = a.c.Close() })
	return a
}

func (a *wireAgent) serve(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 64<<20)
	for sc.Scan() {
		var f wireFrame
		if json.Unmarshal(sc.Bytes(), &f) != nil {
			continue
		}
		if f.Method == "" {
			a.mu.Lock()
			ch := a.waiting[string(f.ID)]
			delete(a.waiting, string(f.ID))
			a.mu.Unlock()
			if ch != nil {
				ch <- f
			}
			continue
		}
		go a.handle(f)
	}
}

func (a *wireAgent) send(f wireFrame) {
	f.JSONRPC = "2.0"
	raw, _ := json.Marshal(f)
	a.mu.Lock()
	defer a.mu.Unlock()
	_, _ = a.w.Write(append(raw, '\n'))
}

func (a *wireAgent) respond(id json.RawMessage, v any) {
	raw, _ := json.Marshal(v)
	a.send(wireFrame{ID: id, Result: raw})
}

func (a *wireAgent) notify(sessionID string, update map[string]any) {
	raw, _ := json.Marshal(map[string]any{"sessionId": sessionID, "update": update})
	a.send(wireFrame{Method: "session/update", Params: raw})
}

// call sends one request to the client and waits for its answer.
func (a *wireAgent) call(method string, params any) (json.RawMessage, *wireError) {
	raw, _ := json.Marshal(params)
	ch := make(chan wireFrame, 1)
	a.mu.Lock()
	a.next++
	id := json.RawMessage(strconv.Itoa(5000 + a.next))
	a.waiting[string(id)] = ch
	a.mu.Unlock()
	a.send(wireFrame{ID: id, Method: method, Params: raw})
	select {
	case f := <-ch:
		return f.Result, f.Error
	case <-time.After(30 * time.Second):
		return nil, &wireError{Code: -1, Message: "test: no answer to " + method}
	}
}

func (a *wireAgent) handle(f wireFrame) {
	switch f.Method {
	case "initialize":
		a.respond(f.ID, map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{}, "authMethods": []any{}})
	case "session/new":
		a.mu.Lock()
		var id string
		if a.given < len(a.sessions) {
			id = a.sessions[a.given]
		} else {
			id = "s" + strconv.Itoa(a.given+1)
		}
		a.given++
		a.mu.Unlock()
		a.respond(f.ID, map[string]any{"sessionId": id})
	case "session/prompt":
		var p struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(f.Params, &p)
		if a.onPrompt != nil {
			a.onPrompt(p.SessionID)
		}
		a.respond(f.ID, map[string]any{"stopReason": "end_turn"})
	case "session/cancel":
	default:
		if len(f.ID) > 0 {
			a.send(wireFrame{ID: f.ID, Error: &wireError{Code: -32601, Message: "method not found"}})
		}
	}
}

func specCtx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return c
}

// session initializes the client and opens one session.
func (a *wireAgent) session(s *brine.Step, cwd string) string {
	_, err := a.c.Initialize(specCtx(a.t))
	s.NoError(err)
	sid, err := a.c.NewSession(specCtx(a.t), cwd)
	s.NoError(err)
	return sid
}

// settle gives the client's read loop a moment to handle notifications that
// were written before the last answer.
func settle() { time.Sleep(50 * time.Millisecond) }

func nl(s string) string { return strings.ReplaceAll(s, `\n`, "\n") }

// reviewDirs is a review directory on disk and its review policy.
type reviewDirs struct {
	dir, head, base, scratch, out string
}

func makeReviewDirs(t *testing.T) reviewDirs {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := reviewDirs{dir: filepath.Join(root, "rev")}
	d.head, d.base = filepath.Join(d.dir, "head"), filepath.Join(d.dir, "base")
	d.scratch, d.out = filepath.Join(d.dir, "scratch"), filepath.Join(d.dir, "out")
	for _, p := range []string{d.head, d.base, d.scratch, d.out} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func (d reviewDirs) policy() *acp.Policy {
	return acp.ReviewPolicy(d.dir, d.head, d.base, d.scratch, d.out)
}

func jobPolicy(s *brine.Step, job, dir, head, base, scratch, out string) *acp.Policy {
	switch job {
	case "review":
		return acp.ReviewPolicy(dir, head, base, scratch, out)
	case "ask":
		return acp.AskPolicy(dir, head, base, scratch, out)
	}
	s.Assert(false, "a known job: "+job)
	return nil
}

// ask runs one of the policy's checks the way the spec names it.
func ask(s *brine.Step, p *acp.Policy, action, path string) (string, error) {
	switch action {
	case "read":
		return p.CheckRead(path)
	case "write":
		return p.CheckWrite(path)
	case "run commands in":
		return p.CheckExec(path)
	}
	s.Assert(false, "a known action: "+action)
	return "", nil
}

func outcome(s *brine.Step, err error, want string) {
	switch want {
	case "allowed":
		s.NoError(err)
	case "refused":
		s.Assert(err != nil, "the request is refused")
		s.Assert(errors.Is(err, acp.ErrOutsidePolicy), "the refusal is an outside-policy error")
	default:
		s.Assert(false, "a known outcome: "+want)
	}
}

// terminal runs command through terminal/create, waits for it and reads its
// output.
type terminalResult struct {
	output    string
	truncated bool
	exitCode  *int
	err       *wireError
}

func runTerminal(a *wireAgent, sid, command string, limit int) terminalResult {
	params := map[string]any{"sessionId": sid, "command": command}
	if limit > 0 {
		params["outputByteLimit"] = limit
	}
	res, werr := a.call("terminal/create", params)
	if werr != nil {
		return terminalResult{err: werr}
	}
	var created struct {
		TerminalID string `json:"terminalId"`
	}
	_ = json.Unmarshal(res, &created)
	ref := map[string]string{"sessionId": sid, "terminalId": created.TerminalID}
	res, werr = a.call("terminal/wait_for_exit", ref)
	if werr != nil {
		return terminalResult{err: werr}
	}
	var exit struct {
		ExitCode *int `json:"exitCode"`
	}
	_ = json.Unmarshal(res, &exit)
	res, werr = a.call("terminal/output", ref)
	if werr != nil {
		return terminalResult{err: werr}
	}
	var out struct {
		Output    string `json:"output"`
		Truncated bool   `json:"truncated"`
	}
	_ = json.Unmarshal(res, &out)
	_, _ = a.call("terminal/release", ref)
	return terminalResult{output: out.Output, truncated: out.Truncated, exitCode: exit.ExitCode}
}

// PLAT-015: A read in a session with no policy
func TestPLAT_015(t *testing.T) {
	var a *wireAgent
	var sid string
	var werr *wireError
	brine.Scenario(t, specs.PLAT_015, "47cc", brine.NewSteps().
		Given("an agent session {session} with no policy", func(s *brine.Step) {
			a = newWireAgent(t, s.Str("session"))
			sid = a.session(s, "/work/rev")
			s.Equal(sid, s.Str("session"))
		}).
		When("the agent asks to read {read}", func(s *brine.Step) {
			_, werr = a.call("fs/read_text_file", map[string]any{"sessionId": sid, "path": s.Str("read")})
		}).
		Then("the request fails with code {n}", func(s *brine.Step) {
			s.Assert(werr != nil, "the request fails")
			if werr != nil {
				s.Equal(werr.Code, s.Int("n"))
			}
		}).
		And("the message is {text}", func(s *brine.Step) {
			s.Assert(werr != nil, "the request fails")
			if werr != nil {
				s.Equal(werr.Message, s.Str("text"))
			}
		}))
}

// PLAT-016: What the review policy allows
func TestPLAT_016(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_016, "6697", func(row *brine.RowSpec) *brine.Steps {
		var p *acp.Policy
		var err error
		return brine.NewSteps().
			Given("the {job} policy for review directory {directory} with head {head}, base {base}, scratch {scratch} and out {out}", func(s *brine.Step) {
				p = jobPolicy(s, s.Str("job"), s.Str("directory"), s.Str("head"), s.Str("base"), s.Str("scratch"), s.Str("out"))
			}).
			When("the agent asks to {action} {path}", func(s *brine.Step) {
				_, err = ask(s, p, s.Str("action"), s.Str("path"))
			}).
			Then("the request is {outcome}", func(s *brine.Step) {
				outcome(s, err, s.Str("outcome"))
			})
	})
}

// PLAT-017: A refusal says where the job can write
func TestPLAT_017(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_017, "cc03", func(row *brine.RowSpec) *brine.Steps {
		var p *acp.Policy
		var err error
		return brine.NewSteps().
			Given("the {job} policy for review directory {directory} with head {head}, base {base}, scratch {scratch} and out {out}", func(s *brine.Step) {
				p = jobPolicy(s, s.Str("job"), s.Str("directory"), s.Str("head"), s.Str("base"), s.Str("scratch"), s.Str("out"))
			}).
			When("the agent asks to write {write}", func(s *brine.Step) {
				_, err = p.CheckWrite(s.Str("write"))
			}).
			Then("the error is {error}", func(s *brine.Step) {
				s.Assert(err != nil, "the write is refused")
				if err != nil {
					s.Equal(err.Error(), s.Str("error"))
				}
			})
	})
}

// PLAT-018: A command with no working directory runs in the head checkout
func TestPLAT_018(t *testing.T) {
	var p *acp.Policy
	var dir string
	var err error
	brine.Scenario(t, specs.PLAT_018, "8424", brine.NewSteps().
		Given("the review policy for review directory {directory} with head {head}, base {base}, scratch {scratch} and out {out}", func(s *brine.Step) {
			p = acp.ReviewPolicy(s.Str("directory"), s.Str("head"), s.Str("base"), s.Str("scratch"), s.Str("out"))
		}).
		When("the agent asks to run a command with no working directory", func(s *brine.Step) {
			dir, err = p.CheckExec("")
		}).
		Then("the working directory is {text}", func(s *brine.Step) {
			s.NoError(err)
			s.Equal(dir, s.Str("text"))
		}))
}

// PLAT-019: Symlinks are judged by where they lead
func TestPLAT_019(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_019, "599e", func(row *brine.RowSpec) *brine.Steps {
		var d reviewDirs
		var link string
		var err error
		return brine.NewSteps().
			Given("a review directory on disk whose {dir} directory has a link {link} to {target}", func(s *brine.Step) {
				d = makeReviewDirs(t)
				link = filepath.Join(d.dir, s.Str("dir"), s.Str("link"))
				target := s.Str("target")
				if target == "a missing file" {
					target = filepath.Join(d.dir, "no-such-file")
				}
				s.NoError(os.Symlink(target, link))
			}).
			When("the agent asks to {action} through the link", func(s *brine.Step) {
				p := d.policy()
				switch s.Str("action") {
				case "read":
					// Through a link to a directory: a file inside it.
					_, err = p.CheckRead(filepath.Join(link, "passwd"))
				case "write":
					_, err = p.CheckWrite(link)
				default:
					s.Assert(false, "a known action: "+s.Str("action"))
				}
			}).
			Then("the request is {text} with a message containing {message}", func(s *brine.Step) {
				outcome(s, err, s.Str("text"))
				if err != nil {
					s.Contains(err.Error(), s.Str("message"))
				}
			})
	})
}

// PLAT-020: A read-only lens job asks to write
func TestPLAT_020(t *testing.T) {
	var p *acp.Policy
	var err error
	brine.Scenario(t, specs.PLAT_020, "3889", brine.NewSteps().
		Given("a policy for job {job} that can read {read} and nothing else", func(s *brine.Step) {
			p = &acp.Policy{Job: s.Str("job"), Read: []string{s.Str("read")}}
		}).
		When("the agent asks to write {write}", func(s *brine.Step) {
			_, err = p.CheckWrite(s.Str("write"))
		}).
		Then("the error is {text}", func(s *brine.Step) {
			s.Assert(err != nil, "the write is refused")
			if err != nil {
				s.Equal(err.Error(), s.Str("text"))
			}
		}))
}

// PLAT-021: A job with no command directories asks to run a command
func TestPLAT_021(t *testing.T) {
	var p *acp.Policy
	var err error
	brine.Scenario(t, specs.PLAT_021, "6ce7", brine.NewSteps().
		Given("a policy for job {job} with no directories", func(s *brine.Step) {
			p = &acp.Policy{Job: s.Str("job")}
		}).
		When("the agent asks to run a command in {text}", func(s *brine.Step) {
			_, err = p.CheckExec(s.Str("text"))
		}).
		Then("the error is {text}", func(s *brine.Step) {
			s.Assert(err != nil, "the command is refused")
			if err != nil {
				s.Equal(err.Error(), s.Str("text"))
			}
		}))
}

// PLAT-022: The size limit on one read
func TestPLAT_022(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_022, "7cc5", func(row *brine.RowSpec) *brine.Steps {
		var d reviewDirs
		var path string
		var res json.RawMessage
		var werr *wireError
		return brine.NewSteps().
			Given("a file {file} in the head checkout of {size} bytes", func(s *brine.Step) {
				d = makeReviewDirs(t)
				path = filepath.Join(d.head, s.Str("file"))
				s.NoError(os.WriteFile(path, []byte(strings.Repeat("a", s.Int("size"))), 0o644))
			}).
			When("the agent asks to read it under the review policy", func(s *brine.Step) {
				a := newWireAgent(t)
				sid := a.session(s, d.head)
				a.c.SetPolicy(sid, d.policy())
				res, werr = a.call("fs/read_text_file", map[string]any{"sessionId": sid, "path": path})
			}).
			Then("the read is {outcome} with message {message}", func(s *brine.Step) {
				msg := ""
				if werr != nil {
					msg = werr.Message
				}
				switch s.Str("outcome") {
				case "allowed":
					s.Equal(msg, s.Str("message"))
					var out struct {
						Content string `json:"content"`
					}
					_ = json.Unmarshal(res, &out)
					s.Assert(len(out.Content) > 0, "the file's content comes back")
				case "refused":
					s.Assert(werr != nil, "the read is refused")
					s.Contains(msg, s.Str("message"))
				default:
					s.Assert(false, "a known outcome")
				}
			})
	})
}

// PLAT-023: Reading a range of lines
func TestPLAT_023(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_023, "13ef", func(row *brine.RowSpec) *brine.Steps {
		var d reviewDirs
		var path string
		var res json.RawMessage
		var werr *wireError
		return brine.NewSteps().
			Given("a file in the head checkout holding {holding}", func(s *brine.Step) {
				d = makeReviewDirs(t)
				path = filepath.Join(d.head, "lines.txt")
				s.NoError(os.WriteFile(path, []byte(nl(s.Str("holding"))), 0o644))
			}).
			When("the agent asks to read it from line {line} for {limit} lines", func(s *brine.Step) {
				a := newWireAgent(t)
				sid := a.session(s, d.head)
				a.c.SetPolicy(sid, d.policy())
				res, werr = a.call("fs/read_text_file", map[string]any{
					"sessionId": sid, "path": path, "line": s.Int("line"), "limit": s.Int("limit"),
				})
			}).
			Then("the content is {content}", func(s *brine.Step) {
				s.Assert(werr == nil, fmt.Sprintf("the read succeeds (%v)", werr))
				var out struct {
					Content string `json:"content"`
				}
				_ = json.Unmarshal(res, &out)
				s.Equal(out.Content, nl(s.Str("content")))
			})
	})
}

// commandSession is a client with the review policy over a review directory
// on disk, and one session under it.
func commandSession(t *testing.T, s *brine.Step) (*wireAgent, string) {
	d := makeReviewDirs(t)
	a := newWireAgent(t)
	sid := a.session(s, d.head)
	a.c.SetPolicy(sid, d.policy())
	return a, sid
}

// PLAT-024: The output limit the agent asks for
func TestPLAT_024(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_024, "c1e1", func(row *brine.RowSpec) *brine.Steps {
		var a *wireAgent
		var sid string
		var r terminalResult
		return brine.NewSteps().
			Given("the review policy for a review directory on disk", func(s *brine.Step) {
				a, sid = commandSession(t, s)
			}).
			When("the agent runs {command} with an output limit of {bytes} bytes and waits for it to exit", func(s *brine.Step) {
				r = runTerminal(a, sid, s.Str("command"), s.Int("bytes"))
				s.Assert(r.err == nil, fmt.Sprintf("the command runs (%v)", r.err))
			}).
			Then("the output is {output} and truncated is {truncated}", func(s *brine.Step) {
				s.Equal(r.output, s.Str("output"))
				s.Equal(fmt.Sprint(r.truncated), s.Str("truncated"))
			})
	})
}

// PLAT-025: The default limit
func TestPLAT_025(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_025, "d166", func(row *brine.RowSpec) *brine.Steps {
		var a *wireAgent
		var sid string
		var r terminalResult
		return brine.NewSteps().
			Given("the review policy for a review directory on disk", func(s *brine.Step) {
				a, sid = commandSession(t, s)
			}).
			When("the agent runs a command that prints {size} bytes with no output limit and waits for it to exit", func(s *brine.Step) {
				r = runTerminal(a, sid, fmt.Sprintf("head -c %d /dev/zero | tr '\\0' x", s.Int("size")), 0)
				s.Assert(r.err == nil, fmt.Sprintf("the command runs (%v)", r.err))
			}).
			Then("truncated is {truncated} and the output is {kept} bytes", func(s *brine.Step) {
				s.Equal(fmt.Sprint(r.truncated), s.Str("truncated"))
				s.Equal(len(r.output), s.Int("kept"))
			})
	})
}

// PLAT-026: Commands and their exit codes
func TestPLAT_026(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_026, "350d", func(row *brine.RowSpec) *brine.Steps {
		var a *wireAgent
		var sid string
		var r terminalResult
		return brine.NewSteps().
			Given("the review policy for a review directory on disk", func(s *brine.Step) {
				a, sid = commandSession(t, s)
			}).
			When("the agent runs {command} and waits for it to exit", func(s *brine.Step) {
				r = runTerminal(a, sid, s.Str("command"), 0)
				s.Assert(r.err == nil, fmt.Sprintf("the command runs (%v)", r.err))
			}).
			Then("the output is {output} and the exit code is {code}", func(s *brine.Step) {
				s.Equal(r.output, nl(s.Str("output")))
				s.Assert(r.exitCode != nil, "an exit code")
				if r.exitCode != nil {
					s.Equal(*r.exitCode, s.Int("code"))
				}
			})
	})
}

// PLAT-027: An empty command
func TestPLAT_027(t *testing.T) {
	var a *wireAgent
	var sid string
	var werr *wireError
	brine.Scenario(t, specs.PLAT_027, "aee3", brine.NewSteps().
		Given("the review policy for a review directory on disk", func(s *brine.Step) {
			a, sid = commandSession(t, s)
		}).
		When("the agent runs {runs}", func(s *brine.Step) {
			_, werr = a.call("terminal/create", map[string]any{"sessionId": sid, "command": s.Str("runs")})
		}).
		Then("the request fails with code {n} and message {message}", func(s *brine.Step) {
			s.Assert(werr != nil, "the request fails")
			if werr != nil {
				s.Equal(werr.Code, s.Int("n"))
				s.Equal(werr.Message, s.Str("message"))
			}
		}))
}

// ownTool reports one of the agent's own tool calls, the way an agent that
// does not route through Docket does.
func ownTool(a *wireAgent, sid, id, kind string, complete bool) {
	a.notify(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "own " + kind, "kind": kind, "status": "pending"})
	if complete {
		a.notify(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"})
	}
}

// PLAT-028: Isolation from what the agent did
func TestPLAT_028(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_028, "769b", func(row *brine.RowSpec) *brine.Steps {
		var a *wireAgent
		var iso acp.Isolation
		return brine.NewSteps().
			Given("a new agent client", func(s *brine.Step) {
				a = newWireAgent(t)
			}).
			When("the agent {did}", func(s *brine.Step) {
				did := s.Str("did")
				if did != "has done nothing" {
					d := makeReviewDirs(t)
					file := filepath.Join(d.head, "a.go")
					s.NoError(os.WriteFile(file, []byte("package a\n"), 0o644))
					sid := a.session(s, d.head)
					a.c.SetPolicy(sid, d.policy())
					readThroughDocket := func() {
						_, werr := a.call("fs/read_text_file", map[string]any{"sessionId": sid, "path": file})
						s.Assert(werr == nil, fmt.Sprintf("Docket answers the read (%v)", werr))
					}
					a.onPrompt = func(sid string) {
						switch did {
						case "asked Docket to read a file":
							readThroughDocket()
						case "completed its own read tool call":
							ownTool(a, sid, "own-1", "read", true)
						case "completed its own execute tool call":
							ownTool(a, sid, "own-1", "execute", true)
						case "completed its own read and execute tool calls":
							ownTool(a, sid, "own-1", "read", true)
							ownTool(a, sid, "own-2", "execute", true)
						case "completed its own read tool call and asked Docket to read a file":
							ownTool(a, sid, "own-1", "read", true)
							readThroughDocket()
						case "started its own read tool call that has not completed":
							ownTool(a, sid, "own-1", "read", false)
						default:
							s.Assert(false, "a known action: "+did)
						}
					}
					_, err := a.c.Prompt(specCtx(t), sid, "go", specNop{})
					s.NoError(err)
					settle()
				}
				iso = a.c.Isolation()
			}).
			Then("the isolation state is {state}", func(s *brine.Step) {
				s.Equal(iso.State, s.Str("state"))
			}).
			And("the isolation detail is {detail}", func(s *brine.Step) {
				s.Equal(iso.Detail, s.Str("detail"))
			})
	})
}

type specNop struct{}

func (specNop) Update(acp.SessionUpdate) {}
func (specNop) RequestPermission(context.Context, acp.PermissionRequest) (string, bool) {
	return "", false
}

func usageFor(us []acp.Usage, model string) (acp.Usage, bool) {
	for _, u := range us {
		if u.Model == model {
			return u, true
		}
	}
	return acp.Usage{}, false
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// PLAT-029: Two models on one client
func TestPLAT_029(t *testing.T) {
	var agent *acptest.Agent
	var c *acp.Client
	var usage []acp.Usage
	prompt := func(s *brine.Step, sid string, n int) {
		for i := 0; i < n; i++ {
			_, err := c.Prompt(specCtx(t), sid, "hello", specNop{})
			s.NoError(err)
		}
	}
	brine.Scenario(t, specs.PLAT_029, "f17b", brine.NewSteps().
		Given("an agent on model {model} that reports {input} input, {output} output, {total} total and {cacheread} cache-read tokens and a running cost rising by {n} {text} each turn", func(s *brine.Step) {
			// acptest reports its running cost in USD.
			s.Equal(s.Str("text"), "USD")
			agent = &acptest.Agent{Model: s.Str("model"), CostPerTurn: s.Num("n"), Usage: map[string]any{
				"inputTokens": s.Int("input"), "outputTokens": s.Int("output"),
				"totalTokens": s.Int("total"), "cachedReadTokens": s.Int("cacheread"),
			}}
			cr, aw := io.Pipe()
			ar, cw := io.Pipe()
			go func() { _ = agent.Serve(ar, aw); _ = aw.Close() }()
			c = acp.NewClient(cr, cw, func() error { return cw.Close() })
			t.Cleanup(func() { _ = c.Close() })
			_, err := c.Initialize(specCtx(t))
			s.NoError(err)
		}).
		When("session one runs {turns} turns on {text}", func(s *brine.Step) {
			sid, err := c.NewSession(specCtx(t), "/tmp")
			s.NoError(err)
			s.Equal(c.SessionModel(sid), s.Str("text"))
			prompt(s, sid, s.Int("turns"))
		}).
		And("session two switches to model {model} and runs {turn} turn", func(s *brine.Step) {
			sid, err := c.NewSession(specCtx(t), "/tmp")
			s.NoError(err)
			id := ""
			for _, m := range c.Models() {
				if m.Name == s.Str("model") {
					id = m.ID
				}
			}
			s.Assert(id != "", "the agent offers "+s.Str("model"))
			s.NoError(c.SetModel(specCtx(t), sid, id))
			prompt(s, sid, s.Int("turn"))
			settle()
			usage = c.Usage()
		}).
		Then("the usage for {text} is {turns} turns, {input} input, {output} output, {total} total and {cacheread} cache-read tokens, costing {n} in {text2}", func(s *brine.Step) {
			u, ok := usageFor(usage, s.Str("text"))
			s.Assert(ok, "usage for "+s.Str("text"))
			s.Equal(u.Turns, s.Int("turns"))
			s.Equal(u.Input, int64(s.Int("input")))
			s.Equal(u.Output, int64(s.Int("output")))
			s.Equal(u.Total, int64(s.Int("total")))
			s.Equal(u.CacheRead, int64(s.Int("cacheread")))
			s.Assert(u.HasCost && near(u.Cost, s.Num("n")), fmt.Sprintf("cost %v (has %v) is %v", u.Cost, u.HasCost, s.Num("n")))
			s.Equal(u.Currency, s.Str("text2"))
		}).
		And("the usage for {text} is {turn} turn, {input} input tokens, costing {n} in {text2}", func(s *brine.Step) {
			u, ok := usageFor(usage, s.Str("text"))
			s.Assert(ok, "usage for "+s.Str("text"))
			s.Equal(u.Turns, s.Int("turn"))
			s.Equal(u.Input, int64(s.Int("input")))
			s.Assert(u.HasCost && near(u.Cost, s.Num("n")), fmt.Sprintf("cost %v (has %v) is %v", u.Cost, u.HasCost, s.Num("n")))
			s.Equal(u.Currency, s.Str("text2"))
		}).
		And("the models are listed as {text}", func(s *brine.Step) {
			var ms []string
			for _, u := range usage {
				ms = append(ms, u.Model)
			}
			s.Equal(strings.Join(ms, "; "), s.Str("text"))
		}))
}

// PLAT-030: A turn-ending state update with no total, and repeated running costs
func TestPLAT_030(t *testing.T) {
	var a *wireAgent
	var usage []acp.Usage
	brine.Scenario(t, specs.PLAT_030, "b81f", brine.NewSteps().
		Given("a new agent client", func(s *brine.Step) {
			a = newWireAgent(t, "x")
		}).
		When("session {session} sends a state update whose usage is {input} input, {output} output and {thought} thought tokens", func(s *brine.Step) {
			sid := a.session(s, "/tmp")
			s.Equal(sid, s.Str("session"))
			a.notify(sid, map[string]any{"sessionUpdate": "state_update", "state": "idle", "usage": map[string]any{
				"inputTokens": s.Int("input"), "outputTokens": s.Int("output"), "thoughtTokens": s.Int("thought"),
			}})
		}).
		And("session {session} sends usage updates with cost {n} and then {n2} in {text}", func(s *brine.Step) {
			for _, amount := range []float64{s.Num("n"), s.Num("n2")} {
				a.notify(s.Str("session"), map[string]any{"sessionUpdate": "usage_update", "used": 1000, "size": 200000,
					"cost": map[string]any{"amount": amount, "currency": s.Str("text")}})
			}
		}).
		And("session {session} sends a usage update with no cost", func(s *brine.Step) {
			a.notify(s.Str("session"), map[string]any{"sessionUpdate": "usage_update", "used": 1200, "size": 200000})
			settle()
			usage = a.c.Usage()
		}).
		Then("the usage is {turn} turn with a total of {tokens} tokens", func(s *brine.Step) {
			s.Equal(len(usage), 1)
			if len(usage) != 1 {
				return
			}
			s.Equal(usage[0].Turns, s.Int("turn"))
			s.Equal(usage[0].Total, int64(s.Int("tokens")))
		}).
		And("the cost is {n} in {text}", func(s *brine.Step) {
			s.Assert(len(usage) == 1, "one usage entry")
			if len(usage) != 1 {
				return
			}
			s.Assert(usage[0].HasCost && near(usage[0].Cost, s.Num("n")), fmt.Sprintf("cost %v (has %v) is %v", usage[0].Cost, usage[0].HasCost, s.Num("n")))
			s.Equal(usage[0].Currency, s.Str("text"))
		}))
}

// PLAT-031: The smallest model
func TestPLAT_031(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_031, "8165", func(row *brine.RowSpec) *brine.Steps {
		var ms []acp.ModelInfo
		var pick string
		var ok bool
		return brine.NewSteps().
			Given("an agent offering the models {models}", func(s *brine.Step) {
				for _, m := range strings.Split(s.Str("models"), ";") {
					m = strings.TrimSpace(m)
					ms = append(ms, acp.ModelInfo{ID: m, Name: m})
				}
			}).
			When("the smallest model is picked", func(s *brine.Step) {
				pick, ok = acp.Smallest(ms)
			}).
			Then("the pick is {pick}", func(s *brine.Step) {
				if s.Str("pick") == "none" {
					s.Assert(!ok, "no model is picked")
					return
				}
				s.Assert(ok, "a model is picked")
				s.Equal(pick, s.Str("pick"))
			})
	})
}

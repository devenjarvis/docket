package review_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/acp/acptest"
	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/specs"
)

// The BRIEF engine examples run against a scripted agent whose briefs the
// test chooses. It is this test binary again, started on
// TestBriefSpecAgentProcess with BRIEF_SPEC_AGENT set (the usual helper
// process pattern), so it needs nothing from the shared TestMain. It writes
// brief.json into the out directory the prompt names and logs every prompt.

const briefSpecKey = "acme/payments-api#4127"

// onlyOne is the demo GitHub with one pull request waiting.
type onlyOne struct{ demo.GitHub }

func (g onlyOne) Assigned(ctx context.Context) ([]model.PR, error) {
	all, err := g.GitHub.Assigned(ctx)
	var out []model.PR
	for _, p := range all {
		if p.Key() == briefSpecKey {
			out = append(out, p)
		}
	}
	return out, err
}

type promptLog struct {
	Out    string `json:"out"`
	Prompt string `json:"prompt"`
}

var briefPathRe = regexp.MustCompile(`(/[^\s"'\x60]+)/brief\.json`)

// TestBriefSpecAgentProcess is the scripted agent, not a test.
func TestBriefSpecAgentProcess(t *testing.T) {
	mode := os.Getenv("BRIEF_SPEC_AGENT")
	if mode == "" {
		return
	}
	dir := os.Getenv("BRIEF_SPEC_DIR")
	logPath := filepath.Join(dir, "prompts.jsonl")
	a := &acptest.Agent{}
	a.Reply = func(prompt string) string {
		out := ""
		if m := briefPathRe.FindStringSubmatch(prompt); m != nil {
			out = m[1]
		}
		try := 1
		for _, e := range readPromptLog(logPath) {
			if e.Out == out {
				try++
			}
		}
		if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			b, _ := json.Marshal(promptLog{Out: out, Prompt: prompt})
			_, _ = f.Write(append(b, '\n'))
			_ = f.Close()
		}
		name := ""
		switch mode {
		case "same":
			name = "rest.json"
		case "fix":
			name = "rest.json"
			if try == 1 {
				name = "first.json"
			}
		}
		if name != "" && out != "" {
			if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
				_ = os.MkdirAll(out, 0o755)
				_ = os.WriteFile(filepath.Join(out, "brief.json"), b, 0o644)
			}
		}
		return "Done."
	}
	_ = a.Serve(os.Stdin, os.Stdout)
	os.Exit(0)
}

func readPromptLog(path string) []promptLog {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []promptLog
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		var e promptLog
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

// demoBrief is the demo's brief for the pull request, which holds up.
func demoBrief(t *testing.T) *model.Brief {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "demo", "fixtures", "4127.json"))
	if err != nil {
		t.Fatal(err)
	}
	var br model.Brief
	if err := json.Unmarshal(b, &br); err != nil {
		t.Fatal(err)
	}
	return &br
}

func writeBrief(t *testing.T, path string, b *model.Brief) {
	t.Helper()
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// scriptedRead is one read of the pull request by the scripted agent.
type scriptedRead struct {
	t     *testing.T
	dir   string
	mode  string
	name  string
	setup []func(*review.Engine, string)
	view  *review.View
}

func newScriptedRead(t *testing.T) *scriptedRead {
	return &scriptedRead{t: t, dir: t.TempDir(), name: "test agent"}
}

func (r *scriptedRead) run() {
	t := r.t
	self, _ := os.Executable()
	setup := append([]func(*review.Engine, string){func(e *review.Engine, home string) {
		e.GH = onlyOne{demo.GitHub{Home: home}}
		e.Agent = func() (string, string) {
			return fmt.Sprintf("BRIEF_SPEC_AGENT=%s BRIEF_SPEC_DIR=%q %q -test.run=TestBriefSpecAgentProcess", r.mode, r.dir, self), r.name
		}
	}}, r.setup...)
	eng, _ := start(t, setup...)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if v, ok := eng.Get(briefSpecKey); ok && (v.Status == "ready" || v.Status == "failed") {
			r.view = v
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	if v, ok := eng.Get(briefSpecKey); ok {
		t.Fatalf("%s never finished: status %q", briefSpecKey, v.Status)
	}
	t.Fatalf("%s was never read", briefSpecKey)
}

// prompts are the prompts the agent got for this read.
func (r *scriptedRead) prompts() []string {
	var out []string
	for _, e := range readPromptLog(filepath.Join(r.dir, "prompts.jsonl")) {
		if r.view == nil || r.view.OutDir == "" || e.Out == "" || filepath.Clean(e.Out) == filepath.Clean(r.view.OutDir) {
			out = append(out, e.Prompt)
		}
	}
	return out
}

func (r *scriptedRead) status() string {
	if r.view == nil {
		return ""
	}
	return r.view.Status
}

func (r *scriptedRead) errText() string {
	if r.view == nil {
		return ""
	}
	return r.view.Error
}

func dqs(s string) string { return strings.ReplaceAll(s, "'", `"`) }

func TestBRIEF_029(t *testing.T) {
	r := newScriptedRead(t)
	brine.Scenario(t, specs.BRIEF_029, "1c26", brine.NewSteps().
		Given("an agent named {name} that writes, on every try, a brief whose decision {decision} cites rule {rule}", func(s *brine.Step) {
			r.name, r.mode = s.Str("name"), "same"
			b := demoBrief(t)
			found := false
			for i := range b.Decisions {
				if b.Decisions[i].ID == s.Str("decision") {
					b.Decisions[i].Rule = s.Str("rule")
					found = true
				}
			}
			s.Assert(found, "the demo brief has decision "+s.Str("decision"))
			writeBrief(t, filepath.Join(r.dir, "rest.json"), b)
		}).
		And("the rulebook for the repository has no rule {rule}", func(s *brine.Step) {
			id := s.Str("rule")
			r.setup = append(r.setup, func(e *review.Engine, _ string) {
				if rule, ok := e.Rules.Get(id); ok {
					rule.Status = "retired"
					if _, err := e.Rules.Save(rule, "not for this test"); err != nil {
						t.Fatal(err)
					}
				}
				rs, _ := e.Rules.ForRepo("acme/payments-api")
				if containsRule(rs, id) {
					t.Fatalf("%s is still handed to the agent", id)
				}
			})
		}).
		When("the pull request is read", func(s *brine.Step) { r.run() }).
		Then("the agent is prompted {n} times", func(s *brine.Step) { s.Equal(len(r.prompts()), s.Int("n")) }).
		And("the review's status is {status}", func(s *brine.Step) { s.Equal(r.status(), s.Str("status")) }).
		And("its error starts with {prefix}", func(s *brine.Step) {
			s.Assert(strings.HasPrefix(r.errText(), s.Str("prefix")), fmt.Sprintf("%q starts with %q", r.errText(), s.Str("prefix")))
		}).
		And("its error contains {text}", func(s *brine.Step) { s.Contains(r.errText(), dqs(s.Str("text"))) }))
}

func TestBRIEF_030(t *testing.T) {
	r := newScriptedRead(t)
	brine.Scenario(t, specs.BRIEF_030, "8566", brine.NewSteps().
		Given("an agent named {name} that never writes brief.json", func(s *brine.Step) {
			r.name, r.mode = s.Str("name"), "none"
		}).
		When("the pull request is read", func(s *brine.Step) { r.run() }).
		Then("the agent is prompted {n} times", func(s *brine.Step) { s.Equal(len(r.prompts()), s.Int("n")) }).
		And("the review's status is {status}", func(s *brine.Step) { s.Equal(r.status(), s.Str("status")) }).
		And("its error contains {text}", func(s *brine.Step) { s.Contains(r.errText(), dqs(s.Str("text"))) }))
}

func TestBRIEF_031(t *testing.T) {
	r := newScriptedRead(t)
	brine.Scenario(t, specs.BRIEF_031, "a046", brine.NewSteps().
		Given("an agent that writes a brief with summary {summary} on its first try and a brief with no problems on its second", func(s *brine.Step) {
			r.mode = "fix"
			first := demoBrief(t)
			first.Summary = s.Str("summary")
			writeBrief(t, filepath.Join(r.dir, "first.json"), first)
			writeBrief(t, filepath.Join(r.dir, "rest.json"), demoBrief(t))
		}).
		When("the pull request is read", func(s *brine.Step) { r.run() }).
		Then("the agent is prompted {n} times", func(s *brine.Step) { s.Equal(len(r.prompts()), s.Int("n")) }).
		And("the second prompt starts with {prefix}", func(s *brine.Step) {
			p := r.prompts()
			s.Assert(len(p) >= 2, "a second prompt")
			if len(p) >= 2 {
				s.Assert(strings.HasPrefix(p[1], s.Str("prefix")), fmt.Sprintf("%.80q starts with %q", p[1], s.Str("prefix")))
			}
		}).
		And("the second prompt contains {text}", func(s *brine.Step) {
			p := r.prompts()
			s.Assert(len(p) >= 2, "a second prompt")
			if len(p) >= 2 {
				s.Contains(p[1], dqs(s.Str("text")))
			}
		}).
		And("the review's status is {status}", func(s *brine.Step) { s.Equal(r.status(), s.Str("status")) }))
}

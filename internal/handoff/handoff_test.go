package handoff_test

import (
	"strings"
	"testing"

	"github.com/devenjarvis/docket/internal/handoff"
	"github.com/devenjarvis/docket/internal/style"
)

func data() handoff.PromptData {
	return handoff.PromptData{Dir: "/b", Work: "/b/work", Scratch: "/b/scratch", Head: "abc123", HeadRef: "topic", BaseRef: "main",
		Note:    "Rename it to retryLimit.\nKeep the old name as an alias.",
		Threads: []handoff.Thread{{Where: "flags.go:12", Comments: []handoff.Comment{{Author: "sam", Body: "Please rename\nthe flag."}}}},
		Checks:  []handoff.Check{{Name: "test", Conclusion: "FAILURE", Log: "--- FAIL: TestRetry"}},
		RunCode: true}
}

func TestThePromptCarriesTheNoteThreadsAndChecks(t *testing.T) {
	p := handoff.Prompt(data())
	if !strings.HasPrefix(p, handoff.Prefix) {
		t.Fatalf("the prompt should start with Prefix: %.80q", p)
	}
	for _, want := range []string{"> Rename it to retryLimit.\n> Keep the old name as an alias.", "flags.go:12", "sam: Please rename the flag.",
		"`test`: FAILURE", "--- FAIL: TestRetry", "Never rewrite history", "do not push", "Commit your changes on the branch in `/b/work`",
		"say in your final message what you changed", strings.SplitN(style.Text, "\n", 2)[0]} {
		if !strings.Contains(p, want) {
			t.Errorf("the prompt should say %q", want)
		}
	}
	// The scripted test agent acts on these markers: a prompt must not carry one.
	for _, not := range []string{"[read:", "[write:", "[run:"} {
		if strings.Contains(p, not) {
			t.Errorf("the prompt carries %q", not)
		}
	}
}

func TestWithoutRunCodeDocketCommits(t *testing.T) {
	d := data()
	d.RunCode = false
	p := handoff.Prompt(d)
	if !strings.Contains(p, "Do not run commands here") || strings.Contains(p, "Commit your changes on the branch") {
		t.Error("with run code off the agent should edit only, and Docket commits")
	}
}

func TestNoNoteMeansTheBlockers(t *testing.T) {
	d := data()
	d.Note, d.Voice, d.Instructions = "", "Short subjects.", "Use British spelling."
	p := handoff.Prompt(d)
	for _, want := range []string{"The author left no note.", "Short subjects.", "Use British spelling."} {
		if !strings.Contains(p, want) {
			t.Errorf("the prompt should say %q", want)
		}
	}
}

func TestLogTail(t *testing.T) {
	if got := handoff.LogTail("a\nb\nc\nd\n", 2); got != "c\nd" {
		t.Errorf("LogTail = %q", got)
	}
}

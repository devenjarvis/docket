package brief_test

import (
	"strings"
	"testing"

	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/style"
)

var ws = repo.Workspace{Dir: "/w", Head: "/w/head", Base: "/w/base", Scratch: "/w/scratch", Out: "/w/out"}

// One session reads a change: its prompt names no panel, pair or recording.
func TestTheReadingPromptIsForOneReader(t *testing.T) {
	for _, p := range []string{
		brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true}),
		brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true, Self: true, Previous: true}),
	} {
		for _, not := range []string{"lenses.json", `"lens"`, "reader of a pair", "beforeAfter", " sides ", "slice"} {
			if strings.Contains(p, not) {
				t.Errorf("the reading prompt should not mention %q", not)
			}
		}
	}
}

func TestEveryPromptAPersonReadsTheOutputOfCarriesTheWritingGuide(t *testing.T) {
	head := strings.SplitN(style.Text, "\n", 2)[0]
	for name, p := range map[string]string{
		"review":      brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true}),
		"self-review": brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true, Self: true}),
		"ask":         brief.AskPrompt(ws, "", "Does this retry forever?", true),
	} {
		if !strings.Contains(p, head) || !strings.Contains(p, "Explain it like a teammate") {
			t.Errorf("the %s prompt should carry the writing guide", name)
		}
	}
	if p := brief.Prompt(brief.PromptData{Workspace: ws}); !strings.Contains(p, "write the file and stop") {
		t.Error("the reading prompt should still end by telling the agent to write the file and stop")
	}
}

func TestTheWritingGuideComesBeforeTheVoice(t *testing.T) {
	p := brief.Prompt(brief.PromptData{Workspace: ws, Voice: "Lead with the ask."})
	if g, v := strings.Index(p, "Explain it like a teammate"), strings.Index(p, "Lead with the ask."); g < 0 || v < g {
		t.Errorf("the guide says a later voice guide governs posted text, so the voice must come after it (guide at %d, voice at %d)", g, v)
	}
}

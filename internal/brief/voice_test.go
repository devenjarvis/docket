package brief_test

import (
	"strings"
	"testing"

	"github.com/devenjarvis/docket/internal/brief"
)

const guide = "Never use em dashes. Lead with the ask."

func TestTheVoiceReachesOnlyPromptsThatHaveOne(t *testing.T) {
	for _, p := range []string{
		brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true}),
		brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true, Self: true}),
		brief.CriticPrompt(brief.CriticData{Workspace: ws, RunCode: true}),
	} {
		if strings.Contains(p, "guide below") {
			t.Errorf("a prompt with no voice set should not carry a voice guide: %.80q", p)
		}
	}
}

func TestTheReviewPromptWritesCommentsInTheReviewersVoice(t *testing.T) {
	p := brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true, Voice: guide})
	for _, want := range []string{guide, "in the reviewer's voice", "each option's `comment`", "not what it says"} {
		if !strings.Contains(p, want) {
			t.Errorf("the review prompt should say %q", want)
		}
	}
	if strings.Contains(p, "author's voice") {
		t.Error("a review prompt should not speak of the author's voice")
	}
}

func TestTheSelfReviewPromptKeepsFixInstructionsOutOfTheVoice(t *testing.T) {
	p := brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true, Self: true, Voice: guide})
	for _, want := range []string{guide, "in the author's voice", "the `summary`, and each `ask` option's `comment`", "instruction for a coding agent"} {
		if !strings.Contains(p, want) {
			t.Errorf("the self-review prompt should say %q", want)
		}
	}
}

func TestTheCriticKeepsTheVoice(t *testing.T) {
	p := brief.CriticPrompt(brief.CriticData{Workspace: ws, RunCode: true, Voice: guide})
	if !strings.HasPrefix(p, brief.CriticPrefix) {
		t.Fatalf("the critic prompt should still start with CriticPrefix: %.80q", p)
	}
	if !strings.Contains(p, guide) || !strings.Contains(p, "keep it in that voice") {
		t.Error("the critic should be told to keep rewritten comments in the voice")
	}
}

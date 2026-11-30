package tend

import (
	"strings"
	"testing"
)

func TestRepliesFollowTheAuthorsVoiceWhenThereIsOne(t *testing.T) {
	base := PromptData{Dir: "/d", Work: "/w", Scratch: "/s", Out: "/o", Head: "abc", Login: "octocat"}
	if p := Prompt(base); strings.Contains(p, "guide below") {
		t.Errorf("with no voice set the prompt should not carry a voice guide")
	}
	with := base
	with.Voice = "Never use em dashes."
	p := Prompt(with)
	if !strings.HasPrefix(p, PromptPrefix) {
		t.Fatalf("the prompt should still start with PromptPrefix: %.80q", p)
	}
	for _, want := range []string{"Never use em dashes.", "Write each reply's `body` in the author's voice", "under octocat's name", "the format wins"} {
		if !strings.Contains(p, want) {
			t.Errorf("the tend prompt should say %q", want)
		}
	}
}

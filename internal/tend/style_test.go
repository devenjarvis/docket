package tend

import (
	"strings"
	"testing"
)

func TestTheTendPromptCarriesTheWritingGuide(t *testing.T) {
	p := Prompt(PromptData{Dir: "/d", Work: "/w", Scratch: "/s", Out: "/o", Head: "abc", Login: "octocat", Voice: "Lead with the ask."})
	g, v := strings.Index(p, "Explain it like a teammate"), strings.Index(p, "Lead with the ask.")
	if g < 0 {
		t.Fatal("the tend prompt should carry the writing guide")
	}
	if v < g {
		t.Errorf("the voice should come after the writing guide (guide at %d, voice at %d)", g, v)
	}
	if !strings.Contains(p, "The author reads your `summary` and every `why`") {
		t.Error("the tend prompt should say which of its fields the author reads")
	}
}

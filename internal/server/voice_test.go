package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devenjarvis/docket/internal/config"
)

type voiceState struct {
	Config struct {
		Voice    string `json:"voice"`
		VoiceMax int    `json:"voiceMax"`
	} `json:"config"`
}

func TestSettingsShowAndSaveTheVoice(t *testing.T) {
	ts := serve(t)
	home := os.Getenv("DOCKET_HOME")
	var st voiceState
	getJSON(t, ts, "/api/state", &st)
	if st.Config.Voice != "" || st.Config.VoiceMax != config.MaxVoice {
		t.Fatalf("with no voice file: voice %q, max %d", st.Config.Voice, st.Config.VoiceMax)
	}

	if code, body := postJSON(t, ts, "/api/settings", map[string]any{"voice": "  Lead with the ask.\n"}); code != 200 {
		t.Fatalf("saving a voice: %d %s", code, body)
	}
	b, err := os.ReadFile(filepath.Join(home, config.VoiceFile))
	if err != nil || string(b) != "Lead with the ask.\n" {
		t.Fatalf("voice.md = %q, %v", b, err)
	}
	getJSON(t, ts, "/api/state", &st)
	if st.Config.Voice != "Lead with the ask." {
		t.Errorf("Settings shows %q", st.Config.Voice)
	}

	if code, body := postJSON(t, ts, "/api/settings", map[string]any{"voice": strings.Repeat("x", config.MaxVoice+1)}); code != 400 {
		t.Errorf("a voice over the limit was saved: %d %s", code, body)
	}
	if b, _ := os.ReadFile(filepath.Join(home, config.VoiceFile)); string(b) != "Lead with the ask.\n" {
		t.Errorf("a refused save changed voice.md to %.40q", b)
	}

	if code, body := postJSON(t, ts, "/api/settings", map[string]any{"voice": "   "}); code != 200 {
		t.Fatalf("clearing the voice: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(home, config.VoiceFile)); !os.IsNotExist(err) {
		t.Errorf("an empty voice should remove voice.md, stat says %v", err)
	}
}

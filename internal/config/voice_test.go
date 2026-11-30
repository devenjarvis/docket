package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/devenjarvis/docket/internal/config"
)

func TestVoiceReadsTheFileInDocketsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DOCKET_HOME", home)
	if v := config.Voice(); v != "" {
		t.Fatalf("with no voice file, Voice should be empty, got %q", v)
	}
	if err := os.WriteFile(filepath.Join(home, config.VoiceFile), []byte("\n  Lead with the ask.\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if v := config.Voice(); v != "Lead with the ask." {
		t.Errorf("Voice should be the trimmed file, got %q", v)
	}
}

func TestVoiceCutsALongFileAtMaxVoiceCharacters(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DOCKET_HOME", home)
	long := strings.Repeat("é", config.MaxVoice+50)
	if err := os.WriteFile(filepath.Join(home, config.VoiceFile), []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	v := config.Voice()
	if n := utf8.RuneCountInString(v); n != config.MaxVoice {
		t.Errorf("Voice should keep %d characters, kept %d", config.MaxVoice, n)
	}
	if !utf8.ValidString(v) {
		t.Error("Voice should not cut inside a character")
	}
}

func TestWriteVoiceSavesTrimmedAndRemovesWhenEmpty(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DOCKET_HOME", home)
	if err := config.WriteVoice("  Short sentences.\n\n"); err != nil {
		t.Fatal(err)
	}
	if v, err := config.ReadVoice(); err != nil || v != "Short sentences." {
		t.Fatalf("ReadVoice = %q, %v", v, err)
	}
	if err := config.WriteVoice(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, config.VoiceFile)); !os.IsNotExist(err) {
		t.Errorf("an empty voice should remove the file, stat says %v", err)
	}
	if err := config.WriteVoice(""); err != nil {
		t.Errorf("clearing a voice that is already gone should not fail: %v", err)
	}
}

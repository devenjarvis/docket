package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/devenjarvis/docket/internal/config"
)

// A config.json damaged while Docket runs must not turn settings back to
// their defaults: run-code is on by default, and so is every repository.
func TestReadKeepsLastGoodSettingsWhenTheFileIsDamaged(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DOCKET_HOME", home)
	off := false
	if err := config.Write(config.Config{
		RunCode: &off,
		Repos:   map[string]config.Repo{"acme/ledger": {Off: true}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Read(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(home, "config.json")
	if err := os.WriteFile(p, []byte(`{"run_code": fal`), 0o644); err != nil {
		t.Fatal(err)
	}

	c, err := config.Read()
	if err == nil {
		t.Fatal("Read of a damaged file returned no error")
	}
	if c.RunsIn("acme/ledger") || !c.RepoOff("acme/ledger") {
		t.Fatalf("damaged file fell back to defaults: runs=%v off=%v", c.RunsIn("acme/ledger"), c.RepoOff("acme/ledger"))
	}

	// And a save must not replace the damaged file.
	err = config.Update(func(c *config.Config) error { c.Theme = "dark"; return nil })
	if err == nil {
		t.Fatal("Update wrote over a damaged file")
	}
	b, _ := os.ReadFile(p)
	if string(b) != `{"run_code": fal` {
		t.Fatalf("damaged file was rewritten: %s", b)
	}
}

func TestUpdateSavesNothingWhenTheChangeFails(t *testing.T) {
	t.Setenv("DOCKET_HOME", t.TempDir())
	if err := config.Write(config.Config{Theme: "light"}); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("no")
	err := config.Update(func(c *config.Config) error { c.Theme = "dark"; return boom })
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if c, _ := config.Read(); c.Theme != "light" {
		t.Fatalf("theme = %q, want light", c.Theme)
	}
}

func TestPollHasACeiling(t *testing.T) {
	if got := (config.Config{PollSeconds: 9223372037}).Poll(); got != config.MaxPollSeconds {
		t.Fatalf("Poll() = %d, want %d", got, config.MaxPollSeconds)
	}
	if got := (config.Config{PollSeconds: 300}).Poll(); got != 300 {
		t.Fatalf("Poll() = %d, want 300", got)
	}
}

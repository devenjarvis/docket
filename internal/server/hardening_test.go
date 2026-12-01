package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A rule's id names its file, so an id that names a path is refused.
func TestRuleIDCannotNameAPath(t *testing.T) {
	ts := serve(t)
	home := os.Getenv("DOCKET_HOME")
	for _, id := range []string{"../../escaped", "a/b", "..", ".hidden"} {
		code, body := postJSON(t, ts, "/api/rule", map[string]any{"id": id, "text": "x"})
		if code != 400 {
			t.Errorf("id %q: status %d, want 400 (%s)", id, code, body)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(home), "escaped.md")); err == nil {
		t.Fatal("a rule was written outside the Docket home")
	}
	if code, body := postJSON(t, ts, "/api/rule", map[string]any{"text": "A new rule."}); code != 200 {
		t.Fatalf("a rule with no id: status %d (%s)", code, body)
	}
}

// A settings save on a damaged config.json answers 500 and leaves the file.
func TestSettingsLeaveADamagedConfigAlone(t *testing.T) {
	ts := serve(t)
	p := filepath.Join(os.Getenv("DOCKET_HOME"), "config.json")
	if err := os.WriteFile(p, []byte(`{"repos": `), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _ := postJSON(t, ts, "/api/settings", map[string]any{"theme": "dark"}); code != 500 {
		t.Fatalf("settings: status %d, want 500", code)
	}
	if code, _ := postJSON(t, ts, "/api/repo", map[string]any{"repo": "acme/ledger", "off": true}); code != 500 {
		t.Fatalf("repo: status %d, want 500", code)
	}
	if b, _ := os.ReadFile(p); string(b) != `{"repos": ` {
		t.Fatalf("damaged config was rewritten: %s", b)
	}
}

func TestEveryAnswerCarriesTheSecurityHeaders(t *testing.T) {
	ts := serve(t)
	for _, path := range []string{"/", "/static/app.js", "/api/state"} {
		res, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", path, got)
		}
		if got := res.Header.Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s: X-Frame-Options = %q", path, got)
		}
	}
}

func TestLogTailSurvivesAVeryLongLine(t *testing.T) {
	ts := serve(t)
	log := "first\n" + strings.Repeat("x", 2<<20) + "\nlast\n"
	if err := os.WriteFile(filepath.Join(os.Getenv("DOCKET_HOME"), "docket.log"), []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
	var out struct{ Lines []string }
	if code := getJSON(t, ts, "/api/logtail", &out); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(out.Lines) != 3 || out.Lines[2] != "last" || len(out.Lines[1]) > 20<<10 {
		t.Fatalf("got %d lines, last %q", len(out.Lines), out.Lines[len(out.Lines)-1])
	}
}

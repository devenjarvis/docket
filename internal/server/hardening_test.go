package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The rulebook, the time tracking and the spot-checks are gone, and so are
// their endpoints.
func TestRemovedEndpointsAreGone(t *testing.T) {
	ts := serve(t)
	for _, path := range []string{"/api/rule", "/api/time", "/api/audit"} {
		if code, _ := postJSON(t, ts, path, map[string]any{}); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: status %d, want it gone", path, code)
		}
	}
	res, err := http.Get(ts.URL + "/api/rules")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("GET /api/rules: status %d, want 404", res.StatusCode)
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

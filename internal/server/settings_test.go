package server_test

import (
	"testing"

	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/internal/server"
)

func TestRepoSettings(t *testing.T) {
	ts := serve(t)
	if code, body := postJSON(t, ts, "/api/repo", map[string]any{"repo": "not a repo", "off": true}); code != 400 {
		t.Fatalf("a bad name: %d %s", code, body)
	}
	if code, body := postJSON(t, ts, "/api/repo", map[string]any{"repo": "acme/ledger", "tend": "sometimes"}); code != 400 {
		t.Fatalf("a bad tend mode: %d %s", code, body)
	}
	if code, body := postJSON(t, ts, "/api/repo", map[string]any{"repo": "https://github.com/acme/ledger", "off": true, "runCode": "off", "tend": "ask"}); code != 200 {
		t.Fatalf("set: %d %s", code, body)
	}
	c, _ := config.Read()
	if !c.RepoOff("acme/ledger") || c.RunsIn("acme/ledger") || c.TendIn("acme/ledger") != "ask" || !c.RunsIn("acme/web-app") {
		t.Fatalf("config after set: %+v", c.Repos)
	}
	var out struct{ Repos []server.RepoRow }
	getJSON(t, ts, "/api/repos", &out)
	found := false
	for _, r := range out.Repos {
		if r.Repo == "acme/ledger" {
			found = r.Off && r.RunCode == "off" && r.Tend == "ask"
		}
	}
	if !found {
		t.Fatalf("repos = %+v", out.Repos)
	}
	// Back to the defaults leaves nothing behind.
	postJSON(t, ts, "/api/repo", map[string]any{"repo": "acme/ledger", "off": false, "runCode": "default", "tend": "default"})
	if c, _ := config.Read(); len(c.Repos) != 0 {
		t.Fatalf("defaults should clear the entry: %+v", c.Repos)
	}
}

func TestSettingsValidatesNewFields(t *testing.T) {
	ts := serve(t)
	if code, _ := postJSON(t, ts, "/api/settings", map[string]any{"concurrency": 9}); code != 400 {
		t.Fatalf("concurrency 9 accepted")
	}
	if code, body := postJSON(t, ts, "/api/settings", map[string]any{"concurrency": 3, "notifyOff": []string{"activity"},
		"agentPath": []string{" /opt/bin ", ""}}); code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	c, _ := config.Read()
	if c.Workers() != 3 || c.Notifies("activity") || !c.Notifies("read") || len(c.AgentPath) != 1 || c.AgentPath[0] != "/opt/bin" {
		t.Fatalf("config = %+v", c)
	}
}

func TestData(t *testing.T) {
	ts := serve(t)
	var d struct {
		Parts []struct{ Path string }
	}
	if code := getJSON(t, ts, "/api/data", &d); code != 200 || len(d.Parts) == 0 {
		t.Fatalf("data: %d %+v", code, d)
	}
	for _, p := range d.Parts {
		if p.Path == "ledger.jsonl" || p.Path == "lenses" || p.Path == "map.json" {
			t.Errorf("the data list still names %s", p.Path)
		}
	}
	for _, gone := range []string{"/api/metrics", "/api/ledger", "/api/lenses"} {
		if code := getJSON(t, ts, gone, &struct{}{}); code != 404 && code != 405 {
			t.Errorf("GET %s = %d, want it gone", gone, code)
		}
	}
}

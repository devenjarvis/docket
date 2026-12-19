package server_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/specs"
)

// The test binary doubles as the scripted ACP agent (demo.ServeAgent), the
// way the review package's tests run it, so a review can really be read.
func TestMain(m *testing.M) {
	if os.Getenv("DOCKET_TEST_AGENT") == "1" {
		_ = demo.ServeAgent(os.Stdin, os.Stdout)
		return
	}
	os.Exit(m.Run())
}

// roundingKey is the demo's rounding change.
const roundingKey = "acme/ledger#311"

// readWorld is the server over the demo pull requests with the scripted
// agent running.
type readWorld struct {
	eng *review.Engine
	api *apiWorld
}

// newReadWorld starts Docket over the demo with the scripted agent, and
// waits until the demo's rounding change has been read.
func newReadWorld(t *testing.T, s *brine.Step) *readWorld {
	home := t.TempDir()
	t.Setenv("DOCKET_HOME", home)
	t.Setenv("DOCKET_DEMO_STEP_MS", "1")
	g := demo.GitHub{Home: home}
	eng := newEngine(t, home, g, demo.Checkout{Home: home})
	self, err := os.Executable()
	s.NoError(err)
	eng.Agent = func() (string, string) { return fmt.Sprintf("DOCKET_TEST_AGENT=1 %q", self), "test agent" }
	eng.Inbox = g
	srv := newServer(t, eng, home)
	ctx, cancel := context.WithCancel(context.Background())
	// Cleanups run last-registered first: stop the engine and the server
	// before the home directory is removed.
	t.Cleanup(srv.Wait)
	t.Cleanup(func() { cancel(); eng.Wait() })
	eng.Start(ctx, 2, time.Hour)

	deadline := time.Now().Add(20 * time.Second)
	added := false
	for {
		v, ok := eng.Get(roundingKey)
		if !ok && !added {
			_, err := eng.Add(ctx, roundingKey)
			s.NoError(err)
			added = true
		}
		if ok && v.Status == "ready" {
			break
		}
		if ok && v.Status == "failed" {
			s.Assert(false, roundingKey+" failed to be read: "+v.Error)
			break
		}
		if time.Now().After(deadline) {
			s.Assert(false, roundingKey+" was never read")
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return &readWorld{eng: eng, api: &apiWorld{eng: eng, srv: srv, h: srv.Handler()}}
}

// num reads a JSON number field of obj as an int, -1 when it is missing.
func num(obj map[string]any, field string) int {
	if f, ok := obj[field].(float64); ok {
		return int(f)
	}
	return -1
}

// sizeIs checks "the size is logic ..., tests ..., config and docs ...,
// generated ..., in all ..." against a JSON size.
func sizeIs(s *brine.Step, size map[string]any) {
	s.Assert(size != nil, "there is a size")
	s.Equal(num(size, "logic"), s.Int("logic"))
	s.Equal(num(size, "tests"), s.Int("tests"))
	s.Equal(num(size, "config"), s.Int("config"))
	s.Equal(num(size, "generated"), s.Int("generated"))
	s.Equal(num(size, "total"), s.Int("total"))
}

// filesOfKind checks "the files of kind K are "a, b"" against a JSON size.
func filesOfKind(s *brine.Step, size map[string]any) {
	files, _ := size["files"].(map[string]any)
	s.Equal(text(files[s.Str("kind")]), s.Str("paths"))
}

// SIZE-009: The review page has the size
func TestSIZE_009(t *testing.T) {
	var w *readWorld
	var size map[string]any
	brine.Scenario(t, specs.SIZE_009, "fca8", brine.NewSteps().
		Given("the demo's rounding change has been read", func(s *brine.Step) { w = newReadWorld(t, s) }).
		When("its review is opened", func(s *brine.Step) {
			page := w.api.get("/api/review?key=" + url.QueryEscape(roundingKey))
			s.Equal(w.api.code, http.StatusOK)
			summary, _ := page["summary"].(map[string]any)
			size, _ = summary["size"].(map[string]any)
		}).
		Then("the size is logic {logic}, tests {tests}, config and docs {config}, generated {generated}, in all {total}", func(s *brine.Step) {
			sizeIs(s, size)
		}).
		And("the files of kind {kind} are {paths}", func(s *brine.Step) { filesOfKind(s, size) }))
}

// SIZE-010: The inbox row has the size
func TestSIZE_010(t *testing.T) {
	var w *readWorld
	var rows map[string]map[string]any
	brine.Scenario(t, specs.SIZE_010, "3d39", brine.NewSteps().
		Given("the demo's rounding change has been read", func(s *brine.Step) { w = newReadWorld(t, s) }).
		When("the inbox is opened", func(s *brine.Step) { rows = w.api.inbox() }).
		Then("the row {key} has logic {logic} of {total} changed lines", func(s *brine.Step) {
			r, ok := rows[s.Str("key")]
			s.Assert(ok, "there is a row "+s.Str("key"))
			size, _ := r["size"].(map[string]any)
			s.Assert(size != nil, "the row has a size")
			s.Equal(num(size, "logic"), s.Int("logic"))
			s.Equal(num(size, "total"), s.Int("total"))
		}))
}

// SIZE-011: My own pull request has no size
func TestSIZE_011(t *testing.T) {
	var w *readWorld
	var rows map[string]map[string]any
	brine.Scenario(t, specs.SIZE_011, "74ad", brine.NewSteps().
		Given("the demo's rounding change has been read", func(s *brine.Step) { w = newReadWorld(t, s) }).
		When("the inbox is opened", func(s *brine.Step) { rows = w.api.inbox() }).
		Then("the row {key} has {has} size", func(s *brine.Step) {
			r, ok := rows[s.Str("key")]
			s.Assert(ok, "there is a row "+s.Str("key"))
			size, present := r["size"]
			has := "a"
			if !present || size == nil {
				has = "no"
			}
			s.Equal(has, s.Str("has"))
		}))
}

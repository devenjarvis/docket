package server_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/specs"
)

// webhookKey is the demo's webhook retry change.
const webhookKey = "acme/payments-api#4127"

// shapeWorld is the server over the demo pull requests with the scripted
// agent running, once the demo's webhook retry change has been read.
type shapeWorld struct {
	api *apiWorld
	// m is the review's map, nil when it has none.
	m map[string]any
	// missing says why there is no map.
	missing string
}

// newShapeWorld starts Docket over the demo with the scripted agent, and
// waits until the demo's webhook retry change has been read.
func newShapeWorld(t *testing.T, s *brine.Step) *shapeWorld {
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
	t.Cleanup(srv.Wait)
	t.Cleanup(func() { cancel(); eng.Wait() })
	eng.Start(ctx, 2, time.Hour)

	deadline := time.Now().Add(20 * time.Second)
	added := false
	for {
		v, ok := eng.Get(webhookKey)
		if !ok && !added {
			_, err := eng.Add(ctx, webhookKey)
			s.NoError(err)
			added = true
		}
		if ok && v.Status == "ready" {
			break
		}
		if ok && v.Status == "failed" {
			s.Assert(false, webhookKey+" failed to be read: "+v.Error)
			break
		}
		if time.Now().After(deadline) {
			s.Assert(false, webhookKey+" was never read")
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return &shapeWorld{api: &apiWorld{eng: eng, srv: srv, h: srv.Handler()}}
}

// open opens the review and keeps its map.
func (w *shapeWorld) open(s *brine.Step) {
	page := w.api.get("/api/review?key=" + url.QueryEscape(webhookKey))
	s.Equal(w.api.code, http.StatusOK)
	w.m, _ = page["map"].(map[string]any)
	if w.m == nil {
		var keys []string
		for k := range page {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		w.missing = "the review has no map; its fields are " + strings.Join(keys, ", ")
	}
}

func (w *shapeWorld) list(field string) []map[string]any {
	var out []map[string]any
	l, _ := w.m[field].([]any)
	for _, e := range l {
		if o, ok := e.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

func (w *shapeWorld) mapBox(s *brine.Step, name string) map[string]any {
	s.Assert(w.m != nil, w.missing)
	var names []string
	for _, b := range w.list("boxes") {
		if text(b["name"]) == name {
			return b
		}
		names = append(names, text(b["name"]))
	}
	s.Assert(false, "the map has a box "+name+"; it has "+strings.Join(names, ", "))
	return map[string]any{}
}

func (w *shapeWorld) mapLine(s *brine.Step, from, to string) map[string]any {
	s.Assert(w.m != nil, w.missing)
	for _, l := range w.list("lines") {
		if text(l["from"]) == from && text(l["to"]) == to {
			return l
		}
	}
	s.Assert(false, "the map has a line from "+from+" to "+to)
	return map[string]any{}
}

// SHAPE-016: The demo's webhook retry change has a map
func TestSHAPE_016(t *testing.T) {
	var w *shapeWorld
	brine.Scenario(t, specs.SHAPE_016, "c39c", brine.NewSteps().
		Given("the demo's webhook retry change has been read", func(s *brine.Step) { w = newShapeWorld(t, s) }).
		When("the reviewer opens its review", func(s *brine.Step) { w.open(s) }).
		Then("its map has {boxes} boxes", func(s *brine.Step) {
			s.Assert(w.m != nil, w.missing)
			s.Equal(len(w.list("boxes")), s.Int("boxes"))
		}).
		And("the boxes in order are {are}", func(s *brine.Step) {
			var names []string
			for _, b := range w.list("boxes") {
				names = append(names, text(b["name"]))
			}
			s.Equal(strings.Join(names, ", "), s.Str("are"))
		}))
}

// SHAPE-017: Boxes and lines on the demo's map
func TestSHAPE_017(t *testing.T) {
	brine.ScenarioRows(t, specs.SHAPE_017, "9a18", func(row *brine.RowSpec) *brine.Steps {
		var w *shapeWorld
		return brine.NewSteps().
			Given("the demo's webhook retry change has been read", func(s *brine.Step) { w = newShapeWorld(t, s) }).
			When("the reviewer opens its review", func(s *brine.Step) { w.open(s) }).
			Then("the box {box} is {status} in the lane {lane}", func(s *brine.Step) {
				b := w.mapBox(s, s.Str("box"))
				s.Equal(text(b["status"]), s.Str("status"))
				s.Equal(text(b["lane"]), s.Str("lane"))
			})
	})
}

// SHAPE-018: The demo's inferred line
func TestSHAPE_018(t *testing.T) {
	var w *shapeWorld
	brine.Scenario(t, specs.SHAPE_018, "fb8c", brine.NewSteps().
		Given("the demo's webhook retry change has been read", func(s *brine.Step) { w = newShapeWorld(t, s) }).
		When("the reviewer opens its review", func(s *brine.Step) { w.open(s) }).
		Then("the line from {text} to {text2} is inferred, {inferred}, at {text3}", func(s *brine.Step) {
			l := w.mapLine(s, s.Str("text"), s.Str("text2"))
			s.Equal(text(l["inferred"]), "true")
			s.Equal(text(l["kind"]), s.Str("inferred"))
			s.Equal(text(l["at"]), s.Str("text3"))
		}).
		And("the line from {text} to {text2} is {text3}", func(s *brine.Step) {
			l := w.mapLine(s, s.Str("text"), s.Str("text2"))
			s.Equal(text(l["status"]), s.Str("text3"))
		}))
}

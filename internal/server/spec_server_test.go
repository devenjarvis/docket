package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/internal/rules"
	"github.com/devenjarvis/docket/internal/server"
	"github.com/devenjarvis/docket/specs"
)

// apiWorld is "the server": Docket's handler over the demo pull requests,
// with no agent running, its engine reading per-repository settings from
// the saved config.
type apiWorld struct {
	eng  *review.Engine
	srv  *server.Server
	h    http.Handler
	code int
	body string
	obj  map[string]any
	// it is the row the last "row ... has" step named, for "it has".
	it map[string]any
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func newAPI(t *testing.T) *apiWorld {
	home := t.TempDir()
	t.Setenv("DOCKET_HOME", home)
	rs, err := rules.Open(home)
	must(err)
	g := demo.GitHub{Home: home}
	eng := review.New(home, g, demo.Checkout{Home: home}, rs)
	eng.Inbox = g
	cfg := func() config.Config { c, _ := config.Read(); return c }
	eng.RepoOff = func(r string) bool { return cfg().RepoOff(r) }
	eng.TendMode = func(r string) string { return cfg().TendIn(r) }
	eng.SelfMode = func(r string) string { return cfg().SelfIn(r) }
	eng.RunCode = func(r string) bool { return cfg().RunsIn(r) }
	eng.Strategy = func(r string) string { return cfg().StrategyIn(r) }
	must(eng.Sync(context.Background()))
	srv := server.New(eng, rs, home)
	// A settings change resyncs in the background: let it finish before the
	// home directory is removed.
	t.Cleanup(srv.Wait)
	return &apiWorld{eng: eng, srv: srv, h: srv.Handler()}
}

func (w *apiWorld) do(method, path, body string) {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, req)
	w.code = rec.Code
	w.body = rec.Body.String()
	w.obj = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &w.obj)
}

func (w *apiWorld) post(path string, v any) {
	b, err := json.Marshal(v)
	must(err)
	w.do(http.MethodPost, path, string(b))
}

func (w *apiWorld) get(path string) map[string]any {
	w.do(http.MethodGet, path, "")
	return w.obj
}

// text renders a JSON value the way the spec writes it.
func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = text(e)
		}
		return strings.Join(parts, ", ")
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func (w *apiWorld) errText() string { return text(w.obj["error"]) }

func (w *apiWorld) config() map[string]any {
	st := w.get("/api/state")
	c, _ := st["config"].(map[string]any)
	return c
}

func rowsOf(obj map[string]any, field, keyField string) map[string]map[string]any {
	out := map[string]map[string]any{}
	list, _ := obj[field].([]any)
	for _, e := range list {
		if r, ok := e.(map[string]any); ok {
			out[text(r[keyField])] = r
		}
	}
	return out
}

func (w *apiWorld) inbox() map[string]map[string]any {
	return rowsOf(w.get("/api/state"), "inbox", "key")
}

func (w *apiWorld) repos() map[string]map[string]any {
	return rowsOf(w.get("/api/repos"), "repos", "repo")
}

func (w *apiWorld) mustOK(what string) {
	if w.code != http.StatusOK {
		panic(what + ": " + strconv.Itoa(w.code) + " " + w.body)
	}
}

// add posts a pasted reference.
func (w *apiWorld) add(path, ref string) { w.post(path, map[string]any{"ref": ref}) }

// snooze snoozes (or, with kind "", wakes) a pull request.
func (w *apiWorld) snooze(key, kind string) {
	w.post("/api/snooze", map[string]any{"key": key, "kind": kind})
}

// rowHas checks the named row has field value, and makes it "it".
func (w *apiWorld) rowHas(s *brine.Step, rows map[string]map[string]any, key, field, want string) {
	r, ok := rows[key]
	s.Assert(ok, "there is a row "+strconv.Quote(key))
	w.it = r
	s.Equal(text(r[field]), want)
}

func (w *apiWorld) itHas(s *brine.Step, field, want string) {
	s.Assert(w.it != nil, "there is a row")
	s.Equal(text(w.it[field]), want)
}

// guardWorld is the guard in front of the server.
type guardWorld struct {
	h    http.Handler
	code int
	body string
}

func newGuard(t *testing.T) *guardWorld {
	return &guardWorld{h: server.LocalOnly(newAPI(t).h)}
}

// send makes a request through the guard: a read of the state for GET and
// HEAD, and a change with an empty JSON body to Docket's page (/) for anything
// else, which answers any method, so the status is the guard's doing.
func (g *guardWorld) send(method, host, ctype string, hdr map[string]string) {
	path, body := "/api/state", ""
	if method != http.MethodGet && method != http.MethodHead {
		path, body = "/", "{}"
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = host
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	g.code = rec.Code
	g.body = strings.TrimSpace(rec.Body.String())
}

// API-001: Requests by Host
func TestAPI_001(t *testing.T) {
	brine.ScenarioRows(t, specs.API_001, "0ba1", func(row *brine.RowSpec) *brine.Steps {
		var g *guardWorld
		return brine.NewSteps().
			Given("the guard in front of the server", func(s *brine.Step) { g = newGuard(t) }).
			When("a GET request arrives for host {host}", func(s *brine.Step) {
				g.send(http.MethodGet, s.Str("host"), "", nil)
			}).
			Then("the status is {status}", func(s *brine.Step) { s.Equal(g.code, s.Int("status")) })
	})
}

// API-002: The text of a refusal by Host
func TestAPI_002(t *testing.T) {
	var g *guardWorld
	brine.Scenario(t, specs.API_002, "355c", brine.NewSteps().
		Given("the guard in front of the server", func(s *brine.Step) { g = newGuard(t) }).
		When("a GET request arrives for host {host}", func(s *brine.Step) {
			g.send(http.MethodGet, s.Str("host"), "", nil)
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(g.code, s.Int("n")) }).
		And("the body is {text}", func(s *brine.Step) { s.Equal(g.body, s.Str("text")) }))
}

// API-003: Requests by where they came from
func TestAPI_003(t *testing.T) {
	brine.ScenarioRows(t, specs.API_003, "f525", func(row *brine.RowSpec) *brine.Steps {
		var g *guardWorld
		return brine.NewSteps().
			Given("the guard in front of the server", func(s *brine.Step) { g = newGuard(t) }).
			When("a JSON POST arrives for host {host} with header {header} set to {value}", func(s *brine.Step) {
				g.send(http.MethodPost, s.Str("host"), "application/json", map[string]string{s.Str("header"): s.Str("value")})
			}).
			Then("the status is {status}", func(s *brine.Step) { s.Equal(g.code, s.Int("status")) })
	})
}

// API-004: The text of a refusal of another site
func TestAPI_004(t *testing.T) {
	var g *guardWorld
	brine.Scenario(t, specs.API_004, "18b6", brine.NewSteps().
		Given("the guard in front of the server", func(s *brine.Step) { g = newGuard(t) }).
		When("a JSON POST arrives for host {host} with header {header} set to {text}", func(s *brine.Step) {
			g.send(http.MethodPost, s.Str("host"), "application/json", map[string]string{s.Str("header"): s.Str("text")})
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(g.code, s.Int("n")) }).
		And("the body is {text}", func(s *brine.Step) { s.Equal(g.body, s.Str("text")) }))
}

// API-005: Requests by method and content type
func TestAPI_005(t *testing.T) {
	brine.ScenarioRows(t, specs.API_005, "eca8", func(row *brine.RowSpec) *brine.Steps {
		var g *guardWorld
		return brine.NewSteps().
			Given("the guard in front of the server", func(s *brine.Step) { g = newGuard(t) }).
			When("a {method} request arrives for host {host} with content type {type}", func(s *brine.Step) {
				g.send(s.Str("method"), s.Str("host"), s.Str("type"), nil)
			}).
			Then("the status is {status}", func(s *brine.Step) { s.Equal(g.code, s.Int("status")) })
	})
}

// API-006: A settings change that is a JSON string, not an object
func TestAPI_006(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_006, "7bf4", brine.NewSteps().
		Given("the server", func(s *brine.Step) { w = newAPI(t) }).
		When("the JSON string {string} is posted to {text}", func(s *brine.Step) {
			b, err := json.Marshal(s.Str("string"))
			must(err)
			w.do(http.MethodPost, s.Str("text"), string(b))
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
		And("the {text} field begins with {text2}", func(s *brine.Step) {
			got := text(w.obj[s.Str("text")])
			s.Assert(strings.HasPrefix(got, s.Str("text2")), "the field is "+strconv.Quote(got))
		}))
}

// API-007: Defaults in the state
func TestAPI_007(t *testing.T) {
	brine.ScenarioRows(t, specs.API_007, "d92e", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		var cfg map[string]any
		return brine.NewSteps().
			Given("the server with no saved settings", func(s *brine.Step) { w = newAPI(t) }).
			When("the state is fetched", func(s *brine.Step) { cfg = w.config() }).
			Then("the config field {field} is {value}", func(s *brine.Step) {
				s.Equal(text(cfg[s.Str("field")]), s.Str("value"))
			})
	})
}

// API-008: The choices the Settings page offers
func TestAPI_008(t *testing.T) {
	var w *apiWorld
	var st map[string]any
	brine.Scenario(t, specs.API_008, "74f0", brine.NewSteps().
		Given("the server with no saved settings", func(s *brine.Step) { w = newAPI(t) }).
		When("the state is fetched", func(s *brine.Step) { st = w.get("/api/state") }).
		Then("its {its} are {are}", func(s *brine.Step) { s.Equal(text(st[s.Str("its")]), s.Str("are")) }).
		And("its {its} are {are}", func(s *brine.Step) { s.Equal(text(st[s.Str("its")]), s.Str("are")) }))
}

// API-009: The poll interval
func TestAPI_009(t *testing.T) {
	brine.ScenarioRows(t, specs.API_009, "b7ee", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("{text} {seconds} is posted to {text2}", func(s *brine.Step) {
				w.post(s.Str("text2"), map[string]any{s.Str("text"): s.Int("seconds")})
			}).
			Then("the status is {status}", func(s *brine.Step) { s.Equal(w.code, s.Int("status")) })
	})
}

// API-010: How many are read at once
func TestAPI_010(t *testing.T) {
	brine.ScenarioRows(t, specs.API_010, "94f3", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("{text} {n} is posted to {text2}", func(s *brine.Step) {
				w.post(s.Str("text2"), map[string]any{s.Str("text"): s.Int("n")})
			}).
			Then("the status is {status}", func(s *brine.Step) { s.Equal(w.code, s.Int("status")) })
	})
}

// API-011: A saved number is what the state shows
func TestAPI_011(t *testing.T) {
	var w *apiWorld
	var cfg map[string]any
	brine.Scenario(t, specs.API_011, "25b3", brine.NewSteps().
		Given("the server", func(s *brine.Step) { w = newAPI(t) }).
		When("{text} {n} is posted to {text2}", func(s *brine.Step) {
			w.post(s.Str("text2"), map[string]any{s.Str("text"): s.Int("n")})
			w.mustOK("save")
		}).
		And("the state is fetched", func(s *brine.Step) { cfg = w.config() }).
		Then("the config field {field} is {text}", func(s *brine.Step) {
			s.Equal(text(cfg[s.Str("field")]), s.Str("text"))
		}))
}

// API-012: Tend and self-review modes
func TestAPI_012(t *testing.T) {
	brine.ScenarioRows(t, specs.API_012, "5a3f", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("{field} {value} is posted to {text}", func(s *brine.Step) {
				w.post(s.Str("text"), map[string]any{s.Str("field"): s.Str("value")})
			}).
			Then("the status is {status}", func(s *brine.Step) { s.Equal(w.code, s.Int("status")) }).
			And("the error is {error}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("error")) })
	})
}

// API-013: A saved tend mode is what the state shows
func TestAPI_013(t *testing.T) {
	var w *apiWorld
	var cfg map[string]any
	brine.Scenario(t, specs.API_013, "d8a4", brine.NewSteps().
		Given("the server", func(s *brine.Step) { w = newAPI(t) }).
		When("{text} {text2} is posted to {text3}", func(s *brine.Step) {
			w.post(s.Str("text3"), map[string]any{s.Str("text"): s.Str("text2")})
			w.mustOK("save")
		}).
		And("the state is fetched", func(s *brine.Step) { cfg = w.config() }).
		Then("the config field {field} is {text}", func(s *brine.Step) {
			s.Equal(text(cfg[s.Str("field")]), s.Str("text"))
		}))
}

// API-014: Reading strategies
func TestAPI_014(t *testing.T) {
	brine.ScenarioRows(t, specs.API_014, "a997", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("{text} {strategy} is posted to {text2}", func(s *brine.Step) {
				w.post(s.Str("text2"), map[string]any{s.Str("text"): s.Str("strategy")})
			}).
			Then("the status is {status}", func(s *brine.Step) { s.Equal(w.code, s.Int("status")) })
	})
}

// API-015: Surrounding space is dropped
func TestAPI_015(t *testing.T) {
	var w *apiWorld
	var cfg map[string]any
	brine.Scenario(t, specs.API_015, "1700", brine.NewSteps().
		Given("the server", func(s *brine.Step) { w = newAPI(t) }).
		When("{text} {text2} is posted to {text3}", func(s *brine.Step) {
			w.post(s.Str("text3"), map[string]any{s.Str("text"): s.Str("text2")})
			w.mustOK("save")
		}).
		And("the state is fetched", func(s *brine.Step) { cfg = w.config() }).
		Then("the config field {field} is {text}", func(s *brine.Step) {
			s.Equal(text(cfg[s.Str("field")]), s.Str("text"))
		}))
}

// API-016: The length limit
func TestAPI_016(t *testing.T) {
	brine.ScenarioRows(t, specs.API_016, "a912", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("{text} of {n} copies of {text2} are posted to {text3}", func(s *brine.Step) {
				w.post(s.Str("text3"), map[string]any{s.Str("text"): strings.Repeat(s.Str("text2"), s.Int("n"))})
			}).
			Then("the status is {status}", func(s *brine.Step) { s.Equal(w.code, s.Int("status")) }).
			And("the error is {error}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("error")) })
	})
}

// API-017: The limit counts characters, not bytes
func TestAPI_017(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_017, "eba7", brine.NewSteps().
		Given("the server", func(s *brine.Step) { w = newAPI(t) }).
		When("{text} of {copies} copies of {text2} are posted to {text3}", func(s *brine.Step) {
			w.post(s.Str("text3"), map[string]any{s.Str("text"): strings.Repeat(s.Str("text2"), s.Int("copies"))})
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }))
}

// API-018: A negative price
func TestAPI_018(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_018, "9d57", brine.NewSteps().
		Given("the server", func(s *brine.Step) { w = newAPI(t) }).
		When("the price of model {model} with input {n} is posted to {text}", func(s *brine.Step) {
			w.post(s.Str("text"), map[string]any{"prices": map[string]any{s.Str("model"): map[string]any{"input": s.Int("n")}}})
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
		And("the error is {text}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("text")) }))
}

// API-019: Agent folders are trimmed and blanks dropped
func TestAPI_019(t *testing.T) {
	var w *apiWorld
	var cfg map[string]any
	brine.Scenario(t, specs.API_019, "eae7", brine.NewSteps().
		Given("the server", func(s *brine.Step) { w = newAPI(t) }).
		When("{text} {text2} and {text3} are posted to {text4}", func(s *brine.Step) {
			w.post(s.Str("text4"), map[string]any{s.Str("text"): []string{s.Str("text2"), s.Str("text3")}})
			w.mustOK("save")
		}).
		And("the state is fetched", func(s *brine.Step) { cfg = w.config() }).
		Then("the config field {field} is {text}", func(s *brine.Step) {
			s.Equal(text(cfg[s.Str("field")]), s.Str("text"))
		}))
}

// API-020: Repository names
func TestAPI_020(t *testing.T) {
	brine.ScenarioRows(t, specs.API_020, "58f4", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("{text} true is posted to {text2} for repository {repo}", func(s *brine.Step) {
				w.post(s.Str("text2"), map[string]any{"repo": s.Str("repo"), s.Str("text"): true})
			}).
			Then("the status is {status}", func(s *brine.Step) { s.Equal(w.code, s.Int("status")) })
	})
}

// API-021: Invalid overrides
func TestAPI_021(t *testing.T) {
	brine.ScenarioRows(t, specs.API_021, "41a5", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("{field} {value} is posted to {text} for repository {repository}", func(s *brine.Step) {
				w.post(s.Str("text"), map[string]any{"repo": s.Str("repository"), s.Str("field"): s.Str("value")})
			}).
			Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
			And("the error is {error}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("error")) })
	})
}

// API-022: Overrides show in the repository list
func TestAPI_022(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_022, "37b9", brine.NewSteps().
		Given("the server", func(s *brine.Step) { w = newAPI(t) }).
		When("{text} {text2}, {text3} {text4}, {text5} {text6} and {text7} {text8} are posted to {text9} for repository {repository}", func(s *brine.Step) {
			w.post(s.Str("text9"), map[string]any{
				"repo":         s.Str("repository"),
				s.Str("text"):  s.Str("text2"),
				s.Str("text3"): s.Str("text4"),
				s.Str("text5"): s.Str("text6"),
				s.Str("text7"): s.Str("text8"),
			})
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
		And("the repository list row {row} has {has} {text}", func(s *brine.Step) {
			w.rowHas(s, w.repos(), s.Str("row"), s.Str("has"), s.Str("text"))
		}).
		And("it has {has} {text}", func(s *brine.Step) { w.itHas(s, s.Str("has"), s.Str("text")) }).
		And("it has {has} {text}", func(s *brine.Step) { w.itHas(s, s.Str("has"), s.Str("text")) }).
		And("it has {has} {text}", func(s *brine.Step) { w.itHas(s, s.Str("has"), s.Str("text")) }).
		And("the row {row} has {has} {text}", func(s *brine.Step) {
			w.rowHas(s, w.repos(), s.Str("row"), s.Str("has"), s.Str("text"))
		}))
}

// API-023: A setting left out is kept
func TestAPI_023(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_023, "8a66", brine.NewSteps().
		Given("the server with {text} {text2} posted to {text3} for repository {repository}", func(s *brine.Step) {
			w = newAPI(t)
			w.post(s.Str("text3"), map[string]any{"repo": s.Str("repository"), s.Str("text"): s.Str("text2")})
			w.mustOK("set")
		}).
		When("{text} {text2} is posted to {text3} for repository {repository}", func(s *brine.Step) {
			w.post(s.Str("text3"), map[string]any{"repo": s.Str("repository"), s.Str("text"): s.Str("text2")})
		}).
		Then("the repository list row {row} has {has} {text}", func(s *brine.Step) {
			w.rowHas(s, w.repos(), s.Str("row"), s.Str("has"), s.Str("text"))
		}).
		And("it has {has} {text}", func(s *brine.Step) { w.itHas(s, s.Str("has"), s.Str("text")) }))
}

// API-024: Back to the defaults leaves nothing behind
func TestAPI_024(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_024, "6e94", brine.NewSteps().
		Given("the server with {text} {text2} posted to {text3} for repository {repository}", func(s *brine.Step) {
			w = newAPI(t)
			w.post(s.Str("text3"), map[string]any{"repo": s.Str("repository"), s.Str("text"): s.Str("text2")})
			w.mustOK("set")
			if _, ok := w.repos()[s.Str("repository")]; !ok {
				panic("the override does not show in the repository list")
			}
		}).
		When("{text} {text2} is posted to {text3} for repository {repository}", func(s *brine.Step) {
			w.post(s.Str("text3"), map[string]any{"repo": s.Str("repository"), s.Str("text"): s.Str("text2")})
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
		And("the repository list has no row {row}", func(s *brine.Step) {
			_, ok := w.repos()[s.Str("row")]
			s.Assert(!ok, "no row "+s.Str("row"))
		}))
}

// API-025: A repository turned off leaves the inbox
func TestAPI_025(t *testing.T) {
	var w *apiWorld
	var inbox map[string]map[string]any
	brine.Scenario(t, specs.API_025, "9372", brine.NewSteps().
		Given("the server, whose inbox has {has} and {text}", func(s *brine.Step) {
			w = newAPI(t)
			in := w.inbox()
			for _, k := range []string{s.Str("has"), s.Str("text")} {
				if _, ok := in[k]; !ok {
					panic("the inbox has no row " + k)
				}
			}
		}).
		When("{text} true is posted to {text2} for repository {repository}", func(s *brine.Step) {
			w.post(s.Str("text2"), map[string]any{"repo": s.Str("repository"), s.Str("text"): true})
			w.mustOK("turn off")
		}).
		And("GitHub has been checked again", func(s *brine.Step) {
			must(w.eng.Sync(context.Background()))
			inbox = w.inbox()
		}).
		Then("the inbox has no row with key {key}", func(s *brine.Step) {
			_, ok := inbox[s.Str("key")]
			s.Assert(!ok, "no row "+s.Str("key"))
		}).
		And("it has no row with key {key}", func(s *brine.Step) {
			_, ok := inbox[s.Str("key")]
			s.Assert(!ok, "no row "+s.Str("key"))
		}).
		And("the repository list row {row} has {has} {text}", func(s *brine.Step) {
			w.rowHas(s, w.repos(), s.Str("row"), s.Str("has"), s.Str("text"))
		}))
}

// API-026: Pasting a pull request of a repository turned off
func TestAPI_026(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_026, "bed7", brine.NewSteps().
		Given("the server with {text} true posted to {text2} for repository {repository}", func(s *brine.Step) {
			w = newAPI(t)
			w.post(s.Str("text2"), map[string]any{"repo": s.Str("repository"), s.Str("text"): true})
			w.mustOK("turn off")
		}).
		When("the reference {reference} is posted to {text}", func(s *brine.Step) {
			w.add(s.Str("text"), s.Str("reference"))
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
		And("the error is {text}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("text")) }))
}

// API-027: References that are pull requests
func TestAPI_027(t *testing.T) {
	brine.ScenarioRows(t, specs.API_027, "0710", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("the reference {ref} is posted to {text}", func(s *brine.Step) {
				w.add(s.Str("text"), s.Str("ref"))
			}).
			Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
			And("the {text} field is {key}", func(s *brine.Step) {
				s.Equal(text(w.obj[s.Str("text")]), s.Str("key"))
			})
	})
}

// API-028: References that are not
func TestAPI_028(t *testing.T) {
	brine.ScenarioRows(t, specs.API_028, "4af8", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("the reference {ref} is posted to {text}", func(s *brine.Step) {
				w.add(s.Str("text"), s.Str("ref"))
			}).
			Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
			And("the error is {text}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("text")) })
	})
}

// API-029: Pasting one of the user's own pull requests starts its self-review
func TestAPI_029(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_029, "7e4d", brine.NewSteps().
		Given("the server, signed in as {text}, who wrote {wrote}", func(s *brine.Step) {
			w = newAPI(t)
			if v := w.eng.Viewer(); v != s.Str("text") {
				panic("signed in as " + v)
			}
			owner, name, n, ok := model.ParseRef(s.Str("wrote"))
			if !ok {
				panic("not a reference: " + s.Str("wrote"))
			}
			pr, err := w.eng.GH.PR(context.Background(), owner, name, n)
			must(err)
			if pr.Author != s.Str("text") {
				panic("written by " + pr.Author)
			}
		}).
		When("the reference {reference} is posted to {text}", func(s *brine.Step) {
			w.add(s.Str("text"), s.Str("reference"))
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
		And("the {text} field is {text2}", func(s *brine.Step) {
			s.Equal(text(w.obj[s.Str("text")]), s.Str("text2"))
		}).
		And("the inbox row {row} has status {status}", func(s *brine.Step) {
			w.rowHas(s, w.inbox(), s.Str("row"), "status", s.Str("status"))
		}))
}

// API-030: Pasting one of the user's own where self-review is off
func TestAPI_030(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_030, "fb71", brine.NewSteps().
		Given("the server with {text} {text2} posted to {text3} for repository {repository}", func(s *brine.Step) {
			w = newAPI(t)
			w.post(s.Str("text3"), map[string]any{"repo": s.Str("repository"), s.Str("text"): s.Str("text2")})
			w.mustOK("set")
		}).
		When("the reference {reference} is posted to {text}", func(s *brine.Step) {
			w.add(s.Str("text"), s.Str("reference"))
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
		And("the error is {text}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("text")) }))
}

// API-031: Snoozing a row
func TestAPI_031(t *testing.T) {
	brine.ScenarioRows(t, specs.API_031, "dcbf", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server, whose inbox row {row} has band {band}", func(s *brine.Step) {
				w = newAPI(t)
				r, ok := w.inbox()[s.Str("row")]
				if !ok || text(r["band"]) != s.Str("band") {
					panic("the inbox row is " + text(r))
				}
			}).
			When("{text} is snoozed with kind {kind}", func(s *brine.Step) {
				w.snooze(s.Str("text"), s.Str("kind"))
			}).
			Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
			And("the inbox row {row} has band {band}", func(s *brine.Step) {
				w.rowHas(s, w.inbox(), s.Str("row"), "band", s.Str("band"))
			}).
			And("it has status {status}", func(s *brine.Step) { w.itHas(s, "status", s.Str("status")) }).
			And("it has snoozed {kind}", func(s *brine.Step) { w.itHas(s, "snoozed", s.Str("kind")) }).
			And("it has why {why}", func(s *brine.Step) { w.itHas(s, "why", s.Str("why")) })
	})
}

// API-032: Waking a snoozed row
func TestAPI_032(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_032, "04c9", brine.NewSteps().
		Given("the server, whose inbox row {row} is snoozed with kind {kind}", func(s *brine.Step) {
			w = newAPI(t)
			w.snooze(s.Str("row"), s.Str("kind"))
			w.mustOK("snooze")
		}).
		When("{text} is snoozed with kind {kind}", func(s *brine.Step) {
			w.snooze(s.Str("text"), s.Str("kind"))
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
		And("the inbox row {row} has band {band}", func(s *brine.Step) {
			w.rowHas(s, w.inbox(), s.Str("row"), "band", s.Str("band"))
		}).
		And("it has snoozed {snoozed}", func(s *brine.Step) { w.itHas(s, "snoozed", s.Str("snoozed")) }))
}

// API-033: Snoozes that are refused
func TestAPI_033(t *testing.T) {
	brine.ScenarioRows(t, specs.API_033, "10fe", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("{key} is snoozed with kind {kind}", func(s *brine.Step) {
				w.snooze(s.Str("key"), s.Str("kind"))
			}).
			Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
			And("the error is {error}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("error")) })
	})
}

// API-034: Waking a pull request that is not snoozed
func TestAPI_034(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_034, "9e80", brine.NewSteps().
		Given("the server", func(s *brine.Step) { w = newAPI(t) }).
		When("{text} is snoozed with kind {kind}", func(s *brine.Step) {
			w.snooze(s.Str("text"), s.Str("kind"))
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
		And("the {text} field is {text2}", func(s *brine.Step) {
			s.Equal(text(w.obj[s.Str("text")]), s.Str("text2"))
		}))
}

// API-035: Posting before the brief
func TestAPI_035(t *testing.T) {
	brine.ScenarioRows(t, specs.API_035, "32ed", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server, whose review {review} is still being read", func(s *brine.Step) {
				// No agent runs, so a review the sync queued stays unread.
				w = newAPI(t)
				if _, ok := w.eng.Get(s.Str("review")); !ok {
					panic("no review " + s.Str("review") + " in the queue")
				}
			}).
			When("an {text} review of {key} is posted to {text2}", func(s *brine.Step) {
				w.post(s.Str("text2"), map[string]any{"key": s.Str("key"), "event": s.Str("text")})
			}).
			Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
			And("the error is {text}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("text")) })
	})
}

// readyToMerge checks the demo's ready pull request is the one named.
func readyToMerge(key string) {
	if key != demo.ReadyKey {
		panic("the demo's ready pull request is " + demo.ReadyKey)
	}
}

// API-036: A merge without confirm
func TestAPI_036(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_036, "e4d6", brine.NewSteps().
		Given("the server, where {text} is ready to merge", func(s *brine.Step) {
			w = newAPI(t)
			readyToMerge(s.Str("text"))
		}).
		When("a {text} of {text2} with method {method} and no confirm is posted to {text3}", func(s *brine.Step) {
			w.post(s.Str("text3"), map[string]any{"key": s.Str("text2"), "kind": s.Str("text"), "method": s.Str("method")})
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
		And("the error is {text}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("text")) }))
}

// API-037: A confirmed merge
func TestAPI_037(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.API_037, "6722", brine.NewSteps().
		Given("the server, where {text} is ready to merge", func(s *brine.Step) {
			w = newAPI(t)
			readyToMerge(s.Str("text"))
		}).
		When("a {text} of {text2} with method {method} and confirm true is posted to {text3}", func(s *brine.Step) {
			w.post(s.Str("text3"), map[string]any{"key": s.Str("text2"), "kind": s.Str("text"), "method": s.Str("method"), "confirm": true})
		}).
		Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
		And("the {text} field is {text2}", func(s *brine.Step) {
			s.Equal(text(w.obj[s.Str("text")]), s.Str("text2"))
		}))
}

// API-038: Opening a link
func TestAPI_038(t *testing.T) {
	brine.ScenarioRows(t, specs.API_038, "542c", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server with no window to open links in", func(s *brine.Step) {
				w = newAPI(t)
				w.srv.OpenURL = nil
			}).
			When("the link {url} is posted to {text}", func(s *brine.Step) {
				w.post(s.Str("text"), map[string]any{"url": s.Str("url")})
			}).
			Then("the status is {status}", func(s *brine.Step) { s.Equal(w.code, s.Int("status")) }).
			And("the body has {field} {value}", func(s *brine.Step) {
				s.Equal(text(w.obj[s.Str("field")]), s.Str("value"))
			})
	})
}

// API-039: Unknown things
func TestAPI_039(t *testing.T) {
	brine.ScenarioRows(t, specs.API_039, "6e6e", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("{path} is fetched", func(s *brine.Step) { w.get(s.Str("path")) }).
			Then("the status is {status}", func(s *brine.Step) { s.Equal(w.code, s.Int("status")) }).
			And("the error is {error}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("error")) })
	})
}

// API-040: The pair's line limit
func TestAPI_040(t *testing.T) {
	brine.ScenarioRows(t, specs.API_040, "5d6e", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("{text} {n} is posted to {text2}", func(s *brine.Step) {
				w.post(s.Str("text2"), map[string]any{s.Str("text"): s.Int("n")})
			}).
			Then("the status is {status}", func(s *brine.Step) { s.Equal(w.code, s.Int("status")) }).
			And("the error is {error}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("error")) })
	})
}

// API-041: A saved limit of 0 is what the state shows
func TestAPI_041(t *testing.T) {
	var w *apiWorld
	var cfg map[string]any
	brine.Scenario(t, specs.API_041, "743b", brine.NewSteps().
		Given("the server", func(s *brine.Step) { w = newAPI(t) }).
		When("{text} {n} is posted to {text2}", func(s *brine.Step) {
			w.post(s.Str("text2"), map[string]any{s.Str("text"): s.Int("n")})
		}).
		And("the state is fetched", func(s *brine.Step) { cfg = w.config() }).
		Then("the config field {field} is {text}", func(s *brine.Step) {
			v, ok := cfg[s.Str("field")]
			s.Assert(ok, "the config has the field "+s.Str("field"))
			s.Equal(text(v), s.Str("text"))
		}))
}

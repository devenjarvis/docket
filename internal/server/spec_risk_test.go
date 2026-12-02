package server_test

import (
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/specs"
)

// Floor rules over the API: "floors", a list of {axis, level, glob, why},
// in POST /api/settings (every repository) and POST /api/repo (one
// repository), shown in the state's config and in each row of GET /api/repos.

// riskRepo is the repository a rule posted to /api/repo is for when the
// example names none.
const riskRepo = "acme/ledger"

func riskRule(axis, level, glob, why string) map[string]any {
	return map[string]any{"axis": axis, "level": level, "glob": glob, "why": why}
}

// postFloors posts a list of floor rules to path, for repo when the path is
// /api/repo.
func (w *apiWorld) postFloors(path, repo string, rules []map[string]any) {
	if rules == nil {
		rules = []map[string]any{}
	}
	body := map[string]any{"floors": rules}
	if path == "/api/repo" {
		body["repo"] = repo
	}
	w.post(path, body)
}

// floorsText writes a list of floor rules the way the spec does:
// "axis level glob", ", " between rules.
func floorsText(v any) string {
	list, _ := v.([]any)
	var out []string
	for _, e := range list {
		r, _ := e.(map[string]any)
		out = append(out, text(r["axis"])+" "+text(r["level"])+" "+text(r["glob"]))
	}
	return strings.Join(out, ", ")
}

func (w *apiWorld) repoFloors(s *brine.Step, repo string) string {
	r, ok := w.repos()[repo]
	s.Assert(ok, "there is a row "+repo)
	return floorsText(r["floors"])
}

// RISK-022: Refused floor rules
func TestRISK_022(t *testing.T) {
	brine.ScenarioRows(t, specs.RISK_022, "cb71", func(row *brine.RowSpec) *brine.Steps {
		var w *apiWorld
		return brine.NewSteps().
			Given("the server", func(s *brine.Step) { w = newAPI(t) }).
			When("a floor rule with axis {axis}, level {level}, glob {glob} and why {why} is posted to {path}", func(s *brine.Step) {
				w.postFloors(s.Str("path"), riskRepo, []map[string]any{riskRule(s.Str("axis"), s.Str("level"), s.Str("glob"), s.Str("why"))})
			}).
			Then("the status is {n}", func(s *brine.Step) { s.Equal(w.code, s.Int("n")) }).
			And("the error is {error}", func(s *brine.Step) { s.Equal(w.errText(), s.Str("error")) })
	})
}

// RISK-023: Saved floor rules show in the settings and the repository list
func TestRISK_023(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.RISK_023, "0d32", brine.NewSteps().
		Given("the server", func(s *brine.Step) { w = newAPI(t) }).
		When("a floor rule with axis {axis}, level {level}, glob {glob} and why {why} is posted to {text}", func(s *brine.Step) {
			w.postFloors(s.Str("text"), "", []map[string]any{riskRule(s.Str("axis"), s.Str("level"), s.Str("glob"), s.Str("why"))})
			w.mustOK("post the floor rule")
		}).
		And("a floor rule with axis {axis}, level {level}, glob {glob} and why {why} is posted to {text} for repository {repository}", func(s *brine.Step) {
			w.postFloors(s.Str("text"), s.Str("repository"), []map[string]any{riskRule(s.Str("axis"), s.Str("level"), s.Str("glob"), s.Str("why"))})
			w.mustOK("post the repository's floor rule")
		}).
		Then("the state's floor rules are {are}", func(s *brine.Step) { s.Equal(floorsText(w.config()["floors"]), s.Str("are")) }).
		And("the repository list row {row} has floor rules {rules}", func(s *brine.Step) {
			s.Equal(w.repoFloors(s, s.Str("row")), s.Str("rules"))
		}).
		And("the row {row} has floor rules {rules}", func(s *brine.Step) {
			s.Equal(w.repoFloors(s, s.Str("row")), s.Str("rules"))
		}))
}

// RISK-024: An empty list clears the floor rules
func TestRISK_024(t *testing.T) {
	var w *apiWorld
	brine.Scenario(t, specs.RISK_024, "8921", brine.NewSteps().
		Given("the server", func(s *brine.Step) { w = newAPI(t) }).
		When("a floor rule with axis {axis}, level {level}, glob {glob} and why {why} is posted to {text} for repository {repository}", func(s *brine.Step) {
			w.postFloors(s.Str("text"), s.Str("repository"), []map[string]any{riskRule(s.Str("axis"), s.Str("level"), s.Str("glob"), s.Str("why"))})
			w.mustOK("post the repository's floor rule")
			// The list must have been saved, or clearing it proves nothing.
			want := s.Str("axis") + " " + s.Str("level") + " " + s.Str("glob")
			s.Assert(w.repoFloors(s, s.Str("repository")) == want, "the repository's floor rule was saved before it is cleared")
		}).
		And("an empty list of floor rules is posted to {text} for repository {repository}", func(s *brine.Step) {
			w.postFloors(s.Str("text"), s.Str("repository"), nil)
			w.mustOK("post the empty list")
		}).
		Then("the repository list row {row} has floor rules {rules}", func(s *brine.Step) {
			s.Equal(w.repoFloors(s, s.Str("row")), s.Str("rules"))
		}))
}

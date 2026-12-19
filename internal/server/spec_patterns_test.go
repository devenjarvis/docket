package server_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/specs"
)

// patternsPage is the review page of the demo's webhook retry change, read
// for its pattern flags.
type patternsPage struct {
	api   *apiWorld
	flags []map[string]any
	// missing says why there are no flags.
	missing string
}

func (p *patternsPage) open(s *brine.Step) {
	page := p.api.get("/api/review?key=" + url.QueryEscape(webhookKey))
	s.Equal(p.api.code, 200)
	brief, _ := page["brief"].(map[string]any)
	if brief == nil {
		p.missing = "the review has no brief"
		return
	}
	sh, _ := brief["shape"].(map[string]any)
	if sh == nil {
		p.missing = "the brief has no shape"
		return
	}
	l, _ := sh["patterns"].([]any)
	for _, e := range l {
		if o, ok := e.(map[string]any); ok {
			p.flags = append(p.flags, o)
		}
	}
	if len(p.flags) == 0 {
		p.missing = "the brief's shape has no patterns"
	}
}

// PATTERN-006: The demo's webhook retry change has flags
func TestPATTERN_006(t *testing.T) {
	var p *patternsPage
	brine.Scenario(t, specs.PATTERN_006, "c435", brine.NewSteps().
		Given("the demo pull request acme/payments-api#{has} has been read", func(s *brine.Step) {
			s.Equal(fmt.Sprintf("acme/payments-api#%d", s.Int("has")), webhookKey)
			p = &patternsPage{api: newShapeWorld(t, s).api}
		}).
		When("the reviewer opens its review", func(s *brine.Step) { p.open(s) }).
		Then("its flags are {are}", func(s *brine.Step) {
			var got []string
			for _, f := range p.flags {
				got = append(got, text(f["verdict"])+": "+text(f["title"]))
			}
			s.Assert(p.missing == "", p.missing)
			s.Equal(strings.Join(got, "; "), s.Str("are"))
		}).
		And("the flag {flag} links the decision {decision}", func(s *brine.Step) {
			var found map[string]any
			for _, f := range p.flags {
				if text(f["title"]) == s.Str("flag") {
					found = f
				}
			}
			s.Assert(found != nil, "the review has the flag "+s.Str("flag")+"; "+p.missing)
			if found != nil {
				s.Equal(text(found["decision"]), s.Str("decision"))
			}
		}))
}

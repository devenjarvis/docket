// Package brief checks what an agent hands back about a pull request and
// fills in what Docket can work out for itself. A brief that fails Validate
// goes back to the agent with the list of problems.
package brief

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
)

// Parse decodes a brief, tolerating a Markdown code fence around it.
func Parse(b []byte) (*model.Brief, error) {
	s := strings.TrimSpace(string(b))
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i >= 0 {
			s = s[i+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}
	var out model.Brief
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, fmt.Errorf("brief.json is not valid JSON: %w", err)
	}
	return &out, nil
}

func oneOf(v string, set ...string) bool {
	for _, s := range set {
		if v == s {
			return true
		}
	}
	return false
}

// Validate returns every problem with a brief, in words the agent can act
// on. rules lists the ids of the rules the agent was given.
func Validate(b *model.Brief, files []diff.File, rules map[string]bool) []string {
	var errs []string
	bad := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }

	if strings.TrimSpace(b.Summary) == "" {
		bad("summary is empty")
	}
	if len(b.Sections) == 0 {
		bad("sections is empty: every changed file must appear in a section")
	}
	secs := map[string]bool{}
	covered := map[string]bool{}
	for i, s := range b.Sections {
		if s.ID == "" {
			bad("sections[%d] has no id", i)
		}
		if secs[s.ID] {
			bad("section id %q is used twice", s.ID)
		}
		secs[s.ID] = true
		if !oneOf(s.Kind, model.Judgment, model.Skim, model.Mechanical) {
			bad("section %q: kind must be judgment, skim or mechanical, not %q", s.ID, s.Kind)
		}
		if strings.TrimSpace(s.Title) == "" {
			bad("section %q has no title", s.ID)
		}
		if s.Kind != model.Judgment && strings.TrimSpace(s.Proof) == "" {
			bad("section %q is %s but gives no proof: say what you ran or compared, or make it judgment", s.ID, s.Kind)
		}
		if len(s.Files) == 0 {
			bad("section %q lists no files", s.ID)
		}
		for _, f := range s.Files {
			df, ok := diff.Find(files, f.Path)
			if !ok {
				bad("section %q names %q, which is not in the diff", s.ID, f.Path)
				continue
			}
			// A renamed file may be named by its old path; either covers it.
			covered[df.Path] = true
			for _, r := range f.Ranges {
				if r[0] <= 0 || r[1] < r[0] {
					bad("section %q: range %v in %q is not [start, end] with 1 <= start <= end", s.ID, r, f.Path)
				}
			}
		}
	}
	var missing []string
	for _, f := range files {
		if !covered[f.Path] {
			missing = append(missing, f.Path)
		}
	}
	if len(missing) > 0 {
		if len(missing) > 12 {
			missing = append(missing[:12], fmt.Sprintf("and %d more", len(missing)-12))
		}
		bad("these changed files are in no section: %s", strings.Join(missing, ", "))
	}

	decs := map[string]bool{}
	for i, d := range b.Decisions {
		if d.ID == "" {
			bad("decisions[%d] has no id", i)
		}
		if decs[d.ID] {
			bad("decision id %q is used twice", d.ID)
		}
		decs[d.ID] = true
		if strings.HasPrefix(d.ID, RiskPrefix) {
			bad("decision %q: ids starting with %q are kept for the findings Docket adds; number yours d1, d2, …", d.ID, RiskPrefix)
		}
		if !secs[d.Section] {
			bad("decision %q: section %q does not exist", d.ID, d.Section)
		}
		if strings.TrimSpace(d.Title) == "" || strings.TrimSpace(d.Question) == "" {
			bad("decision %q needs both a title (the finding, as a fact) and a question (what the reviewer must decide)", d.ID)
		}
		if n := len([]rune(strings.TrimSpace(d.Headline))); n > 48 {
			bad("decision %q: the headline is %d characters; keep it to a few words, at most 48", d.ID, n)
		}
		if len(d.Options) < 2 {
			bad("decision %q needs at least two options", d.ID)
		}
		opts := map[string]bool{}
		for _, o := range d.Options {
			if o.ID == "" || opts[o.ID] {
				bad("decision %q: option ids must be present and unique", d.ID)
			}
			opts[o.ID] = true
			if !oneOf(o.Effect, model.Blocking, model.Accept, model.Ask) {
				bad("decision %q option %q: effect must be blocking, accept or ask, not %q", d.ID, o.ID, o.Effect)
			}
			if o.Effect != model.Accept && strings.TrimSpace(o.Comment) == "" {
				article := "a"
				if o.Effect == model.Ask {
					article = "an"
				}
				bad("decision %q option %q: %s %s option needs a draft comment", d.ID, o.ID, article, o.Effect)
			}
		}
		if len(d.Evidence) == 0 {
			bad("decision %q has no evidence: show what you ran or read", d.ID)
		}
		if d.Anchor.Path != "" {
			if _, ok := diff.Find(files, d.Anchor.Path); !ok {
				bad("decision %q: anchor path %q is not in the diff", d.ID, d.Anchor.Path)
			}
		}
		for _, h := range d.Hot {
			if _, ok := diff.Find(files, h.Path); !ok {
				bad("decision %q: hot path %q is not in the diff", d.ID, h.Path)
			}
		}
		if d.Rule != "" && d.Rule != "repo" && !rules[d.Rule] {
			bad("decision %q cites rule %q, which you were not given", d.ID, d.Rule)
		}
	}
	for _, c := range b.Claims {
		if !oneOf(c.Status, model.Proved, model.Contradicted, model.Unproven, model.Unstated) {
			bad("claim %q: status must be proved, contradicted, unproven or unstated, not %q", c.ID, c.Status)
		}
		if strings.TrimSpace(c.Evidence) == "" {
			bad("claim %q has no evidence", c.ID)
		}
		if c.Decision != "" && !decs[c.Decision] {
			bad("claim %q points at decision %q, which does not exist", c.ID, c.Decision)
		}
		if c.Status == model.Contradicted && c.Decision == "" {
			bad("claim %q is contradicted but has no decision: the reviewer has to rule on it", c.ID)
		}
	}
	for _, h := range b.RuleHits {
		if h.Rule != "repo" && !rules[h.Rule] {
			bad("ruleHits cites rule %q, which you were not given", h.Rule)
		}
		if !oneOf(h.Result, "violated", "passed", "unclear") {
			bad("ruleHits %q: result must be violated, passed or unclear", h.Rule)
		}
	}
	return errs
}

// Fill computes what the agent should not be trusted to count: the changed
// lines in each section.
func Fill(b *model.Brief, files []diff.File) {
	for i := range b.Sections {
		n := 0
		for _, fr := range b.Sections[i].Files {
			if f, ok := diff.Find(files, fr.Path); ok {
				n += diff.Changed(diff.Slice(f, fr.Ranges, 0))
			}
		}
		b.Sections[i].Lines = n
	}
}

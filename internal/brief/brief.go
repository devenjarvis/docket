// Package brief checks what an agent hands back about a pull request. A brief
// that fails Validate or CheckRisk goes back to the agent with the list of
// problems.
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

// maxMissing is how many unlisted files a problem names before it counts
// the rest.
const maxMissing = 12

// maxHeadline is the longest a decision's headline may be, in characters.
const maxHeadline = 48

// Validate returns every problem with a brief, in words the agent can act
// on, in the order the brief is read: summary, minutes, call, files,
// unlisted files, decisions, claims. The risk is checked by CheckRisk.
func Validate(b *model.Brief, files []diff.File) []string {
	var errs []string
	bad := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }

	if strings.TrimSpace(b.Summary) == "" {
		bad("summary is empty")
	}
	if b.Minutes < 1 {
		bad("minutes must be at least 1: your estimate of the reviewer's time")
	}
	if !oneOf(b.Call, model.CallApprove, model.CallRequestChanges, model.CallNeedsYou) {
		bad("call must be approve, request-changes or needs-you, not %q", b.Call)
	}
	if strings.TrimSpace(b.CallWhy) == "" {
		bad("call needs a why: one sentence on what the reviewer should do and why")
	}

	listed := map[string]bool{}
	for _, f := range b.Files {
		df, ok := diff.Find(files, f.Path)
		if !ok {
			bad("file %q is not in the diff", f.Path)
			continue
		}
		// A renamed file may be named by its old path; either lists it.
		if listed[df.Path] {
			bad("file %q is listed twice", f.Path)
			continue
		}
		listed[df.Path] = true
		why := strings.TrimSpace(f.Why) != ""
		switch f.Look {
		case model.LookRead:
			if !why {
				bad("file %q gives no why: say what a reader should look for", f.Path)
			}
		case model.LookVouched:
			if !why {
				bad("file %q is vouched for but gives no why: say what you ran or compared, or mark it read", f.Path)
			}
		default:
			bad("file %q: look must be read or vouched, not %q", f.Path, f.Look)
		}
	}
	var missing []string
	for _, f := range files {
		if !listed[f.Path] {
			missing = append(missing, f.Path)
		}
	}
	if len(missing) > 0 {
		if len(missing) > maxMissing {
			missing = append(missing[:maxMissing], fmt.Sprintf("and %d more", len(missing)-maxMissing))
		}
		bad("these changed files are not listed: %s", strings.Join(missing, ", "))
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
		if strings.TrimSpace(d.Title) == "" || strings.TrimSpace(d.Question) == "" {
			bad("decision %q needs both a title (the finding, as a fact) and a question (what the reviewer must decide)", d.ID)
		}
		if n := len([]rune(strings.TrimSpace(d.Headline))); n > maxHeadline {
			bad("decision %q: the headline is %d characters; keep it to a few words, at most %d", d.ID, n, maxHeadline)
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
	return errs
}

// CheckRisk returns every problem with a brief's risk, each starting with
// "risk: ". A brief with no risk has none: its risk is not scored.
func CheckRisk(b *model.Brief) []string {
	if b == nil || b.Risk == nil {
		return nil
	}
	var errs []string
	if model.RiskRank(b.Risk.Level) < 0 {
		errs = append(errs, fmt.Sprintf("risk: level must be low, medium or high, not %q", b.Risk.Level))
	}
	if strings.TrimSpace(b.Risk.Why) == "" {
		errs = append(errs, "risk: give a why: one sentence on what the level rests on")
	}
	return errs
}

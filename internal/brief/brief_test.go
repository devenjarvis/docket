package brief

import (
	"strings"
	"testing"

	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
)

var files = []diff.File{{Path: "a.go", Hunks: []diff.Hunk{{NewStart: 1, Lines: []diff.Line{{Kind: "+", New: 1, Text: "x"}}}}}, {Path: "b.go"}}

func good() *model.Brief {
	no := false
	return &model.Brief{
		Summary: "Does a thing.", Minutes: 3, Call: model.CallNeedsYou, CallWhy: "One question.",
		Files:  []model.FileLook{{Path: "a.go", Look: model.LookRead, Why: "The loop."}, {Path: "b.go", Look: model.LookVouched, Why: "Trees equal."}},
		Claims: []model.Claim{{ID: "c1", Text: "safe", Status: model.Contradicted, Evidence: "probe", Decision: "d1"}},
		Decisions: []model.Decision{{ID: "d1", Title: "It is not safe.", Headline: "Not safe.", Question: "Accept?",
			Options:  []model.Option{{ID: "a", Label: "No", Effect: model.Blocking, Comment: "Fix it."}, {ID: "b", Label: "Yes", Effect: model.Accept}},
			Anchor:   model.Anchor{Path: "a.go", Line: 1},
			Evidence: []model.Evidence{{Kind: "probe", Title: "p", Passed: &no}}}},
		Risk: &model.Risk{Level: model.RiskLow, Why: "Small."},
	}
}

func TestValidateAcceptsAGoodBrief(t *testing.T) {
	if errs := append(Validate(good(), files), CheckRisk(good())...); len(errs) != 0 {
		t.Fatalf("unexpected problems: %v", errs)
	}
}

func TestValidateNamesEachProblem(t *testing.T) {
	cases := map[string]func(*model.Brief){
		"not listed":              func(b *model.Brief) { b.Files = b.Files[:1] },
		"is vouched for":          func(b *model.Brief) { b.Files[1].Why = "" },
		"not in the diff":         func(b *model.Brief) { b.Files[0].Path = "zzz.go" },
		"at least two options":    func(b *model.Brief) { b.Decisions[0].Options = b.Decisions[0].Options[:1] },
		"needs a draft comment":   func(b *model.Brief) { b.Decisions[0].Options[0].Comment = "" },
		"has no evidence":         func(b *model.Brief) { b.Decisions[0].Evidence = nil },
		"contradicted but has no": func(b *model.Brief) { b.Claims[0].Decision = "" },
		"look must be":            func(b *model.Brief) { b.Files[0].Look = "skim" },
		"summary is empty":        func(b *model.Brief) { b.Summary = " " },
		"minutes must be":         func(b *model.Brief) { b.Minutes = 0 },
		"call must be":            func(b *model.Brief) { b.Call = "" },
		"keep it to a few words": func(b *model.Brief) {
			b.Decisions[0].Headline = "A delivery that times out is sent again, so a slow endpoint receives it five times"
		},
	}
	for want, breakIt := range cases {
		b := good()
		breakIt(b)
		errs := strings.Join(Validate(b, files), "\n")
		if !strings.Contains(errs, want) {
			t.Errorf("expected a problem mentioning %q, got:\n%s", want, errs)
		}
	}
}

func TestARenamedFileListedByBothNamesIsListedTwice(t *testing.T) {
	renamed := []diff.File{{Path: "new.go", OldPath: "old.go", Status: "renamed"}}
	b := good()
	b.Decisions, b.Claims = nil, nil
	b.Files = []model.FileLook{{Path: "new.go", Look: model.LookRead, Why: "x"}, {Path: "old.go", Look: model.LookRead, Why: "x"}}
	if got := strings.Join(Validate(b, renamed), "; "); got != `file "old.go" is listed twice` {
		t.Errorf("got %q", got)
	}
}

func TestCheckRiskLeavesNoRiskAlone(t *testing.T) {
	b := good()
	b.Risk = nil
	if errs := CheckRisk(b); len(errs) != 0 {
		t.Errorf("a brief with no risk has no risk problems: %v", errs)
	}
	if model.RiskLevel(b.Risk) != model.NotScored {
		t.Error("no risk reads as not scored")
	}
}

func TestParseToleratesACodeFence(t *testing.T) {
	b, err := Parse([]byte("```json\n{\"summary\": \"x\"}\n```\n"))
	if err != nil || b.Summary != "x" {
		t.Fatalf("got %+v, %v", b, err)
	}
}

func TestPromptNamesEveryDirectoryAndHonoursRunCode(t *testing.T) {
	ws := repo.Workspace{Dir: "/r", Head: "/r/head", Base: "/r/base", Scratch: "/r/scratch", Out: "/r/out"}
	on := Prompt(PromptData{Workspace: ws, RunCode: true})
	off := Prompt(PromptData{Workspace: ws, RunCode: false, Previous: true})
	for _, want := range []string{"/r/head", "/r/base", "/r/diff.patch", "/r/out/brief.json", "/r/scratch"} {
		if !strings.Contains(on, want) {
			t.Errorf("prompt does not mention %s", want)
		}
	}
	if !strings.Contains(off, "Do not execute code") || strings.Contains(on, "Do not execute code") {
		t.Error("the run-code setting is not reflected in the prompt")
	}
	if !strings.Contains(off, "previous.json") || !strings.Contains(off, `"since"`) {
		t.Error("re-read instructions are missing")
	}
	for _, not := range []string{"rules.json", "sections", "ruleHits", "context", "floor"} {
		if strings.Contains(on, not) {
			t.Errorf("the prompt should not mention %q", not)
		}
	}
	for _, want := range []string{`"call"`, `"callWhy"`, `"minutes"`, `"files"`, `"look"`, "vouched", `"risk"`, `"shape"`, "`inferred`", "`file:line`", "`worker process`", "`publishes`", "`patterns`", "`diverges`", "`precedent`", "`looked`"} {
		if !strings.Contains(on, want) {
			t.Errorf("the prompt should ask for %s", want)
		}
	}
}

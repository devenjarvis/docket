package brief_test

import (
	"strings"
	"testing"

	"github.com/devenjarvis/docket/internal/brief"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
)

var ws = repo.Workspace{Dir: "/w", Head: "/w/head", Base: "/w/base", Scratch: "/w/scratch", Out: "/w/out"}

func TestTheLeadPromptMentionsLensesAndInstructionsOnlyWhenThereAreSome(t *testing.T) {
	plain := brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true})
	for _, not := range []string{"lenses.json", `"lens"`, "Standing instructions"} {
		if strings.Contains(plain, not) {
			t.Errorf("a single read's prompt should not mention %q", not)
		}
	}
	lead := brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true, Lenses: true, Instructions: "Flag every new SQL query."})
	for _, want := range []string{"/w/lenses.json", "Treat every finding as a lead", "Dropped lead", `"lens": ""`, "## Standing instructions", "Flag every new SQL query."} {
		if !strings.Contains(lead, want) {
			t.Errorf("the lead prompt should say %q", want)
		}
	}
}

func TestTheLensPromptIsReadOnlyAndCarriesItsFocus(t *testing.T) {
	p := brief.LensPrompt(brief.LensData{Workspace: ws, Name: "Security", Text: "Look for injection.", File: "/w/lenses/security/findings.json"})
	if !strings.HasPrefix(p, brief.LensPrefix) {
		t.Fatalf("a lens prompt should start with LensPrefix: %.60q", p)
	}
	for _, want := range []string{"**Security**", "Look for injection.", "`/w/lenses/security/findings.json`", "Do not execute anything", "for a human reviewer"} {
		if !strings.Contains(p, want) {
			t.Errorf("the lens prompt should say %q", want)
		}
	}
	self := brief.LensPrompt(brief.LensData{Workspace: ws, Name: "Tests", Text: "x", File: "/f", Self: true})
	if !strings.Contains(self, "for its own author") || strings.Contains(self, "reviewer's rulebook") {
		t.Error("a self-review lens should speak of the author")
	}
}

func TestTheCriticPrompt(t *testing.T) {
	p := brief.CriticPrompt(brief.CriticData{Workspace: ws, RunCode: false})
	if !strings.HasPrefix(p, brief.CriticPrefix) {
		t.Fatalf("a critic prompt should start with CriticPrefix: %.60q", p)
	}
	for _, want := range []string{"/w/out/brief.json", "first-brief.json", "Critic removed", "Do not execute code", "same ids"} {
		if !strings.Contains(p, want) {
			t.Errorf("the critic prompt should say %q", want)
		}
	}
}

func TestParseLeads(t *testing.T) {
	leads, err := brief.ParseLeads([]byte("```json\n{\"findings\": [{\"title\": \"A\", \"severity\": \"high\"}, {\"title\": \"\"}, {\"title\": \"B\", \"severity\": \"urgent\"}]}\n```"))
	if err != nil || len(leads) != 2 || leads[1].Severity != "medium" {
		t.Fatalf("leads = %+v, %v", leads, err)
	}
	many := `{"findings": [` + strings.TrimSuffix(strings.Repeat(`{"title": "x"},`, 20), ",") + `]}`
	if leads, _ := brief.ParseLeads([]byte(many)); len(leads) != brief.MaxLeads {
		t.Errorf("kept %d leads, want at most %d", len(leads), brief.MaxLeads)
	}
	if _, err := brief.ParseLeads([]byte("not json")); err == nil {
		t.Error("parsed a findings file that is not JSON")
	}
}

func TestValidateLenses(t *testing.T) {
	b := &model.Brief{Decisions: []model.Decision{{ID: "d1", Lens: "security"}, {ID: "d2", Lens: "made-up"}, {ID: "d3"}}}
	errs := brief.ValidateLenses(b, map[string]bool{"security": true, "tests": true})
	if len(errs) != 1 || !strings.Contains(errs[0], `"made-up"`) || !strings.Contains(errs[0], "security, tests") {
		t.Errorf("errs = %v", errs)
	}
	if errs := brief.ValidateLenses(b, nil); len(errs) != 2 {
		t.Errorf("with no lenses run, every lens is wrong: %v", errs)
	}
}

func TestEachReaderOfAPairIsToldWhichItIs(t *testing.T) {
	blind := brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true, Reader: model.ReaderBlind})
	sighted := brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true, Reader: model.ReaderSighted})
	single := brief.Prompt(brief.PromptData{Workspace: ws, RunCode: true})
	if !strings.Contains(blind, brief.BlindMark) || strings.Contains(blind, brief.SightedMark) {
		t.Error("the blind reader's prompt should carry BlindMark and only that")
	}
	if !strings.Contains(sighted, brief.SightedMark) || strings.Contains(sighted, brief.BlindMark) {
		t.Error("the sighted reader's prompt should carry SightedMark and only that")
	}
	if strings.Contains(single, "of a pair") {
		t.Error("a read outside a pair should not mention one")
	}
	// The blind reader has no description to check claims against.
	for _, want := range []string{"empty description", "List only `unstated` claims"} {
		if !strings.Contains(blind, want) {
			t.Errorf("the blind reader's prompt should say %q", want)
		}
	}
	if strings.Contains(blind, "Read the description and pull out") {
		t.Error("the blind reader should not be told to read the description")
	}
	if !strings.Contains(sighted, "Read the description and pull out") {
		t.Error("the sighted reader should check the description's claims")
	}
	// Each reader writes its own brief first, so the out path a scripted
	// agent finds first is its own.
	if i, j := strings.Index(blind, "/w/out/brief.json"), strings.Index(blind, "/brief.json"); i < 0 || i+len("/w/out") != j {
		t.Errorf("the first brief.json a reader's prompt names should be its own (%d, %d)", i, j)
	}
}

func TestTheMergePrompt(t *testing.T) {
	both := brief.MergePrompt(brief.MergeData{Workspace: ws, Blind: "/w/readers/blind/out/brief.json", Sighted: "/w/readers/sighted/out/brief.json", RunCode: true})
	if !strings.HasPrefix(both, brief.MergePrefix) {
		t.Fatalf("a merge prompt should start with MergePrefix: %.60q", both)
	}
	for _, want := range []string{"`/w/readers/blind/out/brief.json`", "`/w/readers/sighted/out/brief.json`", "`/w/diff.patch`",
		`"readers": ["blind", "sighted"]`, "Rerun a probe", "Merge dropped"} {
		if !strings.Contains(both, want) {
			t.Errorf("the merge prompt should say %q", want)
		}
	}
	// The merged brief is the first brief.json it names, before the readers'.
	if i := strings.Index(both, "/brief.json"); i < 0 || !strings.HasSuffix(both[:i], "/w/out") {
		t.Error("the merge prompt should name its own brief.json first")
	}
	one := brief.MergePrompt(brief.MergeData{Workspace: ws, Sighted: "/w/readers/sighted/out/brief.json"})
	for _, want := range []string{"The blind reader did not finish", "Do not execute code"} {
		if !strings.Contains(one, want) {
			t.Errorf("a merge with one brief and run-code off should say %q", want)
		}
	}
	if strings.Contains(one, "Standing instructions") {
		t.Error("no instructions, no section")
	}
}

func TestValidateReadersAcceptsThePairsReadersAndNone(t *testing.T) {
	b := &model.Brief{Decisions: []model.Decision{
		{ID: "d1", Readers: []string{model.ReaderBlind, model.ReaderSighted}},
		{ID: "d2"},
		{ID: "d3", Readers: []string{model.ReaderSighted, "lens"}},
	}}
	got := brief.ValidateReaders(b)
	if len(got) != 1 || !strings.Contains(got[0], `"d3"`) || !strings.Contains(got[0], `"lens"`) {
		t.Errorf("problems = %q", got)
	}
}

package review

import (
	"testing"

	"github.com/devenjarvis/docket/internal/acp"
	"github.com/devenjarvis/docket/internal/model"
)

func TestRunsCodeDropsCommandRootsWhenOff(t *testing.T) {
	on := runsCode(acp.ReviewPolicy("/r", "/r/head", "/r/base", "/r/scratch", "/r/out"), true)
	if len(on.Exec) == 0 {
		t.Error("run-code on lost the command roots")
	}
	off := runsCode(acp.AskPolicy("/r", "/r/head", "/r/base", "/r/scratch", "/r/out"), false)
	if len(off.Exec) != 0 {
		t.Errorf("run-code off kept command roots %v", off.Exec)
	}
	if _, err := off.CheckExec(""); err == nil {
		t.Error("run-code off still lets the agent run a command")
	}
	if len(off.Read) == 0 || len(off.Write) == 0 {
		t.Error("run-code off changed what the agent may read or write")
	}
}

func TestOnlyDocketMarksRiskFindings(t *testing.T) {
	b := &model.Brief{Decisions: []model.Decision{{ID: "d1", Risk: model.Reach}}}
	addRiskFindings(b, false)
	if len(b.Decisions) != 1 || b.Decisions[0].Risk != "" {
		t.Fatalf("decisions = %+v", b.Decisions)
	}
}

func TestTheAgentDoesNotSeeEarlierRiskFindings(t *testing.T) {
	b := &model.Brief{Summary: "s", Decisions: []model.Decision{{ID: "d1"}, {ID: "risk-reach-1", Risk: model.Reach}}}
	answers := map[string]model.Answer{"d1": {Option: "a"}, "risk-reach-1": {Option: "fix"}}
	pb, pa := withoutRiskFindings(b, answers)
	if len(pb.Decisions) != 1 || pb.Decisions[0].ID != "d1" || len(pa) != 1 || pa["d1"].Option != "a" {
		t.Fatalf("got %+v %+v", pb.Decisions, pa)
	}
	if len(b.Decisions) != 2 || len(answers) != 2 {
		t.Fatal("the review's own brief and answers changed")
	}
}

package review

import (
	"testing"

	"github.com/devenjarvis/docket/internal/acp"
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

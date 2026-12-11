package review

// Internal: agentFailed is unexported, and reaching it through the engine
// would need a whole read or hand-off run for one line of wording.

import (
	"errors"
	"strings"
	"testing"

	"github.com/devenjarvis/docket/internal/acp"
)

func TestAgentFailedSignIn(t *testing.T) {
	rpc := &acp.RPCError{Code: acp.CodeAuthRequired, Message: "Authentication required"}
	err := agentFailed("Claude Code", "stopped before finishing", rpc, "[session/create] sessionId=abc phase=models")
	want := "Claude Code is not signed in. Run `claude` in a terminal and type /login (or set ANTHROPIC_API_KEY), then run it again."
	if err.Error() != want {
		t.Fatalf("error = %q, want %q", err, want)
	}
	if !errors.Is(err, acp.ErrAuthRequired) {
		t.Fatal("the sign-in error no longer matches acp.ErrAuthRequired")
	}

	other := agentFailed("Claude Code", "stopped before finishing", errors.New("boom"), "last line")
	if !strings.HasPrefix(other.Error(), "Claude Code stopped before finishing: boom") || !strings.Contains(other.Error(), "last line") {
		t.Fatalf("other error = %q, want the old wording with the stderr tail", other)
	}
}

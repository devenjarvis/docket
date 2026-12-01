//go:build unix

package acp

import (
	"bytes"
	"context"
	"testing"
	"time"
)

// An agent's helper that outlives it still holds the stderr it inherited.
// Close must stop the whole group and not wait on that pipe.
func TestCloseDoesNotWaitOnAChildTheAgentLeftBehind(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	var stderr bytes.Buffer
	began := time.Now()
	if _, err := Start(ctx, "sleep 30 & sleep 30", t.TempDir(), &stderr); err == nil {
		t.Fatal("Start succeeded against a command that speaks no ACP")
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Fatalf("Start took %s to give up", took)
	}
}

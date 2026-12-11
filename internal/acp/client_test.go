package acp_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/devenjarvis/docket/internal/acp"
	"github.com/devenjarvis/docket/internal/acp/acptest"
)

func connect(t *testing.T, a *acptest.Agent) *acp.Client {
	t.Helper()
	cr, aw := io.Pipe()
	ar, cw := io.Pipe()
	go func() { _ = a.Serve(ar, aw); _ = aw.Close() }()
	c := acp.NewClient(cr, cw, func() error { return cw.Close() })
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestModelsAndSetModel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a := &acptest.Agent{Model: "Big"}
	c := connect(t, a)
	if _, err := c.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	if got := c.Models(); got != nil {
		t.Fatalf("Models before session/new = %v, want nil", got)
	}
	sid, err := c.NewSession(ctx, "/tmp")
	if err != nil {
		t.Fatal(err)
	}
	ms := c.Models()
	want := []acp.ModelInfo{{ID: "m-0", Name: "Other"}, {ID: "m-1", Name: "Big"}}
	if len(ms) != len(want) || ms[0] != want[0] || ms[1] != want[1] {
		t.Fatalf("Models = %v, want %v", ms, want)
	}
	ms[0].Name = "mutated"
	if c.Models()[0].Name != "Other" {
		t.Fatal("Models did not return a copy")
	}
	if c.Model() != "Big" {
		t.Fatalf("Model = %q, want Big", c.Model())
	}

	if err := c.SetModel(ctx, sid, "m-0"); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	got := a.ModelChoices()
	if len(got) != 1 || got[0] != (acptest.ModelChoice{SessionID: sid, ModelID: "m-0"}) {
		t.Fatalf("agent saw set_model %v, want [{%s m-0}]", got, sid)
	}
	if c.Model() != "Other" {
		t.Fatalf("Model after SetModel = %q, want Other", c.Model())
	}

	if err := c.SetModel(ctx, sid, "unlisted"); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	if c.Model() != "unlisted" {
		t.Fatalf("Model after SetModel to unknown id = %q, want the id", c.Model())
	}
}

func TestSetModelAgentError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a := &acptest.Agent{Model: "Big", RejectSetModel: true}
	c := connect(t, a)
	if _, err := c.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	sid, err := c.NewSession(ctx, "/tmp")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetModel(ctx, sid, "m-0"); err == nil {
		t.Fatal("SetModel succeeded, want the agent's error")
	}
	if c.Model() != "Big" {
		t.Fatalf("Model after failed SetModel = %q, want Big", c.Model())
	}
}

func TestModelsNilWhenNotReported(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := connect(t, &acptest.Agent{})
	if _, err := c.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.NewSession(ctx, "/tmp"); err != nil {
		t.Fatal(err)
	}
	if got := c.Models(); got != nil {
		t.Fatalf("Models = %v, want nil", got)
	}
}

func TestPromptAuthRequired(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := connect(t, &acptest.Agent{RequireAuth: true})
	if _, err := c.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	sid, err := c.NewSession(ctx, "/tmp")
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Prompt(ctx, sid, "hi", nopHandler{})
	if !errors.Is(err, acp.ErrAuthRequired) {
		t.Fatalf("Prompt error = %v, want one matching acp.ErrAuthRequired", err)
	}
	if errors.Is(&acp.RPCError{Code: -32603, Message: "internal"}, acp.ErrAuthRequired) {
		t.Fatal("an internal error matched ErrAuthRequired")
	}
}

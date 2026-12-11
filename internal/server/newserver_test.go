package server_test

import (
	"testing"

	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/internal/gh"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/internal/server"
)

// The spec tests (spec_*_test.go) build the engine and server through these
// helpers, so they do not name what review.New and server.New take beyond
// home, the GitHub client, the checkout and the engine. This file is not
// sealed: when those parameters change, change these and the spec tests
// follow.

// newEngine is review.New over home, g and prep.
func newEngine(t *testing.T, home string, g gh.Client, prep repo.Preparer) *review.Engine {
	t.Helper()
	return review.New(home, g, prep)
}

// newServer is server.New over eng and home.
func newServer(t *testing.T, eng *review.Engine, home string) *server.Server {
	t.Helper()
	return server.New(eng, home)
}

// ownWorkFromSettings has the engine read, from the saved settings, how it
// works on the user's own pull requests on its own, while it still has such
// settings (tend and self-review modes).
func ownWorkFromSettings(eng *review.Engine, cfg func() config.Config) {
	eng.TendMode = func(r string) string { return cfg().TendIn(r) }
	eng.SelfMode = func(r string) string { return cfg().SelfIn(r) }
}

package review_test

import (
	"testing"

	"github.com/devenjarvis/docket/internal/gh"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/review"
)

// The spec tests (spec_*_test.go) build every engine through these
// helpers, so they do not name what review.New takes beyond home, the GitHub
// client and the checkout, nor how the engine is told about work on the
// user's own pull requests. This file is not sealed: when New's parameters
// or those settings change, change these and the spec tests follow.

// newEngine is review.New over home, g and prep.
func newEngine(t *testing.T, home string, g gh.Client, prep repo.Preparer) *review.Engine {
	t.Helper()
	return review.New(home, g, prep)
}

// newSeededEngine is newEngine over a home set up the way the demo app
// starts. The demo no longer seeds anything into home, so it is newEngine.
func newSeededEngine(t *testing.T, home string, g gh.Client, prep repo.Preparer) *review.Engine {
	t.Helper()
	return newEngine(t, home, g, prep)
}

// ownWork sets up the engine's work on the user's own pull requests:
// branches, when not nil, is where the agent gets a writable checkout of a
// pull request's branch when the user hands it over. Nothing else works on
// them on its own: while the engine still has its tend and self-review modes,
// both are off.
func ownWork(eng *review.Engine, branches repo.Brancher) {
	if branches != nil {
		eng.Branches = branches
	}
	eng.TendMode = func(string) string { return review.TendOff }
	eng.SelfMode = func(string) string { return review.SelfOff }
}

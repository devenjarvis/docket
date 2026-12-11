package review_test

import (
	"testing"

	"github.com/devenjarvis/docket/internal/gh"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/review"
)

// The spec tests (spec_*_test.go) build every engine through these two
// helpers, so they do not name what review.New takes beyond home, the GitHub
// client and the checkout. This file is not sealed: when New's parameters
// change, change these and the spec tests follow.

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

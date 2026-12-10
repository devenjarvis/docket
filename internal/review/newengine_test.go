package review_test

import (
	"testing"

	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/gh"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/internal/rules"
)

// The spec tests (spec_*_test.go) build every engine through these two
// helpers, so they do not name what review.New takes beyond home, the GitHub
// client and the checkout. This file is not sealed: when New's parameters
// change, change these and the spec tests follow.

// newEngine is review.New over home, g and prep.
func newEngine(t *testing.T, home string, g gh.Client, prep repo.Preparer) *review.Engine {
	t.Helper()
	rs, err := rules.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	return review.New(home, g, prep, rs)
}

// newSeededEngine is newEngine over a home the demo has seeded, the way the
// demo app starts.
func newSeededEngine(t *testing.T, home string, g gh.Client, prep repo.Preparer) *review.Engine {
	t.Helper()
	rs, err := rules.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	demo.Seed(home, rs)
	return review.New(home, g, prep, rs)
}

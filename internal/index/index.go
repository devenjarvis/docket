// Package index makes SCIP indexes of a repository's commits with the
// indexers the user has installed (scip-go, scip-typescript, scip-python),
// and keeps them by repository and commit, outside any checkout. The map of
// a change (internal/shape) reads them in place of the import scanner where
// they cover a file.
package index

import (
	"context"
	"time"
)

// DefaultTimeout bounds one indexer's run on one commit.
const DefaultTimeout = 5 * time.Minute

// Keep is how many commits of a repository keep their indexes: the ones
// used most recently. Older commits' indexes are deleted.
const Keep = 20

// Tool is one SCIP indexer.
type Tool struct {
	// Name is the indexer's command, looked up on PATH: "scip-go".
	Name string
	// Exts are the source file extensions it indexes (".go"). It runs on a
	// checkout holding at least one such file.
	Exts []string
	// Args are its arguments, run in the checkout; "{out}" is replaced by
	// the path the index is to be written to.
	Args []string
}

// Tools are the indexers Docket knows: scip-go for Go, scip-typescript for
// TypeScript and JavaScript, scip-python for Python.
func Tools() []Tool {
	return nil
}

// File is one index made for a commit.
type File struct {
	Tool string // the Tool's Name
	Path string // the SCIP index
}

// Indexer makes and keeps indexes.
type Indexer struct {
	// Dir holds the indexes, under a folder per repository and commit.
	Dir string
	// Tools are the indexers to try; nil means Tools().
	Tools []Tool
	// LookPath finds a tool's command; nil means exec.LookPath. An error
	// means the tool is not installed.
	LookPath func(name string) (string, error)
	// Timeout bounds one tool's run; 0 means DefaultTimeout.
	Timeout time.Duration
	// Logf, when set, is told why a tool gave no index.
	Logf func(format string, args ...any)
}

// Index returns the indexes of checkout, a clean checkout of commit in repo
// ("owner/name"), one for each tool that is installed and whose language the
// checkout holds, sorted by tool name. An index already made for the commit
// is reused; a tool that failed on the commit before is not run again. A
// tool that fails, times out or writes no index gives none. Index never
// writes into checkout, and marks the commit used for Keep.
func (x *Indexer) Index(ctx context.Context, repo, commit, checkout string) []File {
	return nil
}

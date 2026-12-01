// Package repo keeps a local copy of each repository Docket reads and cuts
// two throwaway checkouts per pull request: the head, and the commit it
// branched from. The agent runs code in both, which is how a before/after
// comparison gets measured instead of guessed.
package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/devenjarvis/docket/internal/model"
)

// Workspace is one review's directories. Everything lives under Dir.
type Workspace struct {
	Dir     string `json:"dir"`
	Head    string `json:"head"`    // checkout of the PR's head
	Base    string `json:"base"`    // checkout of the merge base
	Scratch string `json:"scratch"` // the agent's working files
	Out     string `json:"out"`     // what the agent hands back
	// MergeBase is the commit Base is checked out at.
	MergeBase string `json:"mergeBase"`
}

// Preparer makes a Workspace for a PR and returns its diff.
type Preparer interface {
	Prepare(ctx context.Context, pr model.PR) (Workspace, string, error)
	// Release removes a workspace's checkouts.
	Release(ctx context.Context, pr model.PR, ws Workspace)
}

// Againer is a Preparer that can check a pull request it prepared out once
// more, so a second reader has checkouts of its own to build and run in.
type Againer interface {
	// PrepareAgain makes ws's Scratch and Out and checks the pull request's
	// head out into ws.Head and ws.MergeBase into ws.Base. ws comes from
	// Beside on a workspace Prepare returned.
	PrepareAgain(ctx context.Context, pr model.PR, ws Workspace) error
}

// Beside returns the directories of another reader of the same pull
// request at the same head: ws.Dir/readers/<name>, laid out like ws, with
// ws's merge base. It creates nothing.
func Beside(ws Workspace, name string) Workspace {
	dir := filepath.Join(ws.Dir, "readers", name)
	return Workspace{
		Dir: dir, Head: filepath.Join(dir, "head"), Base: filepath.Join(dir, "base"),
		Scratch: filepath.Join(dir, "scratch"), Out: filepath.Join(dir, "out"),
		MergeBase: ws.MergeBase,
	}
}

// Shower reads one file as it is at a commit, from the repository's local
// copy, after the checkouts are gone. It is how a diff shows more of the
// lines around a change.
type Shower interface {
	Show(ctx context.Context, pr model.PR, rev, path string) ([]byte, error)
}

// MaxShow is the largest file Show returns, so a generated file or a data
// dump cannot fill the page.
const MaxShow = 2 << 20

// ErrTooBig is returned by Show for a file over MaxShow.
var ErrTooBig = errors.New("the file is too big to show")

// Git is the real Preparer.
type Git struct {
	// Home is Docket's data directory.
	Home string
	// Remote returns the URL to clone a repository from; nil means GitHub
	// over HTTPS.
	Remote func(pr model.PR) string
}

// Layout returns the directories for a PR at a head commit, without creating
// them.
func Layout(home string, pr model.PR) Workspace {
	sha := pr.HeadSHA
	if len(sha) > 10 {
		sha = sha[:10]
	}
	dir := filepath.Join(home, "reviews", pr.Owner, pr.Repo, fmt.Sprint(pr.Number), sha)
	return Workspace{
		Dir: dir, Head: filepath.Join(dir, "head"), Base: filepath.Join(dir, "base"),
		Scratch: filepath.Join(dir, "scratch"), Out: filepath.Join(dir, "out"),
	}
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	return gitWith(ctx, dir, nil, args...)
}

// gitWith runs git with global options pre before args.
func gitWith(ctx context.Context, dir string, pre []string, args ...string) (string, error) {
	// gh hands git a token for private repositories without the user having
	// to run `gh auth setup-git`.
	full := append([]string{
		"-c", "credential.helper=",
		"-c", "credential.helper=!gh auth git-credential",
		"-c", "advice.detachedHead=false",
	}, pre...)
	full = append(full, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	// Once ctx ends and git is killed, do not wait on a helper of its (a
	// remote helper, the credential helper) that still holds the pipes.
	cmd.WaitDelay = 2 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", args[0], msg)
	}
	return stdout.String(), nil
}

func (g Git) mirror(pr model.PR) string {
	return filepath.Join(g.Home, "repos", pr.Owner, pr.Repo+".git")
}

// sync makes sure the PR's repository has a local mirror and fetches the
// PR's head into refs/docket/<number>/head, along with any extra refspecs.
// It returns the mirror's path and the head ref.
func (g Git) sync(ctx context.Context, pr model.PR, extra ...string) (string, string, error) {
	mirror := g.mirror(pr)
	// Two pull requests from a repository Docket has not met are often read
	// at once: only one of them may clone it.
	unlock := lockMirror(mirror)
	err := g.clone(ctx, pr, mirror)
	unlock()
	if err != nil {
		return mirror, "", err
	}
	headRef := fmt.Sprintf("refs/docket/%d/head", pr.Number)
	args := append([]string{"fetch", "--force", "origin",
		fmt.Sprintf("+refs/pull/%d/head:%s", pr.Number, headRef)}, extra...)
	if _, err := git(ctx, mirror, args...); err != nil {
		return mirror, "", err
	}
	return mirror, headRef, nil
}

// mirrors holds one lock per mirror path.
var mirrors sync.Map

// lockMirror takes the lock for one mirror and returns its unlock.
func lockMirror(mirror string) func() {
	m, _ := mirrors.LoadOrStore(mirror, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// clone makes the repository's mirror when there is none yet.
func (g Git) clone(ctx context.Context, pr model.PR, mirror string) error {
	if _, err := os.Stat(filepath.Join(mirror, "HEAD")); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(mirror), 0o755); err != nil {
			return err
		}
		url := fmt.Sprintf("https://github.com/%s/%s.git", pr.Owner, pr.Repo)
		if g.Remote != nil {
			url = g.Remote(pr)
		}
		// Blobs arrive when a checkout needs them, so a large repository
		// costs only its history up front.
		if _, err := git(ctx, "", "clone", "--bare", "--filter=blob:none", url, mirror); err != nil {
			return err
		}
	}
	return nil
}

func (g Git) Prepare(ctx context.Context, pr model.PR) (Workspace, string, error) {
	ws := Layout(g.Home, pr)
	baseRef := fmt.Sprintf("refs/docket/%d/base", pr.Number)
	mirror, headRef, err := g.sync(ctx, pr, fmt.Sprintf("+refs/heads/%s:%s", pr.BaseRef, baseRef))
	if err != nil {
		return ws, "", err
	}
	head := pr.HeadSHA
	if head == "" {
		head = headRef
	}
	mb, err := git(ctx, mirror, "merge-base", head, baseRef)
	if err != nil {
		return ws, "", err
	}
	ws.MergeBase = strings.TrimSpace(mb)

	for _, d := range []string{ws.Scratch, ws.Out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return ws, "", err
		}
	}
	for _, co := range []struct{ dir, rev string }{{ws.Head, head}, {ws.Base, ws.MergeBase}} {
		if _, err := os.Stat(filepath.Join(co.dir, ".git")); err == nil {
			continue
		}
		_, _ = git(ctx, mirror, "worktree", "prune")
		if _, err := git(ctx, mirror, "worktree", "add", "--force", "--detach", co.dir, co.rev); err != nil {
			return ws, "", err
		}
	}
	d, err := git(ctx, mirror, "diff", "--no-color", "--no-ext-diff", "-M", ws.MergeBase, head)
	if err != nil {
		return ws, "", err
	}
	return ws, d, nil
}

var _ Againer = Git{}

// PrepareAgain adds worktrees for ws from the mirror Prepare already
// fetched into.
func (g Git) PrepareAgain(ctx context.Context, pr model.PR, ws Workspace) error {
	if ws.MergeBase == "" {
		return errors.New("no merge base to check out: prepare the pull request first")
	}
	mirror := g.mirror(pr)
	head := pr.HeadSHA
	if head == "" {
		head = fmt.Sprintf("refs/docket/%d/head", pr.Number)
	}
	for _, d := range []string{ws.Scratch, ws.Out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	for _, co := range []struct{ dir, rev string }{{ws.Head, head}, {ws.Base, ws.MergeBase}} {
		if _, err := os.Stat(filepath.Join(co.dir, ".git")); err == nil {
			continue
		}
		_, _ = git(ctx, mirror, "worktree", "prune")
		if _, err := git(ctx, mirror, "worktree", "add", "--force", "--detach", co.dir, co.rev); err != nil {
			return err
		}
	}
	return nil
}

// Show reads path at rev from the mirror. The mirror is a partial clone, so
// git fetches the blob if no checkout has needed it yet.
func (g Git) Show(ctx context.Context, pr model.PR, rev, path string) ([]byte, error) {
	if rev == "" || path == "" || strings.HasPrefix(path, "-") || strings.HasPrefix(rev, "-") {
		return nil, fmt.Errorf("no file to show")
	}
	mirror := g.mirror(pr)
	obj := rev + ":" + path
	size, err := git(ctx, mirror, "cat-file", "-s", obj)
	if err != nil {
		return nil, err
	}
	if n, _ := strconv.Atoi(strings.TrimSpace(size)); n > MaxShow {
		return nil, ErrTooBig
	}
	out, err := git(ctx, mirror, "cat-file", "blob", obj)
	if err != nil {
		return nil, err
	}
	return []byte(out), nil
}

func (g Git) Release(ctx context.Context, pr model.PR, ws Workspace) {
	mirror := g.mirror(pr)
	for _, d := range []string{ws.Head, ws.Base} {
		_, _ = git(ctx, mirror, "worktree", "remove", "--force", d)
	}
	_ = os.RemoveAll(ws.Scratch)
	_, _ = git(ctx, mirror, "worktree", "prune")
}

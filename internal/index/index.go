// Package index makes SCIP indexes of a repository's commits with the
// indexers the user has installed (scip-go, scip-typescript, scip-python),
// and keeps them by repository and commit, outside any checkout. The map of
// a change (internal/shape) reads them in place of the import scanner where
// they cover a file.
//
// The indexes live under Indexer.Dir:
//
//	<owner>/<name>/recent.json          the commits, most recently used first
//	<owner>/<name>/<commit>/<tool>.scip an index
//	<owner>/<name>/<commit>/<tool>.failed why the tool gave none
package index

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// DefaultTimeout bounds one indexer's run on one commit.
const DefaultTimeout = 5 * time.Minute

// Keep is how many commits of a repository keep their indexes: the ones
// used most recently. Older commits' indexes are deleted.
const Keep = 20

// maxWalk bounds how many entries of a checkout are looked at to find its
// languages.
const maxWalk = 200_000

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
	// Setup, when set, readies one run on checkout: it may write files into
	// scratch, a folder outside the checkout that is removed after the run,
	// and returns arguments to add after Args.
	Setup func(checkout, scratch string) ([]string, error)
}

// Tools are the indexers Docket knows: scip-go for Go, scip-typescript for
// TypeScript and JavaScript, scip-python for Python.
func Tools() []Tool {
	return []Tool{
		{
			Name: "scip-go",
			Exts: []string{".go"},
			// Tests are not modules on the map.
			Args: []string{"index", "--quiet", "--skip-tests", "--output", "{out}"},
		},
		{
			Name:  "scip-typescript",
			Exts:  []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"},
			Args:  []string{"index", "--no-progress-bar", "--output", "{out}"},
			Setup: tsSetup,
		},
		{
			Name: "scip-python",
			Exts: []string{".py"},
			// "." names no package, as scip-typescript's symbols for the
			// repository's own files do, so the repository's own symbols
			// never read as an outside package.
			Args:  []string{"index", "--quiet", "--project-name", ".", "--project-version", ".", "--output", "{out}"},
			Setup: pySetup,
		},
	}
}

// tsSetup gives scip-typescript a project when the checkout has no
// tsconfig.json at its root. Its own --infer-tsconfig would write one into
// the checkout, so Docket writes one into scratch instead, taking in every
// TypeScript and JavaScript file of the checkout.
func tsSetup(checkout, scratch string) ([]string, error) {
	if _, err := os.Stat(filepath.Join(checkout, "tsconfig.json")); err == nil {
		return nil, nil
	}
	root := filepath.ToSlash(checkout)
	cfg := map[string]any{
		"compilerOptions": map[string]any{"allowJs": true, "noEmit": true},
		"include":         []string{root + "/**/*"},
		"exclude":         []string{root + "/**/node_modules", root + "/**/.*"},
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	p := filepath.Join(scratch, "tsconfig.json")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		return nil, err
	}
	return []string{p}, nil
}

// pySetup gives scip-python an empty environment, so it reads only the
// checkout and does not ask pip what is installed.
func pySetup(_, scratch string) ([]string, error) {
	p := filepath.Join(scratch, "environment.json")
	if err := os.WriteFile(p, []byte("[]\n"), 0o644); err != nil {
		return nil, err
	}
	return []string{"--environment", p}, nil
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

	once   sync.Mutex
	logged map[string]bool // messages said once per Indexer
}

// Index returns the indexes of checkout, a clean checkout of commit in repo
// ("owner/name"), one for each tool that is installed and whose language the
// checkout holds, sorted by tool name. An index already made for the commit
// is reused; a tool that failed on the commit before is not run again. A
// tool that fails, times out or writes no index gives none. Index never
// writes into checkout, and marks the commit used for Keep.
func (x *Indexer) Index(ctx context.Context, repo, commit, checkout string) []File {
	if x.Dir == "" || commit == "" || checkout == "" {
		return nil
	}
	repoDir, ok := x.repoDir(repo)
	if !ok {
		return nil
	}
	commitName, ok := safeName(commit)
	if !ok {
		return nil
	}
	commitDir := filepath.Join(repoDir, commitName)
	if inside(checkout, commitDir) {
		x.logf("index: %s is inside the checkout %s; not indexing", x.Dir, checkout)
		return nil
	}

	tools := x.Tools
	if tools == nil {
		tools = Tools()
	}
	exts := languages(checkout, tools)
	var want []Tool
	for _, t := range tools {
		if slices.ContainsFunc(t.Exts, func(e string) bool { return exts[e] }) {
			want = append(want, t)
		}
	}

	// The commit is used now, and busy until this call is done, so a prune
	// by another call does not delete it from under us.
	unlockCommit := lock(commitDir)
	defer unlockCommit()
	x.use(repoDir, commitName)
	defer x.done(repoDir, commitName)

	var out []File
	for _, t := range want {
		if ctx.Err() != nil {
			break
		}
		if p, ok := x.indexWith(ctx, t, repo, commit, checkout, commitDir); ok {
			out = append(out, File{Tool: t.Name, Path: p})
		}
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Tool, b.Tool) })
	return out
}

// indexWith gives the tool's index of the commit: the one it made before,
// or a new one. It does not run a tool that failed on the commit before.
func (x *Indexer) indexWith(ctx context.Context, t Tool, repo, commit, checkout, commitDir string) (string, bool) {
	name, ok := safeName(t.Name)
	if !ok {
		return "", false
	}
	final := filepath.Join(commitDir, name+".scip")
	failed := filepath.Join(commitDir, name+".failed")
	if info, err := os.Stat(final); err == nil && info.Mode().IsRegular() {
		return final, true
	}
	if _, err := os.Stat(failed); err == nil {
		x.logOnce("index: %s failed on %s@%s before; not running it again", t.Name, repo, short(commit))
		return "", false
	}
	lookPath := x.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	bin, err := lookPath(t.Name)
	if err != nil {
		x.logOnce("index: %s is not installed, so its files are read from their import statements", t.Name)
		return "", false
	}
	if err := os.MkdirAll(commitDir, 0o755); err != nil {
		x.logf("index: %v", err)
		return "", false
	}
	why, transient := x.run(ctx, t, bin, checkout, commitDir, final)
	if why == "" {
		return final, true
	}
	x.logf("index: %s gave no index of %s@%s: %s", t.Name, repo, short(commit), why)
	if !transient {
		_ = os.WriteFile(failed, []byte(why+"\n"), 0o644)
	}
	return "", false
}

// run runs the tool on the checkout, writing its index to a scratch folder
// beside final and moving it there when the run succeeds. It returns why
// the tool gave no index ("" when it gave one), and whether that is
// transient (the read was called off), so it is no failure of the tool's.
func (x *Indexer) run(ctx context.Context, t Tool, bin, checkout, commitDir, final string) (string, bool) {
	scratch, err := os.MkdirTemp(commitDir, ".run-")
	if err != nil {
		return err.Error(), true
	}
	defer os.RemoveAll(scratch)
	tmp := filepath.Join(scratch, "index.scip")
	args := make([]string, 0, len(t.Args))
	for _, a := range t.Args {
		args = append(args, strings.ReplaceAll(a, "{out}", tmp))
	}
	if t.Setup != nil {
		more, err := t.Setup(checkout, scratch)
		if err != nil {
			return "could not set up its run: " + err.Error(), true
		}
		args = append(args, more...)
	}

	timeout := x.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin, args...)
	cmd.Dir = checkout
	tail := &tailBuffer{max: 2048}
	cmd.Stdout, cmd.Stderr = tail, tail
	group(cmd)
	// A child that keeps the output open after the kill does not keep the
	// review waiting.
	cmd.WaitDelay = 5 * time.Second
	err = cmd.Run()
	switch {
	case ctx.Err() != nil:
		return "the read was called off", true
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		return fmt.Sprintf("it ran past %s", timeout), false
	case err != nil:
		return fmt.Sprintf("%v%s", err, tail.say()), false
	}
	info, err := os.Stat(tmp)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return "it wrote no index" + tail.say(), false
	}
	if err := os.Rename(tmp, final); err != nil {
		return err.Error(), true
	}
	return "", false
}

// languages are the extensions, of those the tools index, that files in
// the checkout have. It skips installed packages and dot-folders, and
// stops once every extension is found.
func languages(checkout string, tools []Tool) map[string]bool {
	want := map[string]bool{}
	for _, t := range tools {
		for _, e := range t.Exts {
			want[e] = true
		}
	}
	found := map[string]bool{}
	n := 0
	done := errors.New("done")
	_ = filepath.WalkDir(checkout, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == checkout {
				return err
			}
			return nil
		}
		if n++; n > maxWalk {
			return done
		}
		if d.IsDir() {
			if p != checkout && skipDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if e := filepath.Ext(d.Name()); want[e] && !found[e] {
			found[e] = true
			if len(found) == len(want) {
				return done
			}
		}
		return nil
	})
	return found
}

// skipDir says a folder is not looked in: installed packages, and every
// dot-folder, version control's among them.
func skipDir(name string) bool {
	return name == "node_modules" || name == "vendor" || name == "__pycache__" || strings.HasPrefix(name, ".")
}

// repoDir is the folder of a repository's indexes.
func (x *Indexer) repoDir(repo string) (string, bool) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return "", false
	}
	o, ok1 := safeName(owner)
	n, ok2 := safeName(name)
	if !ok1 || !ok2 {
		return "", false
	}
	return filepath.Join(x.Dir, o, n), true
}

// safeName is s as one path element: anything but letters, digits, ".",
// "-" and "_" becomes "_". A name of only dots is refused.
func safeName(s string) (string, bool) {
	if s == "" || strings.Trim(s, ".") == "" {
		return "", false
	}
	b := []byte(s)
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
			b[i] = '_'
		}
	}
	return string(b), true
}

// inside says whether p is dir or under it.
func inside(dir, p string) bool {
	a, err1 := filepath.Abs(dir)
	b, err2 := filepath.Abs(p)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(a, b)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func short(sha string) string {
	if len(sha) > 10 {
		return sha[:10]
	}
	return sha
}

func (x *Indexer) logf(format string, args ...any) {
	if x.Logf != nil {
		x.Logf(format, args...)
	}
}

// logOnce says a message once per Indexer: that a tool is not installed
// is news once, not on every read.
func (x *Indexer) logOnce(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	x.once.Lock()
	if x.logged == nil {
		x.logged = map[string]bool{}
	}
	seen := x.logged[msg]
	x.logged[msg] = true
	x.once.Unlock()
	if !seen {
		x.logf("%s", msg)
	}
}

// tailBuffer keeps the end of a tool's output, for the log.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	b   []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if over := len(t.b) - t.max; over > 0 {
		t.b = t.b[over:]
	}
	return len(p), nil
}

// say is the output's last line, after ": ", or "" when there was none.
func (t *tailBuffer) say() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := bytes.TrimSpace(t.b)
	if i := bytes.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	if len(s) == 0 {
		return ""
	}
	return ": " + string(bytes.TrimSpace(s))
}

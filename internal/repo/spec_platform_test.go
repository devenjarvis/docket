package repo_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/specs"
)

func nl(s string) string { return strings.ReplaceAll(s, `\n`, "\n") }

func repoCtx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return c
}

// git runs git in dir as a test author, and returns its trimmed output.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Spec", "GIT_AUTHOR_EMAIL=spec@example.com",
		"GIT_COMMITTER_NAME=Spec", "GIT_COMMITTER_EMAIL=spec@example.com",
		"GIT_CONFIG_NOSYSTEM=1",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, dir, msg string) string {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", msg)
	return git(t, dir, "rev-parse", "HEAD")
}

// upstream is a repository as GitHub would hold it: a working copy the test
// edits (src) and the bare repository Docket clones from (origin), which
// carries each pull request's head as refs/pull/N/head.
type upstream struct {
	t           *testing.T
	src, origin string
}

func newUpstream(t *testing.T) *upstream {
	root := t.TempDir()
	u := &upstream{t: t, src: filepath.Join(root, "src"), origin: filepath.Join(root, "origin.git")}
	if err := os.MkdirAll(u.src, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, u.src, "init", "-q", "-b", "main")
	return u
}

// publish copies every ref of src to origin.
func (u *upstream) publish() {
	if _, err := os.Stat(u.origin); err != nil {
		git(u.t, filepath.Dir(u.origin), "init", "-q", "--bare", u.origin)
		git(u.t, u.origin, "config", "uploadpack.allowAnySHA1InWant", "true")
	}
	git(u.t, u.src, "push", "-q", "--force", u.origin, "refs/heads/*:refs/heads/*", "refs/tags/*:refs/tags/*", "refs/pull/*:refs/pull/*")
}

func (u *upstream) git() repo.Git {
	return repo.Git{Home: u.t.TempDir(), Remote: func(model.PR) string { return u.origin }}
}

// PLAT-037: Where a review's checkouts live
func TestPLAT_037(t *testing.T) {
	var home string
	var pr model.PR
	var ws repo.Workspace
	brine.Scenario(t, specs.PLAT_037, "5942", brine.NewSteps().
		Given("Docket's home {home} and pull request {request} at head {head}", func(s *brine.Step) {
			home = s.Str("home")
			owner, name, n, ok := model.ParseRef(s.Str("request"))
			s.Assert(ok, "the reference parses")
			pr = model.PR{Owner: owner, Repo: name, Number: n, HeadSHA: s.Str("head")}
		}).
		When("the review layout is worked out", func(s *brine.Step) {
			ws = repo.Layout(home, pr)
		}).
		Then("the review directory is {text}", func(s *brine.Step) {
			s.Equal(ws.Dir, s.Str("text"))
		}).
		And("the head, base, scratch and out directories are {are} inside it", func(s *brine.Step) {
			var got []string
			for _, p := range []string{ws.Head, ws.Base, ws.Scratch, ws.Out} {
				rel, err := filepath.Rel(ws.Dir, p)
				s.NoError(err)
				got = append(got, rel)
			}
			s.Equal(strings.Join(got, "; "), s.Str("are"))
		}))
}

// PLAT-038: Head and fork point after the base branch moved
func TestPLAT_038(t *testing.T) {
	u := newUpstream(t)
	var fork, head string
	var pr model.PR
	var ws repo.Workspace
	var diff string
	var err error
	brine.Scenario(t, specs.PLAT_038, "a71d", brine.NewSteps().
		Given("a repository where {text} has {has} as {text2} at the commit tagged {tagged}", func(s *brine.Step) {
			s.Equal(s.Str("text"), "main")
			write(t, u.src, s.Str("has"), nl(s.Str("text2")))
			fork = commit(t, u.src, "fork point")
			git(t, u.src, "tag", s.Str("tagged"))
		}).
		And("pull request {s}'s head changes {changes} to {text} and adds {adds}", func(s *brine.Step) {
			git(t, u.src, "checkout", "-q", "-b", "feature")
			write(t, u.src, s.Str("changes"), nl(s.Str("text")))
			write(t, u.src, s.Str("adds"), "new\n")
			head = commit(t, u.src, "the change")
			git(t, u.src, "update-ref", fmt.Sprintf("refs/pull/%d/head", s.Int("s")), head)
			git(t, u.src, "checkout", "-q", "main")
		}).
		And("{text} then gains {gains}", func(s *brine.Step) {
			git(t, u.src, "checkout", "-q", s.Str("text"))
			write(t, u.src, s.Str("gains"), "later\n")
			commit(t, u.src, "main moves on")
		}).
		When("Docket prepares the review of pull request {against} against {against2}", func(s *brine.Step) {
			u.publish()
			pr = model.PR{
				Owner: "acme", Repo: "api", Number: s.Int("against"), Title: "The change", Author: "pat",
				HeadSHA: head, HeadRef: "feature",
				BaseRef: s.Str("against2"), BaseSHA: git(t, u.src, "rev-parse", s.Str("against2")),
			}
			ws, diff, err = u.git().Prepare(repoCtx(t), pr)
			s.NoError(err)
		}).
		Then("the merge base is the commit tagged {tagged}", func(s *brine.Step) {
			s.Equal(ws.MergeBase, git(t, u.src, "rev-parse", s.Str("tagged")+"^{commit}"))
			s.Equal(ws.MergeBase, fork)
		}).
		And("the head checkout's {checkouts} is {text}", func(s *brine.Step) {
			b, rerr := os.ReadFile(filepath.Join(ws.Head, s.Str("checkouts")))
			s.NoError(rerr)
			s.Equal(string(b), nl(s.Str("text")))
		}).
		And("the base checkout's {checkouts} is {text} and it has {has} {text2}", func(s *brine.Step) {
			b, rerr := os.ReadFile(filepath.Join(ws.Base, s.Str("checkouts")))
			s.NoError(rerr)
			s.Equal(string(b), nl(s.Str("text")))
			_, serr := os.Stat(filepath.Join(ws.Base, s.Str("has")))
			s.Equal(fmt.Sprint(serr == nil), s.Str("text2"))
		}).
		And("the diff mentions {mentions} and {text} but not {not}", func(s *brine.Step) {
			s.Contains(diff, s.Str("mentions"))
			s.Contains(diff, s.Str("text"))
			s.Assert(!strings.Contains(diff, s.Str("not")), "the diff does not mention "+s.Str("not"))
		}))
}

// PLAT-039: A re-read reuses the checkouts and release removes them
func TestPLAT_039(t *testing.T) {
	u := newUpstream(t)
	var g repo.Git
	var pr model.PR
	var ws repo.Workspace
	var second error
	brine.Scenario(t, specs.PLAT_039, "4e05", brine.NewSteps().
		Given("a review of pull request {that} that Docket has prepared once", func(s *brine.Step) {
			write(t, u.src, "a.txt", "one\n")
			base := commit(t, u.src, "base")
			git(t, u.src, "checkout", "-q", "-b", "feature")
			write(t, u.src, "a.txt", "two\n")
			head := commit(t, u.src, "change")
			git(t, u.src, "update-ref", fmt.Sprintf("refs/pull/%d/head", s.Int("that")), head)
			git(t, u.src, "checkout", "-q", "main")
			u.publish()
			g = u.git()
			pr = model.PR{Owner: "acme", Repo: "api", Number: s.Int("that"), HeadSHA: head, HeadRef: "feature", BaseRef: "main", BaseSHA: base}
			_, _, err := g.Prepare(repoCtx(t), pr)
			s.NoError(err)
		}).
		When("Docket prepares it again and then releases it", func(s *brine.Step) {
			ws, _, second = g.Prepare(repoCtx(t), pr)
			if second == nil {
				g.Release(repoCtx(t), pr, ws)
			} else {
				ws = repo.Layout(g.Home, pr)
			}
		}).
		Then("the second prepare's error is {text}", func(s *brine.Step) {
			msg := ""
			if second != nil {
				msg = second.Error()
			}
			s.Equal(msg, s.Str("text"))
		}).
		And("after release the head checkout, base checkout and scratch exist {exist}", func(s *brine.Step) {
			for _, p := range []string{ws.Head, ws.Base, ws.Scratch} {
				_, err := os.Stat(p)
				s.Equal(fmt.Sprintf("%s: %v", filepath.Base(p), err == nil), fmt.Sprintf("%s: %s", filepath.Base(p), s.Str("exist")))
			}
		}))
}

// branchRepo is an upstream holding pull request owner/repo#N's head branch,
// two commits past main.
func branchRepo(t *testing.T, s *brine.Step, ref, branch string) (*upstream, model.PR) {
	owner, name, n, ok := model.ParseRef(ref)
	s.Assert(ok, "the reference parses")
	u := newUpstream(t)
	write(t, u.src, "a.txt", "one\n")
	base := commit(t, u.src, "base")
	git(t, u.src, "checkout", "-q", "-b", branch)
	write(t, u.src, "a.txt", "two\n")
	commit(t, u.src, "first change")
	write(t, u.src, "b.txt", "more\n")
	head := commit(t, u.src, "second change")
	git(t, u.src, "update-ref", fmt.Sprintf("refs/pull/%d/head", n), head)
	git(t, u.src, "checkout", "-q", "main")
	u.publish()
	pr := model.PR{
		Owner: owner, Repo: name, Number: n, Author: "pat",
		HeadSHA: head, HeadRef: branch, BaseRef: "main", BaseSHA: base,
	}
	return u, pr
}

// PLAT-040: Where Docket will make a writable checkout
func TestPLAT_040(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_040, "4eb2", func(row *brine.RowSpec) *brine.Steps {
		var u *upstream
		var pr model.PR
		var st model.MergeState
		var err error
		return brine.NewSteps().
			Given("pull request {request} by {text} whose branch is in {repo} with maintainers can modify {modifiable}", func(s *brine.Step) {
				u, pr = branchRepo(t, s, s.Str("request"), "feature")
				pr.Author = s.Str("text")
				st = model.MergeState{HeadRepo: s.Str("repo"), MaintainerCanModify: s.Str("modifiable") == "true"}
			}).
			When("Docket prepares a writable checkout of it", func(s *brine.Step) {
				g := u.git()
				var b repo.Branch
				b, err = g.PrepareBranch(repoCtx(t), pr, st)
				if err == nil {
					t.Cleanup(func() { g.ReleaseBranch(context.Background(), pr, b) })
				}
			}).
			Then("the result is {result}", func(s *brine.Step) {
				got := "ok"
				if err != nil {
					got = err.Error()
				}
				s.Equal(got, s.Str("result"))
			})
	})
}

// PLAT-041: Pushes that are refused
func TestPLAT_041(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_041, "72bb", func(row *brine.RowSpec) *brine.Steps {
		var u *upstream
		var g repo.Git
		var pr model.PR
		var b repo.Branch
		var err error
		return brine.NewSteps().
			Given("a writable checkout of pull request {request} on branch {branch}", func(s *brine.Step) {
				u, pr = branchRepo(t, s, s.Str("request"), s.Str("branch"))
				g = u.git()
				var perr error
				b, perr = g.PrepareBranch(repoCtx(t), pr, model.MergeState{HeadRepo: pr.Owner + "/" + pr.Repo})
				s.NoError(perr)
				if perr == nil {
					t.Cleanup(func() { g.ReleaseBranch(context.Background(), pr, b) })
				}
			}).
			When("{event}", func(s *brine.Step) {
				switch s.Str("event") {
				case "Docket pushes a commit that does not descend from the checkout's start":
					git(t, b.Work, "checkout", "-q", "--detach", b.Start+"~1")
					write(t, b.Work, "c.txt", "elsewhere\n")
					off := commit(t, b.Work, "not on top")
					err = g.Push(repoCtx(t), b, pr, b.Start, off)
				case "someone pushes to feature on GitHub, then Docket pushes a fix on the checkout's start":
					git(t, u.src, "checkout", "-q", pr.HeadRef)
					write(t, u.src, "d.txt", "someone else\n")
					commit(t, u.src, "someone pushed")
					git(t, u.src, "checkout", "-q", "main")
					u.publish()
					write(t, b.Work, "fix.txt", "the fix\n")
					fix := commit(t, b.Work, "the fix")
					err = g.Push(repoCtx(t), b, pr, b.Start, fix)
				default:
					s.Assert(false, "a known event: "+s.Str("event"))
				}
			}).
			Then("the push fails as {error}", func(s *brine.Step) {
				s.Assert(err != nil, "the push fails")
				if err != nil {
					s.Contains(err.Error(), s.Str("error"))
				}
			})
	})
}

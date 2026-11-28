package gh_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/gh"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/specs"
)

// The fake gh is this test binary itself: a small shell script points the
// GitHub client at it with FAKE_GH_DIR set, and TestMain answers as gh
// would, from the rules in that directory, recording every call.

const fakeGHEnv = "DOCKET_SPEC_FAKE_GH_DIR"

func TestMain(m *testing.M) {
	if dir := os.Getenv(fakeGHEnv); dir != "" {
		os.Exit(runFakeGH(dir, os.Args[1:]))
	}
	os.Exit(m.Run())
}

// ghRule answers every call whose arguments (raw or URL-decoded) contain
// Match. The first matching rule wins.
type ghRule struct {
	Match  string `json:"match"`
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Code   int    `json:"code"`
}

const emptySearch = `{"total_count":0,"incomplete_results":false,"items":[]}`

func runFakeGH(dir string, args []string) int {
	raw, _ := json.Marshal(args)
	if f, err := os.OpenFile(filepath.Join(dir, "calls.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		_, _ = f.Write(append(raw, '\n'))
		_ = f.Close()
	}
	var rules []ghRule
	if b, err := os.ReadFile(filepath.Join(dir, "rules.json")); err == nil {
		_ = json.Unmarshal(b, &rules)
	}
	hay := strings.Join(args, " ") + "\n" + decoded(args)
	for _, r := range rules {
		if strings.Contains(hay, r.Match) {
			fmt.Fprint(os.Stdout, r.Stdout)
			fmt.Fprint(os.Stderr, r.Stderr)
			return r.Code
		}
	}
	fmt.Fprint(os.Stdout, emptySearch)
	return 0
}

func decoded(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if d, err := url.QueryUnescape(a); err == nil {
			out[i] = d
		} else {
			out[i] = a
		}
	}
	return strings.Join(out, " ")
}

type fakeGH struct {
	dir   string
	rules []ghRule
	cli   gh.CLI
}

func newFakeGH(t *testing.T) *fakeGH {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "gh")
	script := fmt.Sprintf("#!/bin/sh\n%s=%q exec %q \"$@\"\n", fakeGHEnv, dir, exe)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &fakeGH{dir: dir, cli: gh.CLI{Bin: bin}}
}

func (f *fakeGH) on(r ghRule) {
	f.rules = append(f.rules, r)
	raw, _ := json.Marshal(f.rules)
	_ = os.WriteFile(filepath.Join(f.dir, "rules.json"), raw, 0o644)
}

func (f *fakeGH) answer(match string, v any) {
	raw, _ := json.Marshal(v)
	f.on(ghRule{Match: match, Stdout: string(raw)})
}

func (f *fakeGH) calls() [][]string {
	b, _ := os.ReadFile(filepath.Join(f.dir, "calls.jsonl"))
	var out [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var args []string
		_ = json.Unmarshal([]byte(line), &args)
		out = append(out, args)
	}
	return out
}

// searches lists the search query of every call that ran one, in order.
func (f *fakeGH) searches() []string {
	var out []string
	for _, args := range f.calls() {
		for _, a := range args {
			d := a
			if u, err := url.QueryUnescape(a); err == nil {
				d = u
			}
			if !strings.Contains(d, "is:pr") {
				continue
			}
			if i := strings.Index(d, "q="); i >= 0 {
				d = d[i+2:]
				if j := strings.Index(d, "&"); j >= 0 {
					d = d[:j]
				}
			}
			out = append(out, strings.TrimSpace(d))
		}
	}
	return out
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return c
}

func ref(s *brine.Step, text string) (string, string, int) {
	owner, repo, n, ok := model.ParseRef(text)
	s.Assert(ok, "reference "+text+" parses")
	return owner, repo, n
}

// searchItem is one pull request as GitHub's issue search returns it.
func searchItem(s *brine.Step, key, title, author string) map[string]any {
	owner, repo, n := ref(s, key)
	return map[string]any{
		"number":         n,
		"title":          title,
		"user":           map[string]any{"login": author},
		"repository_url": "https://api.github.com/repos/" + owner + "/" + repo,
		"html_url":       fmt.Sprintf("https://github.com/%s/%s/pull/%d", owner, repo, n),
		"pull_request":   map[string]any{"url": fmt.Sprintf("https://api.github.com/repos/%s/%s/pulls/%d", owner, repo, n)},
		"draft":          false,
		"state":          "open",
		"updated_at":     "2026-11-20T10:00:00Z",
	}
}

func searchResult(items ...map[string]any) map[string]any {
	if items == nil {
		items = []map[string]any{}
	}
	return map[string]any{"total_count": len(items), "incomplete_results": false, "items": items}
}

func keys(prs []model.PR) string {
	out := make([]string, len(prs))
	for i, p := range prs {
		out[i] = p.Key()
	}
	return strings.Join(out, "; ")
}

func byKey(prs []model.PR, key string) (model.PR, bool) {
	for _, p := range prs {
		if p.Key() == key {
			return p, true
		}
	}
	return model.PR{}, false
}

// restPR is one pull request as GitHub's REST API returns it.
func restPR(s *brine.Step, key string) map[string]any {
	owner, repo, n := ref(s, key)
	return map[string]any{
		"number":        n,
		"title":         "Retry webhooks",
		"body":          "",
		"user":          map[string]any{"login": "pat"},
		"html_url":      fmt.Sprintf("https://github.com/%s/%s/pull/%d", owner, repo, n),
		"state":         "open",
		"merged":        false,
		"draft":         false,
		"head":          map[string]any{"sha": "abc123", "ref": "fix-retry", "repo": map[string]any{"full_name": owner + "/" + repo}},
		"base":          map[string]any{"sha": "def456", "ref": "main", "repo": map[string]any{"full_name": owner + "/" + repo}},
		"additions":     1,
		"deletions":     1,
		"changed_files": 1,
		"updated_at":    "2026-11-20T10:00:00Z",
	}
}

func prPath(s *brine.Step, key string) string {
	owner, repo, n := ref(s, key)
	return fmt.Sprintf("repos/%s/%s/pulls/%d", owner, repo, n)
}

// detail is the GraphQL answer for a pull request's detail, empty except
// for what each test sets.
type detail struct {
	repo map[string]any
	pr   map[string]any
}

func newDetail() *detail {
	pr := map[string]any{
		"id": "PR_0", "number": 88, "isDraft": false, "mergeable": "MERGEABLE", "mergeStateStatus": "CLEAN",
		"reviewDecision": nil, "maintainerCanModify": false, "autoMergeRequest": nil,
		"headRepository": map[string]any{"nameWithOwner": "acme/api"},
		"reviewRequests": map[string]any{"nodes": []any{}},
		"commits":        map[string]any{"nodes": []any{map[string]any{"commit": map[string]any{"statusCheckRollup": map[string]any{"contexts": map[string]any{"nodes": []any{}}}}}}},
		"reviews":        map[string]any{"nodes": []any{}},
		"reviewThreads":  map[string]any{"nodes": []any{}},
		"comments":       map[string]any{"nodes": []any{}},
	}
	repo := map[string]any{
		"mergeCommitAllowed": true, "squashMergeAllowed": true, "rebaseMergeAllowed": true, "autoMergeAllowed": false,
		"pullRequest": pr,
	}
	return &detail{repo: repo, pr: pr}
}

func (d *detail) contexts() map[string]any {
	c := d.pr["commits"].(map[string]any)["nodes"].([]any)[0].(map[string]any)["commit"].(map[string]any)
	return c["statusCheckRollup"].(map[string]any)["contexts"].(map[string]any)
}

func (d *detail) addContext(n map[string]any) {
	c := d.contexts()
	c["nodes"] = append(c["nodes"].([]any), n)
}

func (d *detail) addNode(field string, n map[string]any) {
	c := d.pr[field].(map[string]any)
	c["nodes"] = append(c["nodes"].([]any), n)
}

func (d *detail) serve(f *fakeGH) {
	f.answer("graphql", map[string]any{"data": map[string]any{"repository": d.repo}})
}

func on(v string) bool { return v == "on" || v == "true" }

func checkNamed(cs []model.Check, name string) (model.Check, bool) {
	for _, c := range cs {
		if c.Name == name {
			return c, true
		}
	}
	return model.Check{}, false
}

type detailResult struct {
	state  model.MergeState
	checks []model.Check
	conv   model.Conversation
	err    error
}

func readDetail(t *testing.T, s *brine.Step, f *fakeGH, key string) detailResult {
	owner, repo, n := ref(s, key)
	var r detailResult
	r.state, r.checks, r.conv, r.err = f.cli.Detail(ctx(t), owner, repo, n)
	return r
}

// PLAT-003: The searches Docket runs
func TestPLAT_003(t *testing.T) {
	var f *fakeGH
	brine.Scenario(t, specs.PLAT_003, "cfcd", brine.NewSteps().
		Given("a fake gh whose searches find nothing", func(s *brine.Step) {
			f = newFakeGH(t)
		}).
		When("the GitHub client lists the pull requests waiting on the viewer and then the viewer's own", func(s *brine.Step) {
			_, err := f.cli.Assigned(ctx(t))
			s.NoError(err)
			_, err = f.cli.Mine(ctx(t))
			s.NoError(err)
		}).
		Then("the searches it ran are {are}", func(s *brine.Step) {
			s.Equal(strings.Join(f.searches(), "; "), s.Str("are"))
		}))
}

// PLAT-004: A pull request found by both searches
func TestPLAT_004(t *testing.T) {
	f := newFakeGH(t)
	var requested, assigned []map[string]any
	var prs []model.PR
	var err error
	why := func(s *brine.Step) {
		p, ok := byKey(prs, s.Str("text"))
		s.Assert(ok, "the inbox has "+s.Str("text"))
		s.Equal(strings.Join(p.Why, "; "), s.Str("text2"))
	}
	brine.Scenario(t, specs.PLAT_004, "198a", brine.NewSteps().
		Given("a fake gh whose review-requested search finds {finds} and {text}", func(s *brine.Step) {
			requested = []map[string]any{searchItem(s, s.Str("finds"), "one", "sam"), searchItem(s, s.Str("text"), "two", "sam")}
		}).
		And("whose assigned search finds {finds} and {text}", func(s *brine.Step) {
			assigned = []map[string]any{searchItem(s, s.Str("finds"), "two", "sam"), searchItem(s, s.Str("text"), "three", "sam")}
		}).
		When("the GitHub client lists the pull requests waiting on the viewer", func(s *brine.Step) {
			f.answer("review-requested:@me", searchResult(requested...))
			f.answer("assignee:@me", searchResult(assigned...))
			prs, err = f.cli.Assigned(ctx(t))
		}).
		Then("the pull requests are {are}", func(s *brine.Step) {
			s.NoError(err)
			s.Equal(keys(prs), s.Str("are"))
		}).
		And("the why of {text} is {text2}", why).
		And("the why of {text} is {text2}", why).
		And("the why of {text} is {text2}", why))
}

// PLAT-005: The viewer's own pull requests are marked as theirs
func TestPLAT_005(t *testing.T) {
	f := newFakeGH(t)
	var prs []model.PR
	var err error
	brine.Scenario(t, specs.PLAT_005, "c247", brine.NewSteps().
		Given("a fake gh whose author search finds number {titled} titled {titled2} by {text} with repository URL {url}", func(s *brine.Step) {
			n := s.Int("titled")
			repoURL := s.Str("url")
			item := map[string]any{
				"number":         n,
				"title":          s.Str("titled2"),
				"user":           map[string]any{"login": s.Str("text")},
				"repository_url": repoURL,
				"html_url":       strings.Replace(repoURL, "api.github.com/repos", "github.com", 1) + fmt.Sprintf("/pull/%d", n),
				"pull_request":   map[string]any{"url": repoURL + fmt.Sprintf("/pulls/%d", n)},
				"draft":          false,
				"state":          "open",
				"updated_at":     "2026-11-20T10:00:00Z",
			}
			f.answer("author:@me", searchResult(item))
		}).
		When("the GitHub client lists the viewer's own pull requests", func(s *brine.Step) {
			prs, err = f.cli.Mine(ctx(t))
		}).
		Then("the pull requests are {are}", func(s *brine.Step) {
			s.NoError(err)
			s.Equal(keys(prs), s.Str("are"))
		}).
		And("the first one has title {title}, author {author} and why {why}", func(s *brine.Step) {
			s.Assert(len(prs) > 0, "at least one pull request")
			if len(prs) == 0 {
				return
			}
			s.Equal(prs[0].Title, s.Str("title"))
			s.Equal(prs[0].Author, s.Str("author"))
			s.Equal(strings.Join(prs[0].Why, "; "), s.Str("why"))
		}))
}

// PLAT-006: gh cannot be used
func TestPLAT_006(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_006, "0599", func(row *brine.RowSpec) *brine.Steps {
		var cli gh.CLI
		var err error
		return brine.NewSteps().
			Given("{gh}", func(s *brine.Step) {
				g := s.Str("gh")
				const fails = "a fake gh that fails and prints: "
				switch {
				case g == "a gh program name that is not on PATH":
					cli = gh.CLI{Bin: "docket-spec-no-such-gh-program"}
				case strings.HasPrefix(g, fails):
					f := newFakeGH(t)
					f.on(ghRule{Match: "", Stderr: strings.TrimPrefix(g, fails) + "\n", Code: 1})
					cli = f.cli
				default:
					s.Assert(false, "a known gh setup: "+g)
				}
			}).
			When("the GitHub client asks for the signed-in login", func(s *brine.Step) {
				_, err = cli.Viewer(ctx(t))
			}).
			Then("the error is {text}", func(s *brine.Step) {
				s.Assert(err != nil, "an error")
				if err != nil {
					s.Equal(err.Error(), s.Str("text"))
				}
			})
	})
}

// PLAT-007: Another failure names the endpoint and what gh printed
func TestPLAT_007(t *testing.T) {
	f := newFakeGH(t)
	var err error
	brine.Scenario(t, specs.PLAT_007, "1576", brine.NewSteps().
		Given("a fake gh that fails reading {reading} and prints {prints}", func(s *brine.Step) {
			f.on(ghRule{Match: s.Str("reading"), Stderr: s.Str("prints") + "\n", Code: 1})
		}).
		When("the GitHub client reads pull request {request}", func(s *brine.Step) {
			owner, repo, n := ref(s, s.Str("request"))
			_, err = f.cli.PR(ctx(t), owner, repo, n)
		}).
		Then("the error is {text}", func(s *brine.Step) {
			s.Assert(err != nil, "an error")
			if err != nil {
				s.Equal(err.Error(), s.Str("text"))
			}
		}))
}

// PLAT-008: The state of a pull request
func TestPLAT_008(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_008, "d852", func(row *brine.RowSpec) *brine.Steps {
		f := newFakeGH(t)
		var pr model.PR
		var err error
		return brine.NewSteps().
			Given("a fake gh that answers pull request {request} with state {state} and merged {merged}", func(s *brine.Step) {
				p := restPR(s, s.Str("request"))
				p["state"] = s.Str("state")
				p["merged"] = s.Str("merged") == "true"
				f.answer(prPath(s, s.Str("request")), p)
			}).
			When("the GitHub client reads pull request {request}", func(s *brine.Step) {
				owner, repo, n := ref(s, s.Str("request"))
				pr, err = f.cli.PR(ctx(t), owner, repo, n)
			}).
			Then("its state is {result}", func(s *brine.Step) {
				s.NoError(err)
				s.Equal(pr.State, s.Str("result"))
			})
	})
}

// PLAT-009: Commits, branches and size
func TestPLAT_009(t *testing.T) {
	f := newFakeGH(t)
	var pr model.PR
	var err error
	brine.Scenario(t, specs.PLAT_009, "9abc", brine.NewSteps().
		Given("a fake gh that answers pull request {request} with head {head} on {text}, base {base} on {text2}, {additions} additions, {deletions} deletions and {changed} changed files", func(s *brine.Step) {
			p := restPR(s, s.Str("request"))
			p["head"].(map[string]any)["sha"] = s.Str("head")
			p["head"].(map[string]any)["ref"] = s.Str("text")
			p["base"].(map[string]any)["sha"] = s.Str("base")
			p["base"].(map[string]any)["ref"] = s.Str("text2")
			p["additions"] = s.Int("additions")
			p["deletions"] = s.Int("deletions")
			p["changed_files"] = s.Int("changed")
			f.answer(prPath(s, s.Str("request")), p)
		}).
		When("the GitHub client reads pull request {request}", func(s *brine.Step) {
			owner, repo, n := ref(s, s.Str("request"))
			pr, err = f.cli.PR(ctx(t), owner, repo, n)
		}).
		Then("its head is {text} on {text2} and its base is {text3} on {text4}", func(s *brine.Step) {
			s.NoError(err)
			s.Equal(pr.HeadSHA, s.Str("text"))
			s.Equal(pr.HeadRef, s.Str("text2"))
			s.Equal(pr.BaseSHA, s.Str("text3"))
			s.Equal(pr.BaseRef, s.Str("text4"))
		}).
		And("it has {additions} additions, {deletions} deletions and {files} files", func(s *brine.Step) {
			s.Equal(pr.Additions, s.Int("additions"))
			s.Equal(pr.Deletions, s.Int("deletions"))
			s.Equal(pr.Files, s.Int("files"))
		}))
}

// PLAT-010: Merge state from the detail query
func TestPLAT_010(t *testing.T) {
	f := newFakeGH(t)
	d := newDetail()
	var r detailResult
	brine.Scenario(t, specs.PLAT_010, "b04a", brine.NewSteps().
		Given("a fake gh whose detail answer has merge commits {commits}, squash {squash}, rebase {rebase} and auto-merge allowed {allowed}", func(s *brine.Step) {
			d.repo["mergeCommitAllowed"] = on(s.Str("commits"))
			d.repo["squashMergeAllowed"] = on(s.Str("squash"))
			d.repo["rebaseMergeAllowed"] = on(s.Str("rebase"))
			d.repo["autoMergeAllowed"] = on(s.Str("allowed"))
		}).
		And("the pull request has id {id}, mergeable {mergeable}, merge state {state} and review decision {decision}", func(s *brine.Step) {
			d.pr["id"] = s.Str("id")
			d.pr["mergeable"] = s.Str("mergeable")
			d.pr["mergeStateStatus"] = s.Str("state")
			d.pr["reviewDecision"] = s.Str("decision")
		}).
		And("auto-merge is on with method {method}, the head repository is {text} and maintainers can modify it {text2}", func(s *brine.Step) {
			d.pr["autoMergeRequest"] = map[string]any{"mergeMethod": s.Str("method")}
			d.pr["headRepository"] = map[string]any{"nameWithOwner": s.Str("text")}
			d.pr["maintainerCanModify"] = s.Str("text2") == "true"
		}).
		And("review is requested from user {user} and team {team}", func(s *brine.Step) {
			d.addNode("reviewRequests", map[string]any{"requestedReviewer": map[string]any{"login": s.Str("user")}})
			d.addNode("reviewRequests", map[string]any{"requestedReviewer": map[string]any{"slug": s.Str("team")}})
		}).
		When("the GitHub client reads the detail of {text}", func(s *brine.Step) {
			d.serve(f)
			r = readDetail(t, s, f, s.Str("text"))
		}).
		Then("the merge methods are {are}", func(s *brine.Step) {
			s.NoError(r.err)
			s.Equal(strings.Join(r.state.Methods, "; "), s.Str("are"))
		}).
		And("the node id is {text}, mergeable is {text2} and the merge state is {text3}", func(s *brine.Step) {
			s.Equal(r.state.NodeID, s.Str("text"))
			s.Equal(r.state.Mergeable, s.Str("text2"))
			s.Equal(r.state.MergeStateStatus, s.Str("text3"))
		}).
		And("the review decision is {text} and auto-merge is {text2}", func(s *brine.Step) {
			s.Equal(r.state.ReviewDecision, s.Str("text"))
			s.Equal(r.state.AutoMerge, s.Str("text2"))
		}).
		And("the head repository is {text} and maintainers can modify it is {text2}", func(s *brine.Step) {
			s.Equal(r.state.HeadRepo, s.Str("text"))
			s.Equal(fmt.Sprint(r.state.MaintainerCanModify), s.Str("text2"))
		}).
		And("the requested reviewers are {are}", func(s *brine.Step) {
			s.Equal(strings.Join(r.state.RequestedReviewers, "; "), s.Str("are"))
		}))
}

// PLAT-011: A detail answer without a pull request
func TestPLAT_011(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_011, "8331", func(row *brine.RowSpec) *brine.Steps {
		f := newFakeGH(t)
		var r detailResult
		return brine.NewSteps().
			Given("a fake gh whose detail answer is {answer}", func(s *brine.Step) {
				a := s.Str("answer")
				const errs = "errors: "
				switch {
				case a == "a repository whose pull request is null":
					d := newDetail()
					d.repo["pullRequest"] = nil
					d.serve(f)
				case strings.HasPrefix(a, errs):
					// gh api graphql prints the response and fails with each
					// error message on stderr, the way the real gh does.
					msgs := strings.Split(strings.TrimPrefix(a, errs), ", and: ")
					var nodes []map[string]any
					for _, m := range msgs {
						nodes = append(nodes, map[string]any{"message": m})
					}
					raw, _ := json.Marshal(map[string]any{"data": map[string]any{"repository": nil}, "errors": nodes})
					f.on(ghRule{Match: "graphql", Stdout: string(raw), Stderr: "gh: " + strings.Join(msgs, "\n") + "\n", Code: 1})
				default:
					s.Assert(false, "a known detail answer: "+a)
				}
			}).
			When("the GitHub client reads the detail of {text}", func(s *brine.Step) {
				r = readDetail(t, s, f, s.Str("text"))
			}).
			Then("the error is {error}", func(s *brine.Step) {
				s.Assert(r.err != nil, "an error")
				if r.err != nil {
					s.Equal(r.err.Error(), s.Str("error"))
				}
			})
	})
}

// PLAT-012: A failed Actions check run
func TestPLAT_012(t *testing.T) {
	f := newFakeGH(t)
	d := newDetail()
	var r detailResult
	var c model.Check
	brine.Scenario(t, specs.PLAT_012, "b711", brine.NewSteps().
		Given("a fake gh whose detail answer has a check run {run}, status {status}, conclusion {conclusion}, required {required}, job id {n}, in workflow {workflow} run {n2}", func(s *brine.Step) {
			job, run := s.Int("n"), s.Int("n2")
			d.addContext(map[string]any{
				"__typename": "CheckRun", "id": "CR_1", "name": s.Str("run"),
				"status": s.Str("status"), "conclusion": s.Str("conclusion"),
				"detailsUrl": fmt.Sprintf("https://github.com/acme/api/actions/runs/%d/job/%d", run, job),
				"startedAt":  "2026-11-20T10:00:00Z", "completedAt": "2026-11-20T10:03:00Z",
				"databaseId": job, "isRequired": s.Str("required") == "true",
				"checkSuite": map[string]any{"workflowRun": map[string]any{"databaseId": run, "workflow": map[string]any{"name": s.Str("workflow")}}},
			})
		}).
		When("the GitHub client reads the detail of {text}", func(s *brine.Step) {
			d.serve(f)
			r = readDetail(t, s, f, s.Str("text"))
		}).
		Then("the check {check} has status {status} and conclusion {conclusion}", func(s *brine.Step) {
			s.NoError(r.err)
			var ok bool
			c, ok = checkNamed(r.checks, s.Str("check"))
			s.Assert(ok, "a check named "+s.Str("check"))
			s.Equal(c.Status, s.Str("status"))
			s.Equal(c.Conclusion, s.Str("conclusion"))
		}).
		And("it is required {required}, has run id {n}, job id {n2} and workflow {workflow}", func(s *brine.Step) {
			s.Equal(fmt.Sprint(c.Required), s.Str("required"))
			s.Equal(c.RunID, int64(s.Int("n")))
			s.Equal(c.JobID, int64(s.Int("n2")))
			s.Equal(c.Workflow, s.Str("workflow"))
		}).
		And("it counts as failed {failed}", func(s *brine.Step) {
			s.Equal(fmt.Sprint(c.Failed()), s.Str("failed"))
		}))
}

// PLAT-013: Commit statuses as checks
func TestPLAT_013(t *testing.T) {
	brine.ScenarioRows(t, specs.PLAT_013, "0a81", func(row *brine.RowSpec) *brine.Steps {
		f := newFakeGH(t)
		d := newDetail()
		var r detailResult
		var c model.Check
		return brine.NewSteps().
			Given("a fake gh whose detail answer has a commit status {status} in state {state} with target URL {url}", func(s *brine.Step) {
				d.addContext(map[string]any{
					"__typename": "StatusContext", "id": "SC_1", "context": s.Str("status"),
					"state": s.Str("state"), "targetUrl": s.Str("url"),
					"createdAt": "2026-11-20T10:01:00Z", "isRequired": false,
				})
			}).
			When("the GitHub client reads the detail of {text}", func(s *brine.Step) {
				d.serve(f)
				r = readDetail(t, s, f, s.Str("text"))
			}).
			Then("the check {check} has status {status} and conclusion {conclusion}", func(s *brine.Step) {
				s.NoError(r.err)
				var ok bool
				c, ok = checkNamed(r.checks, s.Str("check"))
				s.Assert(ok, "a check named "+s.Str("check"))
				s.Equal(c.Status, s.Str("status"))
				s.Equal(c.Conclusion, s.Str("conclusion"))
			}).
			And("its URL is {text}", func(s *brine.Step) {
				s.Equal(c.URL, s.Str("text"))
			})
	})
}

// PLAT-014: Reviews, a line thread and a comment
func TestPLAT_014(t *testing.T) {
	f := newFakeGH(t)
	d := newDetail()
	var thread map[string]any
	var r detailResult
	var th model.Thread
	brine.Scenario(t, specs.PLAT_014, "3ca3", brine.NewSteps().
		Given("a fake gh whose detail answer has a review by {text} in state {state} saying {saying}", func(s *brine.Step) {
			d.addNode("reviews", map[string]any{
				"id": "R_1", "author": map[string]any{"login": s.Str("text")}, "state": s.Str("state"),
				"body": s.Str("saying"), "url": "https://github.com/acme/api/pull/88#pullrequestreview-1",
				"submittedAt": "2026-11-20T11:00:00Z",
			})
		}).
		And("a thread {thread} on {text} line {n}, resolved {resolved}, outdated {outdated}", func(s *brine.Step) {
			thread = map[string]any{
				"id": s.Str("thread"), "path": s.Str("text"), "line": s.Int("n"),
				"isResolved": s.Str("resolved") == "true", "isOutdated": s.Str("outdated") == "true",
				"comments": map[string]any{"nodes": []any{}},
			}
			d.addNode("reviewThreads", thread)
		}).
		And("the thread's first comment by {text} says {says} on diff hunk {hunk}", func(s *brine.Step) {
			cs := thread["comments"].(map[string]any)
			cs["nodes"] = append(cs["nodes"].([]any), map[string]any{
				"id": "C_1", "author": map[string]any{"login": s.Str("text")}, "body": s.Str("says"),
				"url": "https://github.com/acme/api/pull/88#discussion_r1", "createdAt": "2026-11-20T11:00:00Z",
				"diffHunk": s.Str("hunk"),
			})
		}).
		And("the thread's second comment has no author and says {says}", func(s *brine.Step) {
			cs := thread["comments"].(map[string]any)
			cs["nodes"] = append(cs["nodes"].([]any), map[string]any{
				"id": "C_2", "author": nil, "body": s.Str("says"), "url": "",
				"createdAt": "2026-11-20T11:05:00Z", "diffHunk": "",
			})
		}).
		And("a comment by {text} saying {saying}", func(s *brine.Step) {
			d.addNode("comments", map[string]any{
				"id": "IC_1", "author": map[string]any{"login": s.Str("text")}, "body": s.Str("saying"),
				"url": "https://github.com/acme/api/pull/88#issuecomment-1", "createdAt": "2026-11-20T10:30:00Z",
			})
		}).
		When("the GitHub client reads the detail of {text}", func(s *brine.Step) {
			d.serve(f)
			r = readDetail(t, s, f, s.Str("text"))
		}).
		Then("the reviews are {are}", func(s *brine.Step) {
			s.NoError(r.err)
			var out []string
			for _, rv := range r.conv.Reviews {
				out = append(out, rv.Author+" "+rv.State+" "+rv.Body)
			}
			s.Equal(strings.Join(out, "; "), s.Str("are"))
		}).
		And("the thread {thread} is on {text} line {n}, resolved {resolved}, outdated {outdated}, with diff hunk {hunk}", func(s *brine.Step) {
			var ok bool
			for _, x := range r.conv.Threads {
				if x.ID == s.Str("thread") {
					th, ok = x, true
				}
			}
			s.Assert(ok, "a thread "+s.Str("thread"))
			s.Equal(th.Path, s.Str("text"))
			s.Equal(th.Line, s.Int("n"))
			s.Equal(fmt.Sprint(th.Resolved), s.Str("resolved"))
			s.Equal(fmt.Sprint(th.Outdated), s.Str("outdated"))
			s.Equal(th.DiffHunk, s.Str("hunk"))
		}).
		And("the thread's comment authors are {are}", func(s *brine.Step) {
			var out []string
			for _, c := range th.Comments {
				out = append(out, c.Author)
			}
			s.Equal(strings.Join(out, "; "), s.Str("are"))
		}).
		And("the comments are {are}", func(s *brine.Step) {
			var out []string
			for _, c := range r.conv.Comments {
				out = append(out, c.Author+" "+c.Body)
			}
			s.Equal(strings.Join(out, "; "), s.Str("are"))
		}))
}

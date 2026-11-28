package loginenv_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/loginenv"
	"github.com/devenjarvis/docket/specs"
)

func entries(path string) []string {
	if path == "" {
		return nil
	}
	return strings.Split(path, ":")
}

// PLAT-035: Merging PATH
func TestPLAT_035(t *testing.T) {
	var current string
	var agentPath, loginPath []string
	var merged string
	var added []string
	brine.Scenario(t, specs.PLAT_035, "14bc", brine.NewSteps().
		Given("the current PATH {path}", func(s *brine.Step) { current = s.Str("path") }).
		And("the agent path {path}", func(s *brine.Step) { agentPath = entries(s.Str("path")) }).
		And("the login shell PATH {path}", func(s *brine.Step) { loginPath = entries(s.Str("path")) }).
		When("the PATH is merged", func(s *brine.Step) {
			merged, added = loginenv.MergePath(current, agentPath, loginPath)
		}).
		Then("the PATH is {text}", func(s *brine.Step) {
			s.Equal(merged, s.Str("text"))
		}).
		And("the added entries are {are}", func(s *brine.Step) {
			s.Equal(strings.Join(added, "; "), s.Str("are"))
		}))
}

// fakeEnv is the process environment Prepare sees: the real one, with the
// example's variables set or unset.
type fakeEnv struct {
	mu   sync.Mutex
	vars map[string]string
}

func newFakeEnv() *fakeEnv {
	e := &fakeEnv{vars: map[string]string{}}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			e.vars[k] = v
		}
	}
	return e
}

func (e *fakeEnv) lookup(k string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	v, ok := e.vars[k]
	return v, ok
}

func (e *fakeEnv) set(k, v string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.vars[k] = v
	return nil
}

// PLAT-036: A login shell fills in what is missing and leaves what is set
func TestPLAT_036(t *testing.T) {
	var shell string
	env := newFakeEnv()
	var report loginenv.Report
	var err error
	brine.Scenario(t, specs.PLAT_036, "0cae", brine.NewSteps().
		Given("a login shell whose PATH starts with {text} and which sets {sets} to {text2} and {text3} to {text4}", func(s *brine.Step) {
			// A stand-in login shell: it sets the example's variables, then
			// runs what it was asked to as /bin/sh would, without the
			// interactive and login flags /bin/sh may not take.
			shell = filepath.Join(t.TempDir(), "loginsh")
			script := fmt.Sprintf(`#!/bin/sh
PATH=%q:"$PATH"
%s=%q
%s=%q
export PATH %s %s
while [ $# -gt 0 ]; do
  case "$1" in
    -i|-l|-il|-li|--login) shift ;;
    *) break ;;
  esac
done
exec /bin/sh "$@"
`, s.Str("text"), s.Str("sets"), s.Str("text2"), s.Str("text3"), s.Str("text4"), s.Str("sets"), s.Str("text3"))
			s.NoError(os.WriteFile(shell, []byte(script), 0o755))
		}).
		And("Docket started with {text} set to {text2} and {text3} unset", func(s *brine.Step) {
			env.vars[s.Str("text")] = s.Str("text2")
			delete(env.vars, s.Str("text3"))
		}).
		When("the environment is prepared with that shell", func(s *brine.Step) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			report, err = loginenv.Options{
				GOOS:      "linux",
				Shell:     shell,
				Timeout:   10 * time.Second,
				AgentPath: []string{},
				LookupEnv: env.lookup,
				Setenv:    env.set,
			}.Prepare(ctx)
			s.NoError(err)
		}).
		Then("{text} is {text2} and {text3} is {text4}", func(s *brine.Step) {
			v1, _ := env.lookup(s.Str("text"))
			v2, _ := env.lookup(s.Str("text3"))
			s.Equal(v1, s.Str("text2"))
			s.Equal(v2, s.Str("text4"))
		}).
		And("the report's filled variables are {are}", func(s *brine.Step) {
			s.Equal(strings.Join(report.Filled, "; "), s.Str("are"))
		}).
		And("the PATH starts with {text}", func(s *brine.Step) {
			p, _ := env.lookup("PATH")
			s.Assert(strings.HasPrefix(p, s.Str("text")+":") || p == s.Str("text"), fmt.Sprintf("PATH %q starts with %q", p, s.Str("text")))
		}))
}

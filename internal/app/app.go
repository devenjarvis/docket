// Package app wires Docket together: the same engine and server whether the
// front is the desktop window or a browser tab.
package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/gh"
	"github.com/devenjarvis/docket/internal/index"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/review"
	"github.com/devenjarvis/docket/internal/server"
)

type Options struct {
	// Demo uses the sample pull requests and the scripted agent, in a home
	// directory of its own.
	Demo bool
	Log  io.Writer
}

// App is a running Docket.
type App struct {
	Server *server.Server
	Engine *review.Engine
	Home   string

	// temp is set when Home is a directory this run made for the demo.
	temp bool
}

// Close waits, for at most ten seconds, for the engine and the server's
// background syncs to stop, then removes the demo's throwaway home. Call it
// after the context given to Start has ended.
func (a *App) Close() {
	done := make(chan struct{})
	go func() {
		a.Server.Wait()
		a.Engine.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
	if a.temp {
		_ = os.RemoveAll(a.Home)
	}
}

// Start builds the engine and server and begins watching for pull requests.
// It runs until ctx ends.
func Start(ctx context.Context, opts Options) (*App, error) {
	logw := opts.Log
	if logw == nil {
		logw = os.Stderr
	}
	logf := func(format string, args ...any) { fmt.Fprintf(logw, "docket: "+format+"\n", args...) }

	home, err := config.Home()
	if err != nil {
		return nil, err
	}
	var ghc gh.Client = gh.CLI{}
	var prep repo.Preparer = repo.Git{Home: home}
	temp := false
	if opts.Demo {
		if os.Getenv("DOCKET_HOME") == "" {
			// A fresh directory of the demo's own each run: a fixed name in
			// a shared temp directory could be someone else's.
			if home, err = os.MkdirTemp("", "docket-demo-"); err != nil {
				return nil, err
			}
			temp = true
			// config reads DOCKET_HOME, so settings changed in a demo run stay
			// in the demo's directory.
			_ = os.Setenv("DOCKET_HOME", home)
		}
		ghc, prep = demo.GitHub{Home: home}, demo.Checkout{Home: home}
	}
	eng := review.New(home, ghc, prep)
	if in, ok := ghc.(gh.Inbox); ok {
		eng.Inbox = in
	}
	if br, ok := prep.(repo.Brancher); ok {
		eng.Branches = br
	}
	eng.RepoOff = func(repo string) bool {
		c, _ := config.Read()
		return c.RepoOff(repo)
	}
	eng.Notifies = func(kind string) bool {
		c, _ := config.Read()
		return c.Notifies(kind)
	}
	eng.Logf = logf
	if !opts.Demo {
		// The indexers are found on PATH the way the agent is: loginenv
		// has already put the login shell's PATH and the configured agent
		// folders on it. The demo's sample repositories are not indexed.
		eng.Indexer = &index.Indexer{Dir: filepath.Join(home, "scip"), Logf: logf}
	}
	srv := server.New(eng, home)
	if opts.Demo {
		self, err := os.Executable()
		if err != nil {
			return nil, err
		}
		srv.Demo, srv.DemoAgent = true, fmt.Sprintf("%q fake-agent", self)
	}
	eng.Agent = srv.AgentCommand
	eng.RunCode = func(repo string) bool {
		c, _ := config.Read()
		return c.RunsIn(repo)
	}
	eng.Instructions = func() string {
		c, _ := config.Read()
		return c.Instructions
	}
	eng.Voice = config.Voice
	// Every setting above is read fresh with its error dropped, which is safe
	// only because config.Read falls back to the last settings that parsed.
	// So refuse to start on a config.json that never parsed: its defaults
	// would turn run-code and switched-off repositories back on.
	c, err := config.Read()
	if err != nil {
		return nil, err
	}
	srv.StartedPoll, srv.StartedWorkers = c.Poll(), c.Workers()
	eng.Start(ctx, c.Workers(), time.Duration(c.Poll())*time.Second)
	return &App{Server: srv, Engine: eng, Home: home, temp: temp}, nil
}

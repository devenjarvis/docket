// Docket: pull request review built around the reviewer's attention.
//
//	docket             open the desktop app (or serve, in a build without it)
//	docket serve       serve the UI on a local port for a browser
//	docket demo        the same, with sample pull requests and a scripted agent
//	docket sides       run one command on a pull request's base and head and
//	                   record what each printed (the reading agent runs this)
//	docket version
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/devenjarvis/docket/internal/app"
	"github.com/devenjarvis/docket/internal/config"
	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/desktop"
	"github.com/devenjarvis/docket/internal/loginenv"
	"github.com/devenjarvis/docket/internal/server"
	"github.com/devenjarvis/docket/internal/sides"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "docket:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd := ""
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "version":
		fmt.Println("docket", version)
		return nil
	case "fake-agent":
		// The scripted agent the demo runs; it speaks ACP on stdio.
		return demo.ServeAgent(os.Stdin, os.Stdout)
	case "sides":
		return recordSides(ctx, args, os.Stdout)
	case "serve", "demo":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		addr := fs.String("addr", "127.0.0.1:4127", "address to listen on")
		demoFlag := fs.Bool("demo", cmd == "demo", "use sample pull requests and a scripted agent")
		if err := fs.Parse(args); err != nil {
			return err
		}
		_, _ = loginenv.ApplyAgentPath()
		return serve(ctx, *addr, *demoFlag)
	case "":
		fs := flag.NewFlagSet("docket", flag.ContinueOnError)
		demoFlag := fs.Bool("demo", false, "use sample pull requests and a scripted agent")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if !desktop.Available() {
			fmt.Fprintln(os.Stderr, "docket: this build has no desktop window (build with -tags desktop); serving in the browser instead")
			return serve(ctx, "127.0.0.1:4127", *demoFlag)
		}
		logw, closeLog := appLog(*demoFlag)
		defer closeLog()
		return desktop.Run(ctx, desktop.Options{Demo: *demoFlag, Log: logw})
	default:
		return fmt.Errorf("unknown command %q: try docket, docket serve or docket demo", cmd)
	}
}

// recordSides is "docket sides": it runs the command after "--" in the base
// and in the head checkout, saves the recording under the out directory and
// prints what it recorded. A recording that cannot be a figure yet (both
// sides the same, a line it cannot read) is saved and said so on w, with no
// error: only a run that was refused or could not finish is one.
func recordSides(ctx context.Context, args []string, w io.Writer) error {
	fs := flag.NewFlagSet("sides", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: docket sides --base DIR --head DIR --out DIR --name NAME --as text|table|timeline [--unit ms] [--timeout 2m] -- COMMAND ARGS...")
		fs.PrintDefaults()
	}
	var o sides.Options
	fs.StringVar(&o.Base, "base", "", "the base checkout")
	fs.StringVar(&o.Head, "head", "", "the head checkout")
	fs.StringVar(&o.Out, "out", "", "the review's out directory; the recording is saved under it as sides/NAME.json")
	fs.StringVar(&o.Name, "name", "", "the recording's name: lowercase letters, digits and hyphens")
	fs.StringVar(&o.Form, "as", "", "how the output is read: text, table or timeline")
	fs.StringVar(&o.Unit, "unit", "", "the unit of a timeline's times (default s)")
	fs.DurationVar(&o.Timeout, "timeout", 0, "how long each side may run (default 2m)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	o.Command = fs.Args()
	r, err := sides.Run(ctx, o)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, sides.Report(r))
	return err
}

func serve(ctx context.Context, addr string, demoMode bool) error {
	logw, closeLog := appLog(demoMode)
	defer closeLog()
	a, err := app.Start(ctx, app.Options{Demo: demoMode, Log: logw})
	if err != nil {
		return err
	}
	defer a.Close()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok && !tcp.IP.IsLoopback() {
		// Docket has no sign-in: whoever reaches the port can merge, post
		// reviews and set the agent command it runs.
		fmt.Fprintf(os.Stderr, "docket: WARNING: %s is not a loopback address. Docket has no sign-in, so anyone who can reach this port can act as you.\n", ln.Addr())
	}
	fmt.Fprintf(os.Stderr, "docket: open http://%s  (data in %s)\n", ln.Addr(), a.Home)
	srv := &http.Server{
		Handler: server.LocalOnly(a.Server.Handler()),
		// No WriteTimeout: /api/events streams for as long as the page is open.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		// Let a merge or a review that is being posted finish; the event
		// streams never end on their own, so Close cuts what is left.
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil {
			_ = srv.Close()
		}
	}()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped
	return nil
}

// appLog is where Docket's log lines go: stderr and ~/.docket/docket.log, or
// stderr alone for the demo, whose home is thrown away.
func appLog(demoMode bool) (io.Writer, func()) {
	if demoMode {
		return os.Stderr, func() {}
	}
	return config.OpenLog()
}

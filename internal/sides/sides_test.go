package sides

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func dirs(t *testing.T) Options {
	t.Helper()
	root := t.TempDir()
	o := Options{Base: filepath.Join(root, "base"), Head: filepath.Join(root, "head"), Out: filepath.Join(root, "out")}
	for _, d := range []string{o.Base, o.Head} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return o
}

func TestCommandLineQuotesWhatAShellWouldSplit(t *testing.T) {
	for want, argv := range map[string][]string{
		"curl -s localhost/users/9":               {"curl", "-s", "localhost/users/9"},
		`sh -c 'echo side=$DOCKET_SIDE; pwd'`:     {"sh", "-c", "echo side=$DOCKET_SIDE; pwd"},
		`echo '' 'it'\''s' /r/scratch/probe.ts`:   {"echo", "", "it's", "/r/scratch/probe.ts"},
		"node --max-old-space-size=64 a.js k=v,w": {"node", "--max-old-space-size=64", "a.js", "k=v,w"},
	} {
		if got := commandLine(argv); got != want {
			t.Errorf("commandLine(%q) = %s, want %s", argv, got, want)
		}
	}
}

func TestASideThatRunsTooLongIsAnErrorNamingIt(t *testing.T) {
	o := dirs(t)
	o.Name, o.Form, o.Timeout = "slow", Text, 200*time.Millisecond
	o.Command = []string{"sh", "-c", `if [ "$DOCKET_SIDE" = head ]; then sleep 5; fi`}
	_, err := Run(context.Background(), o)
	if err == nil || !strings.Contains(err.Error(), "the head side did not finish in 200ms") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(o.Out, "sides", "slow.json")); err == nil {
		t.Error("a run that did not finish was saved")
	}
}

func TestACommandThatCannotStartIsAnError(t *testing.T) {
	o := dirs(t)
	o.Name, o.Form, o.Command = "p", Text, []string{"docket-no-such-program"}
	if _, err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "could not run docket-no-such-program on the base side") {
		t.Fatalf("err = %v", err)
	}
	o.Base = filepath.Join(o.Base, "gone")
	o.Command = []string{"true"}
	if _, err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "the base checkout") {
		t.Fatalf("err = %v", err)
	}
}

func TestOutputIsCutAt64KiBAndSaysSo(t *testing.T) {
	o := dirs(t)
	o.Name, o.Form = "big", Text
	o.Command = []string{"sh", "-c", `i=0; while [ $i -lt 3000 ]; do echo "$DOCKET_SIDE 0123456789012345678901234567890123456789"; i=$((i+1)); done; echo err >&2`}
	r, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(r.Base.Output); n < maxOutput || n > maxOutput+200 {
		t.Errorf("kept %d bytes", n)
	}
	if !strings.Contains(r.Base.Output, "[output cut at 64 KiB: ") || !strings.HasSuffix(r.Base.Output, "were not kept]\n") {
		t.Errorf("the cut is not noted: %q", r.Base.Output[len(r.Base.Output)-120:])
	}
}

func TestStandardErrorIsPartOfWhatASidePrinted(t *testing.T) {
	o := dirs(t)
	o.Name, o.Form = "both", Text
	o.Command = []string{"sh", "-c", "echo out; echo err >&2; exit 3"}
	r, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if r.Head.Output != "out\nerr\n" || r.Head.Exit != 3 {
		t.Errorf("head = %+v", r.Head)
	}
}

func TestLoadRefusesANameThatIsNotARecordingsName(t *testing.T) {
	out := t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "x.json"), []byte(`{"form":"text"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(filepath.Join(out, "sides"), "../x"); err == nil {
		t.Error("loaded a recording from outside sides/")
	}
	if _, err := Load(out, "nope"); !os.IsNotExist(unwrapAll(err)) {
		t.Errorf("a missing recording: %v", err)
	}
}

func unwrapAll(err error) error {
	for {
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return err
		}
		err = u.Unwrap()
	}
}

func TestATimelineReadsWaitsDecimalsAndUnits(t *testing.T) {
	r := &Recording{Name: "t", Form: Timeline, Unit: "ms",
		Base: Side{Output: "@0..1.5 w: POST\n"},
		Head: Side{Output: "\n@0..1.5 w: POST\r\n@1.5..2 w: ~\n@2.25 api: done: ok\n\n"}}
	ba, problems := Figure(r)
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	if ba.Unit != "ms" || ba.Max != 2.25 || len(ba.After.Lanes) != 2 || len(ba.Before.Lanes) != 2 {
		t.Fatalf("figure = %+v", ba)
	}
	w := ba.After.Lanes[0]
	if len(w.Spans) != 2 || w.Spans[1].Kind != "wait" || w.Spans[1].Label != "" || w.Spans[0].To != 1.5 {
		t.Errorf("lane w = %+v", w)
	}
	if m := ba.After.Lanes[1].Marks; len(m) != 1 || m[0].At != 2.25 || m[0].Label != "done: ok" {
		t.Errorf("lane api = %+v", ba.After.Lanes[1])
	}
	r.Unit = ""
	if ba, _ := Figure(r); ba == nil || ba.Unit != "s" {
		t.Errorf("the unit defaults to s: %+v", ba)
	}
}

func TestATableWhoseRowsAreTheSameShowsNoChange(t *testing.T) {
	r := &Recording{Name: "t", Form: Table, Base: Side{Output: "a: 1\nb: 2\n"}, Head: Side{Output: "b:2\n\na:   1\n"}}
	if ba, problems := Figure(r); ba != nil || len(problems) != 1 || !strings.Contains(problems[0], "printed the same thing") {
		t.Errorf("figure %+v, problems %q", ba, problems)
	}
	r.Head.Output = "a: 1\na: 2\n"
	if _, problems := Figure(r); len(problems) != 1 || !strings.Contains(problems[0], `head line 2 repeats the label "a"`) {
		t.Errorf("problems %q", problems)
	}
}

func TestReportSaysHowToNameTheRecordingOrWhatIsWrong(t *testing.T) {
	r := &Recording{Name: "resp", Form: Text, Base: Side{Output: "200\n"}, Head: Side{Output: strings.Repeat("line\n", 30), Exit: 1}}
	got := Report(r)
	for _, want := range []string{"base (exit 0, 0.0 s):\n  200\n", "head (exit 1, 0.0 s):\n  line\n", "  ... and 10 more lines\n", `Recorded as resp: put {"run": "resp"} in the brief`} {
		if !strings.Contains(got, want) {
			t.Errorf("the report lacks %q:\n%s", want, got)
		}
	}
	r.Head = Side{}
	r.Base = Side{}
	got = Report(r)
	for _, want := range []string{"  (printed nothing)\n", `- recording "resp": base and head printed the same thing`} {
		if !strings.Contains(got, want) {
			t.Errorf("the report lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Recorded as") {
		t.Errorf("a recording that shows nothing was reported as usable:\n%s", got)
	}
}

// Package sides records one probe on both sides of a pull request and turns
// the recording into a before and after figure.
//
// An agent does not draw a figure. It runs "docket sides", which runs one
// command in the base checkout and then in the head checkout and saves what
// each printed. The brief names the recording, and Docket builds the figure
// from it, so what the reviewer sees is what ran.
package sides

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/devenjarvis/docket/internal/model"
)

// Forms: how a recording's output is read.
const (
	Text     = "text"     // the output as it is
	Table    = "table"    // one "label: value" per line
	Timeline = "timeline" // one "@time lane: label" or "@from..to lane: label" per line
)

// Side is one run of the command.
type Side struct {
	// Output is standard output and standard error together.
	Output string `json:"output"`
	Exit   int    `json:"exit"`
	// Seconds is how long the run took.
	Seconds float64 `json:"seconds"`
}

// Recording is one command run on the base and on the head.
type Recording struct {
	Name string `json:"name"`
	Form string `json:"form"`
	// Unit names a timeline's times ("s", "ms"); "s" when empty.
	Unit    string   `json:"unit,omitempty"`
	Command []string `json:"command"`
	Base    Side     `json:"base"`
	Head    Side     `json:"head"`
}

// Options says what to record.
type Options struct {
	// Name is the recording's name: lowercase letters, digits and hyphens.
	Name string
	// Form is Text, Table or Timeline.
	Form string
	Unit string
	// Base and Head are the two checkouts; the command runs with each as its
	// working directory, with DOCKET_SIDE set to "base" or "head".
	Base, Head string
	// Out is the review's out directory; the recording is saved as
	// Out/sides/Name.json.
	Out string
	// Command is the program and its arguments.
	Command []string
	// Timeout bounds each side's run; zero means two minutes.
	Timeout time.Duration
}

// maxOutput is how much of one side's output is kept.
const maxOutput = 64 << 10

// defaultTimeout bounds one side's run when Options.Timeout is zero.
const defaultTimeout = 2 * time.Minute

var nameRe = regexp.MustCompile(`^[a-z0-9-]+$`)

func checkName(name string) error {
	if name == "" {
		return errors.New("give the recording a name: lowercase letters, digits and hyphens")
	}
	if !nameRe.MatchString(name) {
		return fmt.Errorf("the name %q is not lowercase letters, digits and hyphens", name)
	}
	return nil
}

// Run runs o.Command in o.Base and then in o.Head and saves the recording.
// It refuses, before running anything, a recording with a bad name, an
// unknown form or no command. A command that exits non-zero is not an error:
// its exit code is recorded.
func Run(ctx context.Context, o Options) (*Recording, error) {
	if err := checkName(o.Name); err != nil {
		return nil, err
	}
	if o.Form != Text && o.Form != Table && o.Form != Timeline {
		return nil, fmt.Errorf("the form must be text, table or timeline, not %q", o.Form)
	}
	if len(o.Command) == 0 || o.Command[0] == "" {
		return nil, errors.New("there is no command to run: put it after --")
	}
	if o.Out == "" {
		return nil, errors.New("there is no out directory: give it with --out")
	}
	for _, s := range []struct{ side, dir string }{{"base", o.Base}, {"head", o.Head}} {
		if st, err := os.Stat(s.dir); err != nil || !st.IsDir() {
			return nil, fmt.Errorf("the %s checkout %q is not a directory", s.side, s.dir)
		}
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	r := &Recording{Name: o.Name, Form: o.Form, Unit: o.Unit, Command: append([]string(nil), o.Command...)}
	var err error
	if r.Base, err = runSide(ctx, "base", o.Base, o.Command, timeout); err != nil {
		return nil, err
	}
	if r.Head, err = runSide(ctx, "head", o.Head, o.Command, timeout); err != nil {
		return nil, err
	}
	if err := Save(o.Out, r); err != nil {
		return nil, err
	}
	return r, nil
}

// capped keeps the first max bytes written to it and counts the rest.
type capped struct {
	buf  bytes.Buffer
	max  int
	lost int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room < len(p) {
		c.buf.Write(p[:max(room, 0)])
		c.lost += len(p) - max(room, 0)
		return len(p), nil
	}
	return c.buf.Write(p)
}

func (c *capped) String() string {
	if c.lost == 0 {
		return c.buf.String()
	}
	s := strings.ToValidUTF8(c.buf.String(), "")
	if !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return s + fmt.Sprintf("[output cut at %d KiB: %d more bytes were not kept]\n", c.max>>10, c.lost)
}

func runSide(parent context.Context, side, dir string, command []string, timeout time.Duration) (Side, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "DOCKET_SIDE="+side)
	out := &capped{max: maxOutput}
	cmd.Stdout, cmd.Stderr = out, out
	// A child that outlives the command must not hold the run open.
	cmd.WaitDelay = 2 * time.Second
	started := time.Now()
	err := cmd.Run()
	s := Side{Output: out.String(), Seconds: time.Since(started).Seconds()}
	var exit *exec.ExitError
	switch {
	case parent.Err() != nil:
		return s, parent.Err()
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return s, fmt.Errorf("the %s side did not finish in %s: make the probe quicker, or give a longer --timeout", side, timeout)
	case errors.As(err, &exit):
		s.Exit = exit.ExitCode()
	case err != nil:
		return s, fmt.Errorf("could not run %s on the %s side: %w", commandLine(command), side, err)
	}
	return s, nil
}

func path(out, name string) string { return filepath.Join(out, "sides", name+".json") }

// Save writes r under out as sides/NAME.json.
func Save(out string, r *Recording) error {
	if err := checkName(r.Name); err != nil {
		return err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	p := path(out, r.Name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, append(b, '\n'), 0o644)
}

// Load reads the recording saved under out by name.
func Load(out, name string) (*Recording, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path(out, name))
	if err != nil {
		return nil, fmt.Errorf("recording %q: %w", name, err)
	}
	var r Recording
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("recording %q is not valid JSON: %w", name, err)
	}
	// The file's place is its name, whatever it says inside.
	r.Name = name
	return &r, nil
}

// Figure builds the before and after a recording shows: kind, measured,
// command, exits and, by form, the two texts, the rows or the two timelines.
// It returns the problems instead when the recording cannot be drawn or
// shows no change; each starts with "recording "NAME": ".
func Figure(r *Recording) (*model.BeforeAfter, []string) {
	var problems []string
	bad := func(format string, a ...any) {
		problems = append(problems, fmt.Sprintf("recording %q: ", r.Name)+fmt.Sprintf(format, a...))
	}
	same := func() (*model.BeforeAfter, []string) {
		bad("base and head printed the same thing, so it shows no change: pick a case where they differ, or leave the before and after out")
		return nil, problems
	}
	ba := &model.BeforeAfter{Run: r.Name, Command: commandLine(r.Command), Kind: r.Form, Measured: true}
	sameExit := r.Base.Exit == r.Head.Exit
	if !sameExit {
		ba.Exits = []int{r.Base.Exit, r.Head.Exit}
	}
	base, head := trimEnd(r.Base.Output), trimEnd(r.Head.Output)
	if base == head && sameExit {
		return same()
	}
	switch r.Form {
	case Text:
		ba.BeforeText, ba.AfterText = base, head
	case Table:
		b, bp := tableSide("base", base)
		h, hp := tableSide("head", head)
		for _, p := range append(bp, hp...) {
			bad("%s", p)
		}
		if len(problems) > 0 {
			return nil, problems
		}
		changed := false
		for _, row := range b {
			tr := model.TableRow{Label: row.label, Before: row.value}
			other, ok := find(h, row.label)
			tr.After = other
			tr.Changed = !ok || other != row.value
			changed = changed || tr.Changed
			ba.Rows = append(ba.Rows, tr)
		}
		for _, row := range h {
			if _, ok := find(b, row.label); !ok {
				ba.Rows = append(ba.Rows, model.TableRow{Label: row.label, After: row.value, Changed: true})
				changed = true
			}
		}
		if !changed && sameExit {
			return same()
		}
	case Timeline:
		b, bp := timelineSide("base", base)
		h, hp := timelineSide("head", head)
		for _, p := range append(bp, hp...) {
			bad("%s", p)
		}
		if len(problems) > 0 {
			return nil, problems
		}
		var order []string
		seen := map[string]bool{}
		for _, ev := range append(append([]event(nil), b...), h...) {
			if !seen[ev.lane] {
				seen[ev.lane] = true
				order = append(order, ev.lane)
			}
			ba.Max = max(ba.Max, ev.from, ev.to)
		}
		if ba.Max <= 0 {
			bad("no event is later than time 0, so there is no timeline to draw")
			return nil, problems
		}
		ba.Unit = r.Unit
		if ba.Unit == "" {
			ba.Unit = "s"
		}
		ba.Before, ba.After = lanes(order, b), lanes(order, h)
	default:
		bad("the form must be text, table or timeline, not %q", r.Form)
		return nil, problems
	}
	return ba, nil
}

// trimEnd drops the newlines an output ends with.
func trimEnd(s string) string { return strings.TrimRight(s, "\r\n") }

func outputLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

type row struct{ label, value string }

func find(rows []row, label string) (string, bool) {
	for _, r := range rows {
		if r.label == label {
			return r.value, true
		}
	}
	return "", false
}

// tableSide reads one side's output as "label: value" lines.
func tableSide(side, out string) ([]row, []string) {
	var rows []row
	var problems []string
	for i, line := range outputLines(out) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		label, value, ok := strings.Cut(line, ":")
		label, value = strings.TrimSpace(label), strings.TrimSpace(value)
		switch {
		case !ok || label == "":
			problems = append(problems, fmt.Sprintf("%s line %d is not %q: %s", side, i+1, "label: value", strings.TrimSpace(line)))
		default:
			if _, dup := find(rows, label); dup {
				problems = append(problems, fmt.Sprintf("%s line %d repeats the label %q: print each label once", side, i+1, label))
				continue
			}
			rows = append(rows, row{label, value})
		}
	}
	return rows, problems
}

// event is one line of a timeline: an instant when span is false.
type event struct {
	lane, label string
	from, to    float64
	span, wait  bool
}

var eventRe = regexp.MustCompile(`^@(\d+(?:\.\d+)?)(?:\.\.(\d+(?:\.\d+)?))?\s+([^:]+):(.*)$`)

// timelineSide reads one side's output as "@time lane: label" and
// "@from..to lane: label" lines.
func timelineSide(side, out string) ([]event, []string) {
	var events []event
	var problems []string
	for i, line := range outputLines(out) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m := eventRe.FindStringSubmatch(line)
		lane := ""
		if m != nil {
			lane = strings.TrimSpace(m[3])
		}
		if m == nil || lane == "" {
			problems = append(problems, fmt.Sprintf("%s line %d is not %q or %q: %s", side, i+1, "@time lane: label", "@from..to lane: label", line))
			continue
		}
		ev := event{lane: lane, label: strings.TrimSpace(m[4])}
		ev.from, _ = strconv.ParseFloat(m[1], 64)
		ev.to = ev.from
		if m[2] != "" {
			ev.span = true
			ev.to, _ = strconv.ParseFloat(m[2], 64)
			if ev.to < ev.from {
				problems = append(problems, fmt.Sprintf("%s line %d ends before it starts: %s", side, i+1, line))
				continue
			}
			if rest, ok := strings.CutPrefix(ev.label, "~"); ok {
				ev.wait, ev.label = true, strings.TrimSpace(rest)
			}
		}
		events = append(events, ev)
	}
	return events, problems
}

// lanes lays one side's events out on the lanes both sides share.
func lanes(order []string, events []event) *model.Timeline {
	tl := &model.Timeline{Lanes: make([]model.Lane, len(order))}
	for i, name := range order {
		l := &tl.Lanes[i]
		l.Label = name
		for _, ev := range events {
			switch {
			case ev.lane != name:
			case ev.span:
				kind := "work"
				if ev.wait {
					kind = "wait"
				}
				l.Spans = append(l.Spans, model.Span{From: ev.from, To: ev.to, Label: ev.label, Kind: kind})
			default:
				l.Marks = append(l.Marks, model.Mark{At: ev.from, Label: ev.label})
			}
		}
	}
	return tl
}

var plainArg = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// commandLine writes a command as one line a shell would read the same way.
func commandLine(argv []string) string {
	out := make([]string, len(argv))
	for i, a := range argv {
		if plainArg.MatchString(a) {
			out[i] = a
		} else {
			out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(out, " ")
}

// reportLines is how many lines of one side's output Report shows.
const reportLines = 20

// Report is what the sides command prints for the agent after a run: what
// each side printed and, when Figure finds problems, those problems.
func Report(r *Recording) string {
	var b strings.Builder
	for _, s := range []struct {
		name string
		side Side
	}{{"base", r.Base}, {"head", r.Head}} {
		fmt.Fprintf(&b, "%s (exit %d, %.1f s):\n", s.name, s.side.Exit, s.side.Seconds)
		lines := outputLines(trimEnd(s.side.Output))
		if len(lines) == 0 {
			b.WriteString("  (printed nothing)\n")
		}
		for i, line := range lines {
			if i == reportLines {
				fmt.Fprintf(&b, "  ... and %d more lines\n", len(lines)-reportLines)
				break
			}
			if len(line) > 200 {
				line = strings.ToValidUTF8(line[:200], "") + "..."
			}
			b.WriteString("  " + line + "\n")
		}
	}
	b.WriteString("\n")
	if _, problems := Figure(r); len(problems) > 0 {
		fmt.Fprintf(&b, "Saved as %s, but it cannot be a before and after yet:\n", r.Name)
		for _, p := range problems {
			b.WriteString("- " + p + "\n")
		}
		return b.String()
	}
	fmt.Fprintf(&b, "Recorded as %s: put {\"run\": %q} in the brief\n", r.Name, r.Name)
	return b.String()
}

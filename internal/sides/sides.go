// Package sides records one probe on both sides of a pull request and turns
// the recording into a before and after figure.
//
// An agent does not draw a figure. It runs "docket sides", which runs one
// command in the base checkout and then in the head checkout and saves what
// each printed. The brief names the recording, and Docket builds the figure
// from it, so what the reviewer sees is what ran.
package sides

import (
	"context"
	"errors"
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

// Run runs o.Command in o.Base and then in o.Head and saves the recording.
// It refuses, before running anything, a recording with a bad name, an
// unknown form or no command. A command that exits non-zero is not an error:
// its exit code is recorded.
func Run(ctx context.Context, o Options) (*Recording, error) {
	return nil, errors.New("not implemented")
}

// Load reads the recording saved under out by name.
func Load(out, name string) (*Recording, error) {
	return nil, errors.New("not implemented")
}

// Figure builds the before and after a recording shows: kind, measured,
// command, exits and, by form, the two texts, the rows or the two timelines.
// It returns the problems instead when the recording cannot be drawn or
// shows no change; each starts with "recording "NAME": ".
func Figure(r *Recording) (*model.BeforeAfter, []string) {
	return nil, nil
}

// Report is what the sides command prints for the agent after a run: what
// each side printed and, when Figure finds problems, those problems.
func Report(r *Recording) string {
	return ""
}

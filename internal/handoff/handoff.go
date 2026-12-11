// Package handoff writes the prompt for a run of the user's agent on one of
// their own pull requests: what the user asked for, what reviewers and CI
// said, and how the agent leaves its work for Docket to push.
package handoff

import (
	_ "embed"
	"strings"
	"text/template"

	"github.com/devenjarvis/docket/internal/style"
)

//go:embed prompt.md
var promptText string

var promptTmpl = style.Define(template.Must(template.New("handoff").Parse(promptText)))

// Prefix starts every hand-off prompt, so a scripted agent can tell it from
// a reading.
const Prefix = "You are working on a pull request for its author"

// PromptData fills the hand-off prompt.
type PromptData struct {
	// Dir holds the inputs; Work is the checkout; Scratch is the agent's.
	Dir, Work, Scratch string
	// Head is the commit the checkout starts at, on HeadRef, which merges
	// into BaseRef.
	Head, HeadRef, BaseRef string
	// Note is what the user asked for, in their words.
	Note    string
	Threads []Thread
	Checks  []Check
	RunCode bool
	// Instructions are the user's standing instructions.
	Instructions string
	// Voice is the user's writing voice, for commit messages.
	Voice string
}

// Thread is one unresolved review thread, as the agent reads it.
type Thread struct {
	// Where is the file and line, as "path:line".
	Where    string
	Comments []Comment
}

// Comment is one comment in a thread.
type Comment struct {
	Author, Body string
}

// Check is one failing check, with the end of its log when there is one.
type Check struct {
	Name, Conclusion, Log string
}

// Prompt is the instruction for one run.
func Prompt(d PromptData) string {
	d.Note = quote(d.Note)
	for i := range d.Threads {
		for j := range d.Threads[i].Comments {
			c := &d.Threads[i].Comments[j]
			c.Body = strings.Join(strings.Fields(c.Body), " ")
		}
	}
	var b strings.Builder
	if err := promptTmpl.Execute(&b, d); err != nil {
		panic(err) // the template is embedded; a failure is a build error
	}
	return b.String()
}

// quote keeps a note with several lines inside its block quote.
func quote(s string) string {
	s = strings.TrimSpace(s)
	return strings.ReplaceAll(s, "\n", "\n> ")
}

// LogTail is the last n lines of a log.
func LogTail(log string, n int) string {
	lines := strings.Split(strings.TrimRight(log, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

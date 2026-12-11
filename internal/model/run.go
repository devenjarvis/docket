package model

import "time"

// Run statuses.
const (
	RunRunning = "running"
	RunDone    = "done"
	RunFailed  = "failed"
)

// Run is one session of the user's agent on one of their own pull requests,
// in a writable checkout of its branch, started when the user handed the
// pull request to it. Docket pushes the commits it makes on top of the
// branch when it ends.
type Run struct {
	// Status is running, done or failed.
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	// Note is what the user asked for, in their words; it may be empty.
	Note string `json:"note,omitempty"`
	// Trigger says what the run is about: the note, or the blockers on the
	// user when they gave none.
	Trigger string `json:"trigger"`
	// Head is the branch's head the run began at; Tip is where Docket
	// pushed it to, when it pushed.
	Head string `json:"head"`
	Tip  string `json:"tip,omitempty"`
	// Commits are the commits the agent made, oldest first.
	Commits []RunCommit `json:"commits,omitempty"`
	// Pushed says the commits are on the pull request's branch.
	Pushed bool `json:"pushed,omitempty"`
	// Summary is the agent's own last message: what it did.
	Summary string `json:"summary,omitempty"`
	// Patch is the diff of what the agent committed, cut to a size a page
	// can show.
	Patch    string `json:"patch,omitempty"`
	Activity string `json:"activity,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Model    string `json:"model,omitempty"`
	// At is when it started; Ended is when it ended.
	At    time.Time `json:"at"`
	Ended time.Time `json:"ended,omitempty"`
}

// RunCommit is one commit the agent made during a run.
type RunCommit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
}

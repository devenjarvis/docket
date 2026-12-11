// Package model holds the types Docket stores and sends to the UI: a pull
// request as GitHub describes it, the brief an agent writes about it, and the
// reviewer's own state (answers, comments, questions).
package model

import "time"

// PR is one pull request the user is asked to look at.
type PR struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Author string `json:"author"`
	URL    string `json:"url"`
	// HeadSHA and BaseSHA pin the exact change that was read. A new HeadSHA
	// means the author pushed, and the brief is out of date.
	HeadSHA   string `json:"headSha"`
	BaseSHA   string `json:"baseSha"`
	BaseRef   string `json:"baseRef"`
	HeadRef   string `json:"headRef"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Files     int    `json:"files"`
	Draft     bool   `json:"draft"`
	// State is "open", "closed" or "merged". Empty means open.
	State     string    `json:"state,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
	// Why says how the PR reached the user: "review requested", "assigned",
	// "team: platform", "added by hand".
	Why []string `json:"why"`
}

// Key is the PR's stable id: owner/repo#number.
func (p PR) Key() string { return Key(p.Owner, p.Repo, p.Number) }

// Brief is what the agent hands back after reading a PR: everything the
// one-page review shows. Its call is a suggestion; the reviewer signs.
type Brief struct {
	// Summary says what the change does in two or three plain sentences.
	Summary string `json:"summary"`
	// Minutes is the agent's estimate of the reviewer's time, at least 1.
	Minutes int `json:"minutes"`
	// Call is the verdict the agent suggests (CallApprove,
	// CallRequestChanges or CallNeedsYou), and CallWhy says why in one
	// sentence.
	Call    string `json:"call"`
	CallWhy string `json:"callWhy"`
	// Files lists every changed file once: one a person should read, or one
	// the agent vouches for, with why.
	Files []FileLook `json:"files"`
	// Claims are the things the PR says about itself (and the things it
	// changes without saying), each checked.
	Claims []Claim `json:"claims"`
	// Decisions are the questions only the reviewer can answer.
	Decisions []Decision `json:"decisions"`
	// Risk is the agent's rating of the change; nil when the brief gives
	// none.
	Risk *Risk `json:"risk,omitempty"`
	// Since describes what changed after an earlier reading, when the author
	// pushed again.
	Since *Since `json:"since,omitempty"`
}

// The agent's call.
const (
	CallApprove        = "approve"
	CallRequestChanges = "request-changes"
	CallNeedsYou       = "needs-you"
)

// How a listed file is looked at.
const (
	// LookRead means a person reads it.
	LookRead = "read"
	// LookVouched means the agent checked it and the reviewer can skip it.
	LookVouched = "vouched"
)

// FileLook is one changed file in the brief: who looks at it, and why.
type FileLook struct {
	// Path is the file's path in the diff, new or old for a renamed file.
	Path string `json:"path"`
	// Look is LookRead or LookVouched.
	Look string `json:"look"`
	// Why says what a reader should look for, or, for a vouched file, what
	// the agent ran or compared.
	Why string `json:"why"`
}

// Claim statuses.
const (
	Proved       = "proved"
	Contradicted = "contradicted"
	Unproven     = "unproven"
	Unstated     = "unstated"
)

type Claim struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
	// Decision links a contradicted or unproven claim to the decision that
	// settles it.
	Decision string `json:"decision,omitempty"`
}

// FileRange names part of one file's diff. Ranges are line numbers on the new
// side; an empty Ranges means the whole file's diff.
type FileRange struct {
	Path   string   `json:"path"`
	Ranges [][2]int `json:"ranges,omitempty"`
}

type Decision struct {
	ID string `json:"id"`
	// Title states the finding as a fact.
	Title string `json:"title"`
	// Headline is the finding in a few words ("Same event. Five times.").
	// The decision leads with it on the review page; when it is missing, the
	// title leads.
	Headline string `json:"headline,omitempty"`
	Detail   string `json:"detail"`
	// Question is what the reviewer must decide, phrased as a question.
	Question string   `json:"question"`
	Options  []Option `json:"options"`
	// Anchor is where a comment about this decision attaches.
	Anchor Anchor `json:"anchor"`
	// Hot marks the lines that matter, so the diff can show only those.
	Hot      []FileRange `json:"hot"`
	Evidence []Evidence  `json:"evidence"`
}

// Option effects.
const (
	Blocking = "blocking"
	Accept   = "accept"
	Ask      = "ask"
)

type Option struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Effect string `json:"effect"`
	// Comment is the draft review comment this choice would post.
	Comment string `json:"comment"`
}

type Anchor struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

// Evidence is something the agent ran, with what came back.
type Evidence struct {
	// Kind is probe (a test the agent wrote), run (an existing command),
	// search (looked through code) or read.
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Command string `json:"command,omitempty"`
	Code    string `json:"code,omitempty"`
	Output  string `json:"output,omitempty"`
	// Passed is nil when pass/fail does not apply.
	Passed *bool `json:"passed,omitempty"`
	// File is the probe's path under the review's out directory, so the
	// reviewer can rerun it.
	File string `json:"file,omitempty"`
}

type Since struct {
	Summary  string   `json:"summary"`
	Resolved []string `json:"resolved"`
	New      []string `json:"new"`
}

// Review is everything Docket keeps about one PR.
type Review struct {
	PR PR `json:"pr"`
	// Self marks a self-review: the agent read one of the user's own pull
	// requests the way it reads others', so the author settles what a
	// reviewer would stop on before anyone else looks. Its findings are
	// fixed, explained to reviewers, or accepted, never approved.
	Self bool `json:"self,omitempty"`
	// Handed says what became of the findings the author chose to fix:
	// handed to the agent, or kept to fix by hand.
	Handed *Handed `json:"handed,omitempty"`
	// Status is queued, reading, ready, failed or posted.
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	// ReadSHA is the head the brief was written against.
	ReadSHA string `json:"readSha,omitempty"`
	Brief   *Brief `json:"brief,omitempty"`
	// Answers holds the reviewer's choice for each decision id.
	Answers map[string]Answer `json:"answers"`
	// Notes are free comments the reviewer added by hand.
	Notes []Note `json:"notes"`
	// Asks are follow-up questions and the agent's answers.
	Asks   []AskTurn `json:"asks"`
	Posted *Posted   `json:"posted,omitempty"`
	Agent  string    `json:"agent,omitempty"`
	Model  string    `json:"model,omitempty"`
	ReadAt time.Time `json:"readAt,omitempty"`
	// FoundAt is when Docket first saw the review request: the start of
	// the author's wait on this reviewer.
	FoundAt  time.Time `json:"foundAt,omitempty"`
	ReadTook int       `json:"readTookSeconds,omitempty"`
	// Activity is the agent's latest progress line while it reads.
	Activity string `json:"activity,omitempty"`
	// Isolation says whether the agent kept to Docket's file policy.
	Isolation string `json:"isolation,omitempty"`
}

type Answer struct {
	Option string `json:"option"`
	// Comment is the draft as the reviewer left it; empty means use the
	// option's own draft.
	Comment string    `json:"comment,omitempty"`
	At      time.Time `json:"at"`
}

type Note struct {
	ID   string `json:"id"`
	Path string `json:"path,omitempty"`
	Line int    `json:"line,omitempty"`
	Body string `json:"body"`
}

type AskTurn struct {
	ID       string    `json:"id"`
	Decision string    `json:"decision,omitempty"`
	Question string    `json:"question"`
	Answer   string    `json:"answer"`
	Pending  bool      `json:"pending"`
	At       time.Time `json:"at"`
}

// Handed is the author's hand-off of a self-review's fixes.
type Handed struct {
	// By is "agent" or "you".
	By        string    `json:"by"`
	Decisions []string  `json:"decisions"`
	SHA       string    `json:"sha"`
	At        time.Time `json:"at"`
}

type Posted struct {
	Event string    `json:"event"`
	URL   string    `json:"url"`
	At    time.Time `json:"at"`
	SHA   string    `json:"sha"`
}

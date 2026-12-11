package review

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/gh"
	"github.com/devenjarvis/docket/internal/model"
)

// Draft is the review as it would be posted, plus why Approve is or is not
// available.
type Draft struct {
	// Event is the verdict Docket suggests: REQUEST_CHANGES when anything is
	// blocking, COMMENT when a question is open, APPROVE when neither.
	Event string `json:"event"`
	// Body is the review summary: the reviewer's own words, empty to start.
	// Comments that cannot sit on a line are folded in when it posts.
	Body     string         `json:"body"`
	Comments []DraftComment `json:"comments"`
	// Locks lists what stands between the reviewer and Approve. Empty means
	// Approve is open.
	Locks []Reason `json:"locks"`
	// Warnings are things worth knowing that do not lock anything.
	Warnings []Reason `json:"warnings"`
}

// Reason is one lock or warning, with the decision to answer, if any.
type Reason struct {
	Text     string `json:"text"`
	Decision string `json:"decision,omitempty"`
}

func reasonTexts(rs []Reason) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.Text
	}
	return out
}

type DraftComment struct {
	Decision string `json:"decision,omitempty"`
	Label    string `json:"label"` // Blocking, Question, Note
	Path     string `json:"path,omitempty"`
	Line     int    `json:"line,omitempty"`
	Body     string `json:"body"`
	// Inline is false when the line is not part of the diff, in which case
	// the comment goes in the review body instead.
	Inline bool `json:"inline"`
}

// Compose builds the review from the reviewer's answers. Any further
// argument is ignored: it once asked for the receipt of how the review was
// read, which Docket no longer keeps, and callers that still pass it keep
// working.
func (e *Engine) Compose(key string, _ ...bool) (*Draft, error) {
	r, ok := e.get(key)
	if !ok || r.Brief == nil {
		return nil, errors.New("this review is not ready yet")
	}
	b := r.Brief
	files := e.files(r)
	d := &Draft{}
	blocking, open, unanswered := 0, 0, 0
	// The first decision behind each lock, so the lock can lead to it.
	var firstOpen, firstBlocking, firstAsk string
	mark := func(at *string, id string) {
		if *at == "" {
			*at = id
		}
	}

	for _, dec := range b.Decisions {
		a, ok := r.Answers[dec.ID]
		if !ok || a.Option == "" {
			unanswered++
			mark(&firstOpen, dec.ID)
			continue
		}
		var opt *model.Option
		for i := range dec.Options {
			if dec.Options[i].ID == a.Option {
				opt = &dec.Options[i]
			}
		}
		if opt == nil {
			unanswered++
			mark(&firstOpen, dec.ID)
			continue
		}
		body := strings.TrimSpace(a.Comment)
		if body == "" {
			body = strings.TrimSpace(opt.Comment)
		}
		if r.Self {
			// On a self-review only the notes for reviewers post. A fix is
			// the agent's or the author's to make, not a comment, and an
			// accepted finding needs nothing.
			if opt.Effect == model.Blocking {
				blocking++
				mark(&firstBlocking, dec.ID)
			}
			if opt.Effect != model.Ask || body == "" {
				continue
			}
			c := DraftComment{Decision: dec.ID, Label: "Note", Path: dec.Anchor.Path, Line: dec.Anchor.Line, Body: body}
			if f, ok := diff.Find(files, c.Path); ok && diff.HasNewLine(f, c.Line) {
				c.Inline = true
			}
			d.Comments = append(d.Comments, c)
			continue
		}
		label := "Note"
		switch opt.Effect {
		case model.Blocking:
			blocking++
			mark(&firstBlocking, dec.ID)
			label = "Blocking"
		case model.Ask:
			open++
			mark(&firstAsk, dec.ID)
			label = "Question"
		}
		if body == "" {
			continue
		}
		c := DraftComment{Decision: dec.ID, Label: label, Path: dec.Anchor.Path, Line: dec.Anchor.Line, Body: body}
		if f, ok := diff.Find(files, c.Path); ok && diff.HasNewLine(f, c.Line) {
			c.Inline = true
		}
		// A probe the author can rerun is worth more than the sentence.
		if opt.Effect == model.Blocking {
			for _, ev := range dec.Evidence {
				if ev.Code != "" && ev.Passed != nil && !*ev.Passed {
					c.Body += "\n\n<details><summary>Failing probe: " + ev.Title + "</summary>\n\n```\n" + ev.Code + "\n```\n\n```\n" + ev.Output + "\n```\n</details>"
					break
				}
			}
		}
		d.Comments = append(d.Comments, c)
	}
	for _, n := range r.Notes {
		if strings.TrimSpace(n.Body) == "" {
			continue
		}
		c := DraftComment{Label: "Note", Path: n.Path, Line: n.Line, Body: n.Body}
		if f, ok := diff.Find(files, n.Path); ok && diff.HasNewLine(f, n.Line) {
			c.Inline = true
		}
		d.Comments = append(d.Comments, c)
	}

	if r.Self {
		return e.composeSelf(r, d, unanswered, firstOpen, blocking, firstBlocking), nil
	}
	if unanswered > 0 {
		d.Locks = append(d.Locks, Reason{Text: fmt.Sprintf("%d decision%s not answered", unanswered, plural(unanswered)), Decision: firstOpen})
	}
	if blocking > 0 {
		d.Locks = append(d.Locks, Reason{Text: fmt.Sprintf("%d decision%s you marked blocking", blocking, plural(blocking)), Decision: firstBlocking})
	}
	if open > 0 {
		d.Locks = append(d.Locks, Reason{Text: fmt.Sprintf("%d question%s waiting on the author", open, plural(open)), Decision: firstAsk})
	}
	if r.PR.HeadSHA != r.ReadSHA {
		d.Warnings = append(d.Warnings, Reason{Text: "The author has pushed since this was read. The review would attach to the commit that was read."})
	}

	switch {
	case blocking > 0:
		d.Event = "REQUEST_CHANGES"
	case open > 0 || unanswered > 0:
		d.Event = "COMMENT"
	default:
		d.Event = "APPROVE"
	}

	// The summary starts empty: it is for the reviewer's own words. Comments
	// that cannot sit on a line are folded in when the review posts.
	return d, nil
}

// composeSelf finishes a self-review's draft: it posts only as a comment,
// with the author's notes for reviewers, and nothing locks it. What is
// unsettled or still to fix is said as a warning.
func (e *Engine) composeSelf(r *model.Review, d *Draft, unanswered int, firstOpen string, fixes int, firstFix string) *Draft {
	d.Event = "COMMENT"
	if unanswered > 0 {
		d.Warnings = append(d.Warnings, Reason{Text: fmt.Sprintf("%d finding%s not settled yet", unanswered, plural(unanswered)), Decision: firstOpen})
	}
	if fixes > 0 && (r.Handed == nil || r.Handed.SHA != r.ReadSHA) {
		d.Warnings = append(d.Warnings, Reason{Text: fmt.Sprintf("%d finding%s you chose to fix: hand %s to the agent, or fix %s yourself", fixes, plural(fixes), them(fixes), them(fixes)), Decision: firstFix})
	}
	if r.PR.HeadSHA != r.ReadSHA {
		d.Warnings = append(d.Warnings, Reason{Text: "You pushed since this was read. Notes would attach to the commit that was read."})
	}
	return d
}

func them(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}

// PostInput is what the reviewer signed: the verdict and the final text.
type PostInput struct {
	Event    string         `json:"event"`
	Body     string         `json:"body"`
	Comments []DraftComment `json:"comments"`
}

// Post submits the review to GitHub. Approve is refused while anything
// locks it, whatever the caller sends.
func (e *Engine) Post(ctx context.Context, key string, in PostInput) (string, error) {
	r, ok := e.get(key)
	if !ok || r.Brief == nil {
		return "", errors.New("this review is not ready yet")
	}
	draft, err := e.Compose(key)
	if err != nil {
		return "", err
	}
	if r.Self && in.Event != "COMMENT" {
		return "", errors.New("your own pull request takes notes for reviewers, not a verdict")
	}
	switch in.Event {
	case "APPROVE":
		if len(draft.Locks) > 0 {
			return "", errors.New("Approve is locked: " + strings.Join(reasonTexts(draft.Locks), ", "))
		}
	case "REQUEST_CHANGES", "COMMENT":
	default:
		return "", errors.New("unknown verdict")
	}
	files := e.files(r)
	rv := gh.ReviewInput{CommitID: r.ReadSHA, Event: in.Event, Body: strings.TrimSpace(in.Body)}
	for _, c := range in.Comments {
		body := strings.TrimSpace(c.Body)
		if body == "" {
			continue
		}
		text := "**" + c.Label + ".** " + body
		if r.Self {
			// The author's own note reads as theirs, with no label.
			text = body
		}
		if f, ok := diff.Find(files, c.Path); ok && diff.HasNewLine(f, c.Line) {
			rv.Comments = append(rv.Comments, gh.ReviewComment{Path: f.Path, Line: c.Line, Side: "RIGHT", Body: text})
		} else if !strings.Contains(rv.Body, body) {
			rv.Body = strings.TrimSpace(text + "\n\n" + rv.Body)
		}
	}
	if rv.Event != "APPROVE" && rv.Body == "" && len(rv.Comments) == 0 {
		return "", errors.New("there is nothing to post: add a comment or answer a decision")
	}
	url, err := e.GH.PostReview(ctx, r.PR, rv)
	if err != nil {
		return "", err
	}
	if r.Self {
		e.mu.Lock()
		defer e.mu.Unlock()
		if cur := e.reviews[key]; cur != nil {
			cur.Posted = &model.Posted{Event: in.Event, URL: url, At: time.Now(), SHA: r.ReadSHA}
			e.save(cur)
		}
		return url, nil
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if cur := e.reviews[key]; cur != nil {
		cur.Status = "posted"
		cur.Posted = &model.Posted{Event: in.Event, URL: url, At: time.Now(), SHA: r.ReadSHA}
		e.save(cur)
	}
	return url, nil
}

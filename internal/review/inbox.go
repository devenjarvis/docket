package review

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/devenjarvis/docket/internal/diff"
	"github.com/devenjarvis/docket/internal/model"
)

// Inbox bands, in the order they show.
const (
	BandNeedsYou = "needs-you" // the user's move: a review to do, or one of theirs to move on
	BandWaiting  = "waiting"   // the agent, CI or another person has it, or it is snoozed
	BandDone     = "done"      // reviews the user posted
)

var bandRank = map[string]int{BandNeedsYou: 0, BandWaiting: 1, BandDone: 2}

// Item is one row of the unified inbox: a review requested of the user, or
// one of their own pull requests.
type Item struct {
	Key  string   `json:"key"`
	Mine bool     `json:"mine"`
	PR   model.PR `json:"pr"`
	Band string   `json:"band"`
	// Action is what the row's button does, in a word or two.
	Action string `json:"action"`
	// Why says, in plain words, why the row sits where it does. On a
	// review it is the agent's call.
	Why     string `json:"why"`
	Minutes int    `json:"minutes"`
	// Since is when the wait on the user began.
	Since time.Time `json:"since"`
	// Waiter is the person waiting on the user for this, if anyone.
	Waiter string `json:"waiter,omitempty"`
	// Status says what is happening to a row in the waiting band.
	Status string `json:"status,omitempty"`
	// Live is true while the agent works on it.
	Live      bool   `json:"live,omitempty"`
	Activity  string `json:"activity,omitempty"`
	Decisions int    `json:"decisions,omitempty"`
	Answered  int    `json:"answered,omitempty"`
	// Risk is a review's risk (low, medium, high or not scored), empty on
	// the user's own pull requests.
	Risk string `json:"risk,omitempty"`
	// Size is a review's size, as its summary has it; nil on the user's own
	// pull requests and on a review not read yet.
	Size *diff.Size `json:"size,omitempty"`
	// Snoozed is the snooze's kind while the user has it put aside.
	Snoozed string `json:"snoozed,omitempty"`

	// last is true for a row that finishes on the user's move (Merge, Post,
	// Re-review): those come first in Needs you.
	last bool
}

// BuildInbox merges the review queue and the user's own pull requests into
// one list: what needs the user, then what waits on others, then the
// reviews they posted. Inside Needs you, a row that finishes on the user's
// move comes first, then the shortest, then the oldest. A snoozed row waits
// with the others until its pull request changes.
func BuildInbox(viewer string, reviews []Summary, mine []model.Mine, snoozes map[string]Snooze, now time.Time) []Item {
	var out []Item
	for _, s := range reviews {
		out = append(out, reviewItem(s))
	}
	for _, m := range mine {
		out = append(out, mineItem(viewer, m))
	}
	for i := range out {
		it := &out[i]
		z, ok := snoozes[it.Key]
		if !ok || it.Band == BandDone || z.Awake(it.PR, now) {
			continue
		}
		it.Band, it.Status, it.Snoozed, it.Live = BandWaiting, "Snoozed", z.Kind, false
		it.Why = "Snoozed until it has new commits or comments."
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if bandRank[a.Band] != bandRank[b.Band] {
			return bandRank[a.Band] < bandRank[b.Band]
		}
		if a.Band == BandDone {
			return a.Since.After(b.Since)
		}
		if a.Band == BandNeedsYou && a.last != b.last {
			return a.last
		}
		if a.Minutes != b.Minutes {
			return a.Minutes < b.Minutes
		}
		return a.Since.Before(b.Since)
	})
	return out
}

func reviewItem(s Summary) Item {
	it := Item{Key: s.Key, PR: s.PR, Since: s.Found, Waiter: s.PR.Author, Decisions: s.Decisions, Answered: s.Answered, Size: s.Size}
	it.Risk = model.RiskLevel(s.Risk)
	high := it.Risk == model.RiskHigh
	who := s.PR.Author
	if s.Lane == "done" {
		it.Band, it.Action, it.Waiter = BandDone, "Open", ""
		it.Why = "You posted your review."
		return it
	}
	if draftHeld(s.PR) {
		// Someone else's draft waits on its author, wherever its read stands.
		it.Band, it.Status, it.Action, it.Waiter = BandWaiting, "Draft", "Open", ""
		it.Why = who + " is still drafting it. It comes back here when it's ready for review."
		return it
	}
	switch s.Lane {
	case "failed":
		it.Band, it.Status, it.Action, it.Waiter = BandWaiting, "Couldn't read", "Open", ""
		it.Why = firstLine(s.Error)
		if it.Why == "" {
			it.Why = "Your agent could not read it."
		}
		return it
	case "reading":
		it.Band, it.Status, it.Action, it.Waiter, it.Live = BandWaiting, "Reading", "Open", "", true
		it.Activity = s.Activity
		it.Why = "Your agent is reading it. It comes back here when it's done."
		if s.Pushed {
			it.Why = who + " pushed since your agent read it, so it's reading it again."
		}
		return it
	}
	it.Band = BandNeedsYou
	why := sentence(s.CallWhy)
	switch {
	case s.Lane == "judgment" && s.Answered >= s.Decisions:
		it.last = true
		if s.Reread {
			it.Action, it.Minutes = "Re-review", clamp(s.Minutes, 2, 5)
			why = who + " pushed changes and your answers still apply. Look over what changed, then post."
		} else {
			it.Action, it.Minutes = "Post", 1
			why = "You've answered every question. It only needs posting."
		}
	case s.Lane == "judgment":
		it.Action, it.Minutes = "Review", max(s.Minutes, 1)
		if why == "" {
			left := s.Decisions - s.Answered
			why = fmt.Sprintf("%s question%s for you", count(left), plural(left))
			if s.Answered > 0 {
				why += fmt.Sprintf(", and you've answered %s", strings.ToLower(count(s.Answered)))
			}
			why += "."
		}
	default: // skim or clear: nothing to decide
		it.Action, it.Minutes = "Read", max(s.Minutes, 1)
		if s.Call == model.CallApprove && !high {
			it.Action = "Approve"
		}
		if why == "" {
			why = "Nothing to decide."
			if s.Lane == "skim" {
				why = "Nothing to decide, but behaviour changes and a person should read it."
			}
		}
	}
	if high {
		why += " The risk is high." + highWhy(s.Risk)
	}
	if s.Contra > 0 {
		c := "One claim in the description didn't hold up."
		if s.Contra > 1 {
			c = fmt.Sprintf("%s claims in the description didn't hold up.", count(s.Contra))
		}
		why = c + " " + why
	}
	it.Why = why
	return it
}

// highWhy is a high risk's why, after a space.
func highWhy(r *model.Risk) string {
	if r == nil {
		return ""
	}
	if why := sentence(r.Why); why != "" {
		return " " + why
	}
	return ""
}

func mineItem(viewer string, m model.Mine) Item {
	p := m.PR
	it := Item{Key: p.Key(), Mine: true, PR: p, Since: p.UpdatedAt, Action: "Open"}
	var first *model.Blocker
	for i := range m.Blockers {
		if m.Blockers[i].OnYou {
			first = &m.Blockers[i]
			break
		}
	}
	asked := strings.Join(m.State.RequestedReviewers, ", ")

	switch {
	case m.Run != nil && m.Run.Status == model.RunRunning:
		it.Band, it.Status, it.Live = BandWaiting, "Agent working", true
		it.Activity = m.Run.Activity
		it.Why = "Your agent is working on it."
		if t := strings.TrimSuffix(strings.TrimSpace(m.Run.Trigger), "."); t != "" {
			it.Why = "Your agent is working on it: " + lowerFirst(t) + "."
		}
	case m.Lane == model.LaneReady:
		it.Band, it.Action, it.Minutes, it.last = BandNeedsYou, "Merge", 1, true
		it.Why = "Approved, and every check passes."
		if m.State.AutoMerge != "" {
			it.Band, it.Status, it.Action, it.last = BandWaiting, "Merging", "Open", false
			it.Why = "Auto-merge is on, so GitHub will merge it."
		}
	case first != nil:
		it.Band, it.Why = BandNeedsYou, first.Text
		switch first.Kind {
		case model.BlockDraft:
			it.Action, it.Minutes = "Mark ready", 1
			it.Why = "It's still a draft."
		case model.BlockBehind:
			it.Action, it.Minutes = "Update branch", 1
			it.Why = "It's behind " + p.BaseRef + ", and the repository wants it up to date."
		case model.BlockThreads:
			it.Action, it.Minutes = "Reply", 2
		case model.BlockChecksFailing:
			it.Action, it.Minutes = "Fix checks", 5
			failing := 0
			for _, c := range m.Checks {
				if c.Failed() {
					failing++
				}
			}
			if failing == 1 {
				it.Why = "One check is failing."
			} else if failing > 1 {
				it.Why = count(failing) + " checks are failing."
			}
		case model.BlockConflicts:
			it.Action, it.Minutes = "Fix conflicts", 10
			it.Why = "It conflicts with " + p.BaseRef + "."
		case model.BlockChangesRequested:
			it.Action, it.Minutes = "Respond", 5
			if who := changesBy(viewer, m.Conversation); who != "" {
				it.Waiter = who
				it.Why = who + " asked for changes."
			}
		default:
			it.Minutes = 5
		}
	default:
		it.Band = BandWaiting
		var b *model.Blocker
		if len(m.Blockers) > 0 {
			b = &m.Blockers[0]
		}
		switch {
		case b != nil && b.Kind == model.BlockChecksPending:
			it.Status, it.Why = "Checks running", b.Text
		case b != nil && b.Kind == model.BlockReviewRequired:
			it.Status, it.Why = "Waiting for review", "Needs an approving review."
			if asked != "" {
				it.Why = "Asked " + asked + "."
			}
		case b != nil:
			it.Status, it.Why = "Waiting", b.Text
		default:
			it.Status, it.Why = "Waiting", "GitHub hasn't said what it's waiting on yet."
		}
	}
	return it
}

// lowerFirst lowers the first letter of s to run on from a colon, unless
// the word is an acronym ("CI", "API").
func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 || !unicode.IsUpper(r[0]) || (len(r) > 1 && unicode.IsUpper(r[1])) {
		return s
	}
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

// changesBy is the latest reviewer who asked for changes.
func changesBy(viewer string, c model.Conversation) string {
	who := ""
	var at time.Time
	for _, r := range c.Reviews {
		if r.State == "CHANGES_REQUESTED" && r.Author != viewer && !r.At.Before(at) {
			who, at = r.Author, r.At
		}
	}
	return who
}

// count writes small numbers as words, to open a sentence.
func count(n int) string {
	words := []string{"No", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine"}
	if n >= 0 && n < len(words) {
		return words[n]
	}
	return fmt.Sprint(n)
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 120 {
		s = s[:117] + "..."
	}
	return s
}

// sentence makes s end like one.
func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasSuffix(s, ".") || strings.HasSuffix(s, "?") || strings.HasSuffix(s, "!") {
		return s
	}
	return s + "."
}

func clamp(n, lo, hi int) int { return min(max(n, lo), hi) }

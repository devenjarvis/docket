package tend_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/devenjarvis/brine/packages/brine"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/tend"
	"github.com/devenjarvis/docket/specs"
)

// The spec's words, as patches and actions the gate can judge.

// changePatch is a git diff of file that removes `removed` lines and adds
// `added` ones in one hunk. pad, when set, lengthens the first added line.
func changePatch(file string, added, removed int, pad string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\nindex 1111111..2222222 100644\n--- a/%s\n+++ b/%s\n", file, file, file, file)
	fmt.Fprintf(&b, "@@ -1,%d +1,%d @@\n", removed, added)
	for i := 0; i < removed; i++ {
		fmt.Fprintf(&b, "-old line %d\n", i)
	}
	for i := 0; i < added; i++ {
		if i == 0 {
			fmt.Fprintf(&b, "+new line %d%s\n", i, pad)
		} else {
			fmt.Fprintf(&b, "+new line %d\n", i)
		}
	}
	return b.String()
}

func renamePatch(from, to string) string {
	return fmt.Sprintf("diff --git a/%s b/%s\nsimilarity index 100%%\nrename from %s\nrename to %s\n", from, to, from, to)
}

func deletePatch(file string) string {
	return fmt.Sprintf("diff --git a/%s b/%s\ndeleted file mode 100644\nindex 1111111..0000000\n--- a/%s\n+++ /dev/null\n@@ -1 +0,0 @@\n-package x\n", file, file, file)
}

func addLinePatch(file, line string) string {
	return fmt.Sprintf("diff --git a/%s b/%s\nindex 1111111..2222222 100644\n--- a/%s\n+++ b/%s\n@@ -1,2 +1,3 @@\n context before\n+%s\n context after\n", file, file, file, file, line)
}

func removeLinePatch(file, line string) string {
	return fmt.Sprintf("diff --git a/%s b/%s\nindex 1111111..2222222 100644\n--- a/%s\n+++ b/%s\n@@ -1,3 +1,2 @@\n context before\n-%s\n context after\n", file, file, file, file, line)
}

// unreadable maps TEND-012's patch descriptions to patches.
var unreadable = map[string]string{
	"empty":                       "",
	"a binary change to logo.png": "diff --git a/logo.png b/logo.png\nindex 1111111..2222222 100644\nBinary files a/logo.png and b/logo.png differ\n",
	"a mode change to run.sh with no line changed": "diff --git a/run.sh b/run.sh\nold mode 100644\nnew mode 100755\n",
}

// unescape rebuilds a quoted spec value that contains \"...\": Brine splits
// `"t.Skip(\"flaky\")"` into `t.Skip(\` and `)` around the literal word.
func unescape(before, word, after string) string {
	return strings.TrimSuffix(before, `\`) + `"` + word + `"` + after
}

func fix(kind string) model.TendAction {
	return model.TendAction{ID: "a1", Kind: kind, Commit: "c0ffee1", Threads: []string{"T1"}, Why: "As the reviewer asked."}
}

// floorSteps are the When and Then steps shared by the fixed-rule examples.
type floorCase struct {
	action model.TendAction
	patch  string
	v      model.Verdict
	held   bool
}

func (c *floorCase) judge(*brine.Step) { c.v, c.held = tend.Floor(c.action, c.patch) }

func (c *floorCase) verdict(s *brine.Step) {
	s.Assert(c.held, "a fixed rule holds it")
	s.Equal(c.v.Decision, s.Str("text"))
}

func (c *floorCase) reason(key string) brine.StepFunc {
	return func(s *brine.Step) { s.Equal(c.v.Reason, s.Str(key)) }
}

func (c *floorCase) heldIs(s *brine.Step) {
	s.Equal(c.held, s.Str("held") == "yes")
	if s.Str("held") == "yes" {
		s.Equal(c.v.Decision, model.GateAsk)
	}
}

func changeRows(t *testing.T, ex *brine.ExampleSpec, pin string, withFloor bool) {
	brine.ScenarioRows(t, ex, pin, func(row *brine.RowSpec) *brine.Steps {
		c := &floorCase{action: fix(model.ActFix)}
		steps := brine.NewSteps().
			Given("a fix whose patch changes file {file} with {added} added and {removed} removed line", func(s *brine.Step) {
				c.patch = changePatch(s.Str("file"), s.Int("added"), s.Int("removed"), "")
			}).
			When("the fixed rules judge it", c.judge).
			Then("the verdict is {text}", c.verdict)
		if withFloor {
			steps = steps.And("the verdict is marked as a floor {floor}", func(s *brine.Step) {
				s.Equal(c.v.Floor, s.Str("floor") == "true")
			})
		}
		return steps.And("the reason is {reason}", c.reason("reason"))
	})
}

// TEND-001: Dependency files hold a fix
func TestTEND_001(t *testing.T) { changeRows(t, specs.TEND_001, "8b06", true) }

// TEND-002: A manifest renamed to an ordinary file still holds the fix
func TestTEND_002(t *testing.T) {
	c := &floorCase{action: fix(model.ActFix)}
	brine.Scenario(t, specs.TEND_002, "7301", brine.NewSteps().
		Given("a fix whose patch renames {from} to {to} with no line changed", func(s *brine.Step) {
			c.patch = renamePatch(s.Str("from"), s.Str("to"))
		}).
		When("the fixed rules judge it", c.judge).
		Then("the verdict is {text}", c.verdict).
		And("the reason is {reason}", c.reason("reason")))
}

// TEND-003: Toolchain files hold a fix
func TestTEND_003(t *testing.T) { changeRows(t, specs.TEND_003, "1ad8", false) }

// TEND-004: CI files hold a fix
func TestTEND_004(t *testing.T) { changeRows(t, specs.TEND_004, "f073", false) }

// TEND-005: Deleting a test file
func TestTEND_005(t *testing.T) {
	c := &floorCase{action: fix(model.ActFix)}
	brine.Scenario(t, specs.TEND_005, "2b11", brine.NewSteps().
		Given("a fix whose patch deletes file {file}", func(s *brine.Step) { c.patch = deletePatch(s.Str("file")) }).
		When("the fixed rules judge it", c.judge).
		Then("the verdict is {text}", c.verdict).
		And("the reason is {reason}", c.reason("reason")))
}

// TEND-006: Adding a skip to a test
func TestTEND_006(t *testing.T) {
	c := &floorCase{action: fix(model.ActFix)}
	brine.Scenario(t, specs.TEND_006, "ef3b", brine.NewSteps().
		Given("a fix whose patch adds the line {before}flaky\\{after} to file {file}", func(s *brine.Step) {
			c.patch = addLinePatch(s.Str("file"), unescape(s.Str("before"), "flaky", s.Str("after")))
		}).
		When("the fixed rules judge it", c.judge).
		Then("the verdict is {text}", c.verdict).
		And("the reason is {reason}", c.reason("reason")))
}

// TEND-007: Removing a Go test function
func TestTEND_007(t *testing.T) {
	c := &floorCase{action: fix(model.ActFix)}
	brine.Scenario(t, specs.TEND_007, "1e7c", brine.NewSteps().
		Given("a fix whose patch removes the line {line} from file {file}", func(s *brine.Step) {
			c.patch = removeLinePatch(s.Str("file"), s.Str("line"))
		}).
		When("the fixed rules judge it", c.judge).
		Then("the verdict is {text}", c.verdict).
		And("the reason is {reason}", c.reason("reason")))
}

// TEND-008: Removing a JavaScript test case
func TestTEND_008(t *testing.T) {
	c := &floorCase{action: fix(model.ActFix)}
	brine.Scenario(t, specs.TEND_008, "d0db", brine.NewSteps().
		Given("a fix whose patch removes the line {before}rounds down\\{after} from file {file}", func(s *brine.Step) {
			c.patch = removeLinePatch(s.Str("file"), unescape(s.Str("before"), "rounds down", s.Str("after")))
		}).
		When("the fixed rules judge it", c.judge).
		Then("the verdict is {text}", c.verdict).
		And("the reason is {reason}", c.reason("reason")))
}

// TEND-009: Moving a test file out of the tests
func TestTEND_009(t *testing.T) {
	c := &floorCase{action: fix(model.ActFix)}
	brine.Scenario(t, specs.TEND_009, "ebaf", brine.NewSteps().
		Given("a fix whose patch renames {from} to {to} with no line changed", func(s *brine.Step) {
			c.patch = renamePatch(s.Str("from"), s.Str("to"))
		}).
		When("the fixed rules judge it", c.judge).
		Then("the verdict is {text}", c.verdict).
		And("the reason is {reason}", c.reason("reason")))
}

// TEND-010: The line limit
func TestTEND_010(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_010, "32d3", func(row *brine.RowSpec) *brine.Steps {
		c := &floorCase{action: fix(model.ActFix)}
		return brine.NewSteps().
			Given("a fix whose patch changes file {file} with {added} added and {removed} removed lines", func(s *brine.Step) {
				c.patch = changePatch(s.Str("file"), s.Int("added"), s.Int("removed"), "")
			}).
			When("the fixed rules judge it", c.judge).
			Then("a fixed rule holds it: {held}", c.heldIs).
			And("the reason is {reason}", c.reason("reason"))
	})
}

// TEND-011: Lines count across every file of the fix
func TestTEND_011(t *testing.T) {
	c := &floorCase{action: fix(model.ActFix)}
	brine.Scenario(t, specs.TEND_011, "f5dc", brine.NewSteps().
		Given("a fix whose patch changes file {file} with {added} added and {removed} removed lines", func(s *brine.Step) {
			c.patch = changePatch(s.Str("file"), s.Int("added"), s.Int("removed"), "")
		}).
		And("the same patch changes file {file} with {added} added and {removed} removed lines", func(s *brine.Step) {
			c.patch += changePatch(s.Str("file"), s.Int("added"), s.Int("removed"), "")
		}).
		When("the fixed rules judge it", c.judge).
		Then("the verdict is {text}", c.verdict).
		And("the reason is {reason}", c.reason("reason")))
}

// TEND-012: Unreadable fixes
func TestTEND_012(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_012, "7251", func(row *brine.RowSpec) *brine.Steps {
		c := &floorCase{action: fix(model.ActFix)}
		return brine.NewSteps().
			Given("a fix whose patch is {patch}", func(s *brine.Step) {
				p, ok := unreadable[s.Str("patch")]
				s.Assert(ok, "a patch for "+s.Str("patch"))
				c.patch = p
			}).
			When("the fixed rules judge it", c.judge).
			Then("the verdict is {text}", c.verdict).
			And("the reason is {reason}", c.reason("reason"))
	})
}

// TEND-013: The patch length limit
func TestTEND_013(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_013, "d850", func(row *brine.RowSpec) *brine.Steps {
		c := &floorCase{action: fix(model.ActFix)}
		return brine.NewSteps().
			Given("a fix whose patch changes {lines} lines of file {file} and is {length} characters long", func(s *brine.Step) {
				lines, file, length := s.Int("lines"), s.Str("file"), s.Int("length")
				added, removed := lines-lines/2, lines/2
				base := changePatch(file, added, removed, "")
				c.patch = changePatch(file, added, removed, strings.Repeat("x", length-len(base)))
				s.Equal(len(c.patch), length)
			}).
			When("the fixed rules judge it", c.judge).
			Then("a fixed rule holds it: {held}", c.heldIs).
			And("the reason is {reason}", c.reason("reason"))
	})
}

// TEND-014: A merge of the base that resolves a conflict
func TestTEND_014(t *testing.T) {
	c := &floorCase{}
	brine.Scenario(t, specs.TEND_014, "edc4", brine.NewSteps().
		Given("a {kind} step whose patch changes file {file} with {added} added and {removed} removed line", func(s *brine.Step) {
			c.action = model.TendAction{ID: "a1", Kind: s.Str("kind"), Commit: "c0ffee1", Why: "Merged the base."}
			c.patch = changePatch(s.Str("file"), s.Int("added"), s.Int("removed"), "")
		}).
		When("the fixed rules judge it", c.judge).
		Then("the verdict is {text}", c.verdict).
		And("the reason is {reason}", c.reason("reason")))
}

// TEND-015: Reply stances
func TestTEND_015(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_015, "f485", func(row *brine.RowSpec) *brine.Steps {
		c := &floorCase{}
		return brine.NewSteps().
			Given("a {kind} step with stance {stance}", func(s *brine.Step) {
				c.action = model.TendAction{ID: "a1", Kind: s.Str("kind"), Thread: "T1", Body: "Renamed it.", Stance: s.Str("stance"), Why: "w"}
			}).
			When("the fixed rules judge it", c.judge).
			Then("a fixed rule holds it: {held}", c.heldIs).
			And("the reason is {reason}", c.reason("reason"))
	})
}

// classifierReplies maps TEND-020's replies to what the classifier session
// returns.
var classifierReplies = map[string]struct {
	text string
	err  error
}{
	"text, then a JSON object with decision auto and reason a rename": {text: "This is a rename the reviewer asked for.\n{\"decision\": \"auto\", \"reason\": \"a rename\"}"},
	"a JSON object with decision auto and no reason":                  {text: `{"decision": "auto"}`},
	"a JSON object with decision ask and reason changes behaviour":    {text: `{"decision": "ask", "reason": "changes behaviour"}`},
	"a JSON object with decision ask and no reason":                   {text: `{"decision": "ask"}`},
	"the plain text sure, go ahead":                                   {text: "sure, go ahead"},
	"a JSON object with decision yes":                                 {text: `{"decision": "yes"}`},
	"an error agent died":                                             {err: errors.New("agent died")},
}

// TEND-020: The classifier's answer
func TestTEND_020(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_020, "48eb", func(row *brine.RowSpec) *brine.Steps {
		var (
			a     = fix(model.ActFix)
			patch string
			run   func(context.Context, string) (string, error)
			v     model.Verdict
		)
		return brine.NewSteps().
			Given("a fix of {changed} changed lines in file {file}", func(s *brine.Step) {
				n := s.Int("changed")
				patch = changePatch(s.Str("file"), n-n/2, n/2, "")
			}).
			And("the classifier replies {reply}", func(s *brine.Step) {
				r, ok := classifierReplies[s.Str("reply")]
				s.Assert(ok, "a scripted reply for "+s.Str("reply"))
				run = func(context.Context, string) (string, error) { return r.text, r.err }
			}).
			When("the classifier judges it", func(s *brine.Step) {
				v = tend.Classify(context.Background(), run, a, patch, "")
			}).
			Then("the verdict is {decision}", func(s *brine.Step) { s.Equal(v.Decision, s.Str("decision")) }).
			And("the reason is {reason}", func(s *brine.Step) { s.Equal(v.Reason, s.Str("reason")) })
	})
}

// TEND-021: The classifier's prompt carries the real patch
func TestTEND_021(t *testing.T) {
	var (
		a      = fix(model.ActFix)
		patch  string
		prompt string
	)
	brine.Scenario(t, specs.TEND_021, "833f", brine.NewSteps().
		Given("a fix whose patch changes file {file} with {added} added and {removed} removed line", func(s *brine.Step) {
			patch = changePatch(s.Str("file"), s.Int("added"), s.Int("removed"), "")
		}).
		When("the classifier prompt is made for it", func(s *brine.Step) { prompt = tend.GatePrompt(a, patch, "") }).
		Then("the prompt starts with {text}", func(s *brine.Step) {
			s.Assert(strings.HasPrefix(prompt, s.Str("text")), "the prompt starts with "+s.Str("text"))
		}).
		And("the prompt contains {contains}", func(s *brine.Step) { s.Contains(prompt, s.Str("contains")) }))
}

// flaws maps TEND-043's flaws to the steps that carry them.
var flaws = map[string][]model.TendAction{
	"a step of kind deploy":                     {{ID: "a1", Kind: "deploy", Why: "w"}},
	"a reply on thread T9":                      {{ID: "a1", Kind: model.ActReply, Thread: "T9", Body: "Done.", Stance: "informs", Why: "w"}},
	"a fix with no commit":                      {{ID: "a1", Kind: model.ActFix, Threads: []string{"T1"}, Why: "w"}},
	"a fix whose commit zzz is not on the head": {{ID: "a1", Kind: model.ActFix, Commit: "zzz", Threads: []string{"T1"}, Why: "w"}},
	"a fix that answers no thread or check":     {{ID: "a1", Kind: model.ActFix, Commit: "c0ffee1", Why: "w"}},
	"two steps with the id a1": {
		{ID: "a1", Kind: model.ActReply, Thread: "T1", Body: "Noted.", Stance: "informs", Why: "w"},
		{ID: "a1", Kind: model.ActReply, Thread: "T2", Body: "Noted.", Stance: "informs", Why: "w"},
	},
	"a reply with an empty body": {{ID: "a1", Kind: model.ActReply, Thread: "T1", Stance: "informs", Why: "w"}},
	"a reply with no stance":     {{ID: "a1", Kind: model.ActReply, Thread: "T1", Body: "Noted.", Why: "w"}},
	"a re-run of check C9":       {{ID: "a1", Kind: model.ActRerun, Checks: []string{"C9"}, Why: "w"}},
	"a fix for finding d9":       {{ID: "a1", Kind: model.ActFix, Commit: "c0ffee1", Tasks: []string{"d9"}, Why: "w"}},
}

// TEND-043: Plan problems
func TestTEND_043(t *testing.T) {
	brine.ScenarioRows(t, specs.TEND_043, "bdfc", func(row *brine.RowSpec) *brine.Steps {
		var (
			threads, checks, tasks map[string]bool
			plan                   = &model.TendPlan{Summary: "What the agent did."}
			problems               []string
		)
		onTop := func(sha string) bool { return sha != "zzz" }
		return brine.NewSteps().
			Given("a plan with threads {t1} and {t2}, check {check} and finding {finding}", func(s *brine.Step) {
				threads = map[string]bool{s.Str("t1"): true, s.Str("t2"): true}
				checks = map[string]bool{s.Str("check"): true}
				tasks = map[string]bool{s.Str("finding"): true}
			}).
			And("{flaw}", func(s *brine.Step) {
				acts, ok := flaws[s.Str("flaw")]
				s.Assert(ok, "steps for "+s.Str("flaw"))
				plan.Actions = acts
			}).
			When("the plan is checked", func(s *brine.Step) { problems = tend.Validate(plan, threads, checks, tasks, onTop) }).
			Then("there is {count} problem and it mentions {word}", func(s *brine.Step) {
				s.Equal(len(problems), s.Int("count"))
				s.Contains(strings.Join(problems, "\n"), s.Str("word"))
			})
	})
}

// TEND-044: A plan in a Markdown code fence is read
func TestTEND_044(t *testing.T) {
	var (
		text string
		plan *model.TendPlan
		err  error
	)
	brine.Scenario(t, specs.TEND_044, "0346", brine.NewSteps().
		Given("plan text {open} then a plan with summary {summary} then {close}", func(s *brine.Step) {
			text = s.Str("open") + "\n" + fmt.Sprintf(`{"summary": %q, "actions": []}`, s.Str("summary")) + "\n" + s.Str("close") + "\n"
		}).
		When("it is read", func(s *brine.Step) { plan, err = tend.Parse([]byte(text)) }).
		Then("the plan's summary is {summary}", func(s *brine.Step) {
			s.NoError(err)
			if plan != nil {
				s.Equal(plan.Summary, s.Str("summary"))
			}
		}))
}

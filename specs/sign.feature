Feature: Deciding, signing and re-reading a review
  Prefix: SIGN
  Once the agent has read a pull request, the reviewer answers its decisions and signs one GitHub review.
  Approve opens only when nothing is left unanswered, blocking or waiting on the author.
  The review posts against the commit that was read, with inline comments and an optional receipt of what the reviewer read.
  After the author pushes, the pull request is read again and the answers that still fit carry over.

  Terms:
    ready review: a review of another author's pull request whose reading finished, with a brief, at a known read commit
    three-way decision: a decision with options "block" (effect blocking), "accept" (effect accept) and "ask" (effect ask), each with its own draft comment
    lock: a reason Approve is refused, with the decision it leads to
    receipt: the "How this was reviewed" table of sections, changed lines, who covered them and the reviewer's time
    lane: where a review sits in the queue: "judgment", "skim", "clear", "reading", "failed" or "done"

  Rule: R1 Approve is locked while any decision is unanswered, and the lock leads to the first unanswered one
    Always: an answer naming an option the decision does not offer counts as unanswered

    @SIGN-001 @unit
    Scenario Outline: Unanswered decisions lock Approve
      Given a ready review whose brief has three-way decisions "d1", "d2" and "d3"
      And the reviewer answered <answered>
      When the draft is composed
      Then the locks are <locks>
      And the first lock leads to decision <leads>
      And the suggested verdict is <event>
      Examples:
        | row | answered                         | locks                      | leads | event     |
        | a   | "nothing"                        | "3 decisions not answered" | "d1"  | "COMMENT" |
        | b   | "d1 accept, d2 accept"           | "1 decision not answered"  | "d3"  | "COMMENT" |
        | c   | "d1 accept, d2 accept, d3 retry" | "1 decision not answered"  | "d3"  | "COMMENT" |

    @SIGN-002 @unit
    Example: Every decision accepted opens Approve
      Given a ready review whose brief has three-way decisions "d1", "d2" and "d3"
      And the reviewer answered "accept" on all three
      When the draft is composed
      Then there are 0 locks
      And the suggested verdict is "APPROVE"

  Rule: R2 Approve is locked while any decision is answered blocking, and the suggested verdict is to request changes

    @SIGN-003 @unit
    Example: One blocking answer
      Given a ready review whose brief has three-way decisions "d1", "d2" and "d3"
      And the reviewer answered "d1 block, d2 accept, d3 accept"
      When the draft is composed
      Then the locks are "1 decision you marked blocking"
      And the first lock leads to decision "d1"
      And the suggested verdict is "REQUEST_CHANGES"

    @SIGN-004 @unit
    Example: Blocking outranks an open question in the verdict
      Given a ready review whose brief has three-way decisions "d1", "d2" and "d3"
      And the reviewer answered "d1 ask, d2 block, d3 block"
      When the draft is composed
      Then the locks are "2 decisions you marked blocking; 1 question waiting on the author"
      And the suggested verdict is "REQUEST_CHANGES"

  Rule: R3 Approve is locked while a question waits on the author, and the suggested verdict is a comment

    @SIGN-005 @unit
    Example: One question for the author
      Given a ready review whose brief has three-way decisions "d1", "d2" and "d3"
      And the reviewer answered "d1 accept, d2 ask, d3 accept"
      When the draft is composed
      Then the locks are "1 question waiting on the author"
      And the first lock leads to decision "d2"
      And the suggested verdict is "COMMENT"

  Rule: R4 Posting refuses Approve while anything locks it, whatever the caller sends
    Always: a verdict other than "APPROVE", "REQUEST_CHANGES" or "COMMENT" is refused
    Not: a refused post reaches GitHub

    @SIGN-006 @unit
    Example: Approve with an unanswered decision
      Given a ready review whose brief has three-way decisions "d1", "d2" and "d3"
      And the reviewer answered "d1 accept, d2 accept"
      When the reviewer posts with verdict "APPROVE"
      Then the post fails with "Approve is locked: 1 decision not answered"
      And GitHub received 0 reviews

    @SIGN-007 @unit
    Example: Approve with a blocking answer and a question
      Given a ready review whose brief has three-way decisions "d1", "d2" and "d3"
      And the reviewer answered "d1 block, d2 ask, d3 accept"
      When the reviewer posts with verdict "APPROVE"
      Then the post fails with "Approve is locked: 1 decision you marked blocking, 1 question waiting on the author"

    @SIGN-008 @unit
    Example: An unknown verdict
      Given a ready review whose brief has three-way decisions "d1", "d2" and "d3"
      And the reviewer answered "accept" on all three
      When the reviewer posts with verdict "MERGE"
      Then the post fails with "unknown verdict"

    @SIGN-009 @unit
    Example: A review whose reading has not finished
      Given a review of "acme/api#7" whose first reading has not finished
      When the reviewer composes or posts it
      Then both fail with "this review is not ready yet"

  Rule: R5 Each answered decision drafts one comment, labelled by its effect, in the reviewer's edited words or else the option's draft
    Always: a blocking answer is labelled "Blocking", a question "Question", an accept "Note"
    Always: an answer whose comment and option draft are both empty drafts no comment
    Always: the review summary starts empty, for the reviewer's own words

    @SIGN-010 @unit
    Scenario Outline: The draft comment for an answer
      Given a ready review with a three-way decision "d1" anchored at "src/a.go" line 12, where "block" drafts "Retries are unsafe." and "accept" drafts ""
      And the reviewer answered "d1" with option <option> and comment <edited>
      When the draft is composed
      Then the draft has <count> comments
      And the comment for "d1" is labelled <label> with body <body>
      Examples:
        | row | option   | edited              | count | label      | body                  |
        | a   | "block"  | ""                  | 1     | "Blocking" | "Retries are unsafe." |
        | b   | "block"  | "Please add a key." | 1     | "Blocking" | "Please add a key."   |
        | c   | "accept" | "Fine for now."     | 1     | "Note"     | "Fine for now."       |
        | d   | "accept" | ""                  | 0     | "none"     | ""                    |

    @SIGN-011 @unit
    Example: The summary starts empty
      Given a ready review whose diff adds lines 1 to 30 of "src/a.go", with three-way decisions "d1", "d2" and "d3" anchored at "src/a.go" lines 5, 10 and 15
      And the reviewer answered "d1 block, d2 accept, d3 accept"
      When the draft is composed
      Then the draft body is ""
      And every draft comment is inline "true"

  Rule: R6 A comment says whose standard it rests on: the repository's convention, the reviewer's preference, or the reviewer's standard

    @SIGN-012 @unit
    Scenario Outline: The standard behind a comment
      Given a ready review whose diff adds lines 10 to 20 of "src/a.go", with a three-way decision "d1" raised by <raised> and anchored at "src/a.go" line 12
      And the reviewer answered "d1" with option "block"
      When the draft is composed and posted as "REQUEST_CHANGES"
      Then the comment for "d1" rests on <standard>
      And the posted inline comment begins <prefix>
      Examples:
        | row | raised                                | standard          | prefix                             |
        | a   | "the repository's conventions (repo)" | "repo convention" | "**Blocking · repo convention.** " |
        | b   | "rule R03 with severity note"         | "my preference"   | "**Blocking · my preference.** "   |
        | c   | "rule R07 with severity blocking"     | "my standard"     | "**Blocking · my standard.** "     |
        | d   | "no rule"                             | ""                | "**Blocking.** "                   |

  Rule: R7 A blocking comment carries the first failing probe of its decision, so the author can rerun it

    @SIGN-013 @unit
    Example: A failing probe goes with the blocking comment
      Given a ready review with a three-way decision "d1" whose evidence has a probe "Duplicate on timeout" with code "run()" and output "2 deliveries" that failed
      And the reviewer answered "d1" with option "block"
      When the draft is composed
      Then the comment for "d1" contains a folded section titled "Failing probe: Duplicate on timeout"
      And the comment for "d1" contains "2 deliveries"

    @SIGN-014 @unit
    Example: A question does not carry the probe
      Given a ready review with a three-way decision "d1" whose evidence has a probe "Duplicate on timeout" with code "run()" and output "2 deliveries" that failed
      And the reviewer answered "d1" with option "ask"
      When the draft is composed
      Then the comment for "d1" does not contain "Failing probe"

  Rule: R8 The review posts as one GitHub review, attached to the commit that was read, with comments inline where their line is in the diff
    Always: an inline comment sits on the new side ("RIGHT") of its file at its anchor line
    Always: a comment whose line is not an added or kept line of the diff goes at the top of the review body, with its label
    Always: comments with an empty body are left out
    Not: the review attaches to a head the author pushed after the reading

    @SIGN-015 @unit
    Example: Inline and folded comments
      Given a ready review of "acme/api#7" read at commit "aaa111", whose diff adds lines 10 to 20 of "src/a.go"
      And a "block" answer on a decision raised by no rule, anchored at "src/a.go" line 12, drafting "Retries are unsafe."
      And an "ask" answer on a decision anchored at "src/other.go" line 5 drafting "Is this used?"
      When the reviewer posts "REQUEST_CHANGES" with summary "Close." and the drafted comments
      Then GitHub received a review with event "REQUEST_CHANGES" on commit "aaa111"
      And it has 1 inline comment, at "src/a.go" line 12 on side "RIGHT" with body "**Blocking.** Retries are unsafe."
      And its body is "**Question.** Is this used?", a blank line, then "Close."

    @SIGN-016 @unit
    Example: The review attaches to the read commit after the author pushed
      Given a ready review of "acme/api#7" read at commit "aaa111" whose every decision is accepted
      And GitHub now reports head "bbb222" for "acme/api#7" and the new reading has not finished
      When the draft is composed
      Then the warnings include "The author has pushed since this was read. The review would attach to the commit that was read."
      And posting "APPROVE" sends a review on commit "aaa111"

    @SIGN-017 @unit
    Example: The reviewer's free note posts with the review
      Given a ready review whose diff adds lines 1 to 30 of "src/a.go" and whose every decision is accepted
      And the reviewer added a note "Nice cleanup." at "src/a.go" line 4
      When the draft is composed
      Then the draft has a comment labelled "Note" at "src/a.go" line 4 with body "Nice cleanup."
      And that comment is inline "true"

  Rule: R9 A comment or request for changes with nothing in it is refused, while a bare Approve posts

    @SIGN-018 @unit
    Example: An empty comment review
      Given a ready review whose brief has three-way decisions "d1", "d2" and "d3"
      And the reviewer answered "d1 ask, d2 accept, d3 accept"
      When the reviewer posts "COMMENT" with an empty summary and no comments
      Then the post fails with "there is nothing to post: add a comment or answer a decision"

    @SIGN-019 @unit
    Example: A bare Approve
      Given a ready review whose brief has three-way decisions "d1", "d2" and "d3"
      And the reviewer answered "accept" on all three
      When the reviewer posts "APPROVE" with an empty summary and no comments
      Then GitHub received a review with event "APPROVE" and body ""

  Rule: R10 The receipt says, for each section, who covered it: the reviewer, or the agent's proof and how far the reviewer checked it
    Always: a section's time includes the time on the decisions in it
    Always: the receipt closes with the agent that prepared it and the count of claims by status

    @SIGN-020 @unit
    Scenario Outline: Who covered a section
      Given a ready review with a <kind> section "s1"
      And the reviewer spent <seconds> seconds on it and <audited> spot-checked it
      When the draft is composed
      Then the receipt says "s1" is covered by <covered>
      Examples:
        | row | kind         | seconds | audited | covered                             |
        | a   | "judgment"   | 40      | "not"   | "read by me"                        |
        | b   | "judgment"   | 0       | "not"   | "not opened"                        |
        | c   | "mechanical" | 0       | "has"   | "agent's proof, spot-checked by me" |
        | d   | "skim"       | 15      | "not"   | "agent's proof, skimmed by me"      |
        | e   | "skim"       | 0       | "not"   | "agent's proof, not read by me"     |

    @SIGN-021 @unit
    Example: Time on a decision counts toward its section
      Given a ready review with a judgment section "s1" titled "The retry loop" of 24 changed lines, and a decision "d1" in it
      And the reviewer spent 30 seconds on "s1" and 45 seconds on "d1"
      When the draft is composed
      Then the receipt line for "s1" has 75 seconds
      And the receipt markdown contains "| The retry loop | 24 | read by me | 1:15 |"

    @SIGN-022 @unit
    Example: The receipt's closing line
      Given a ready review prepared by agent "Claude Code" on model "opus" whose brief has 2 proved claims and 1 contradicted claim
      When the draft is composed
      Then the receipt markdown starts with a folded section titled "How this was reviewed"
      And it contains "Prepared with Claude Code (opus) through [Docket](https://github.com/devenjarvis/docket). Claims checked: 2 proved, 1 contradicted."

  Rule: R11 The receipt goes at the end of the posted body only when the reviewer includes it

    @SIGN-023 @unit
    Scenario Outline: Including the receipt
      Given a ready review whose every decision is accepted
      When the reviewer posts "APPROVE" with summary "LGTM" and receipt <receipt>
      Then the posted body is <body>
      Examples:
        | row | receipt | body                                                     |
        | a   | "on"    | "LGTM followed by a blank line and the receipt markdown" |
        | b   | "off"   | "LGTM"                                                   |

  Rule: R12 The draft warns about what the reviewer took on trust, without locking Approve

    @SIGN-024 @unit
    Example: Mechanical sections nobody spot-checked
      Given a ready review with mechanical sections "s4" and "s5", neither spot-checked, and every decision accepted
      When the draft is composed
      Then the warnings include "2 mechanical sections taken on the agent's proof alone: spot-check one hunk to keep the proof honest"
      And that warning leads to section "s4"
      And there are 0 locks

    @SIGN-025 @unit
    Example: One spot-check clears the warning
      Given a ready review with mechanical sections "s4" and "s5" and every decision accepted
      And the reviewer spot-checked "s5"
      When the draft is composed
      Then the warnings do not include "mechanical"

    @SIGN-026 @unit
    Example: Risks nothing looked at
      Given a ready review whose brief lists as uncovered "lease expiry mid-retry" and "load on endpoints"
      When the draft is composed
      Then the warnings include "Nothing looked at: lease expiry mid-retry; load on endpoints"

  Rule: R13 A posted review is marked "posted" with its verdict, link and commit, and changing an answer afterwards makes it "ready" again

    @SIGN-027 @unit
    Example: Posting marks the review
      Given a ready review of "acme/api#7" read at commit "aaa111" whose every decision is accepted
      When the reviewer posts "APPROVE" and GitHub answers with link "https://github.com/acme/api/pull/7#r1"
      Then the review's status is "posted"
      And it records verdict "APPROVE", link "https://github.com/acme/api/pull/7#r1" and commit "aaa111"
      And its queue lane is "done"

    @SIGN-028 @unit
    Example: Changing an answer after posting
      Given a review of "acme/api#7" that was posted
      When the reviewer answers decision "d1" with option "block"
      Then the review's status is "ready"

    @SIGN-029 @unit
    Example: A failed post leaves the review as it was
      Given a ready review whose every decision is accepted
      And GitHub refuses the review with "422 Unprocessable Entity"
      When the reviewer posts "APPROVE"
      Then the post fails with "422 Unprocessable Entity"
      And the review's status is "ready"

  Rule: R14 Posting a review records the areas of the repository the reviewer read, in their map
    Always: a section counts as read when it is a judgment section, the reviewer spent time on it, or they spot-checked it
    Always: an area is the top-level directory, or the first two levels under src, internal, pkg, lib, app, apps, packages, services or cmd

    @SIGN-030 @unit
    Example: Read and skipped sections
      Given a ready review of "acme/api#7" with a judgment section on "src/delivery/deliver.ts", an unread skim section on "web/dash.tsx", and a spot-checked mechanical section on "README.md"
      And the reviewer's map has no entry for "acme/api"
      When the reviewer posts "COMMENT" with summary "Thanks."
      Then the map of "acme/api" has areas "(root), src/delivery"
      And area "src/delivery" has 1 review

    @SIGN-031 @unit
    Scenario Outline: The area a file belongs to
      Given the file <path>
      When its area is named
      Then the area is <area>
      Examples:
        | row | path                       | area           |
        | a   | "README.md"                | "(root)"       |
        | b   | "src/delivery/deliver.ts"  | "src/delivery" |
        | c   | "internal/main.go"         | "internal"     |
        | d   | "web/dashboard/Failed.tsx" | "web"          |
        | e   | "cmd/docket/main.go"       | "cmd/docket"   |

  Rule: R15 When the author pushes, the pull request is read again and the review leaves "posted"
    Always: until the new reading finishes, the queue says the pull request was pushed since it was read
    Always: the agent reading the new head is handed the earlier brief and answers

    @SIGN-032 @unit
    Example: A push queues a new reading
      Given a review of "acme/api#7" read at commit "aaa111" and posted
      When GitHub next reports head "bbb222" for "acme/api#7"
      Then the review's status becomes "queued" and its posted record is cleared
      And its queue row says pushed "true"

    @SIGN-033 @unit
    Example: The earlier reading goes to the agent
      Given a ready review of "acme/api#7" read at commit "aaa111" with decision "d1" answered "block"
      When GitHub next reports head "bbb222" and the agent reads it
      Then the agent's workspace has "previous.json" holding the earlier brief and the answer "block" for "d1"

    @SIGN-034 @unit
    Example: The same head is not read again
      Given a ready review of "acme/api#7" read at commit "aaa111" with decision "d1" answered "block"
      When GitHub next reports head "aaa111" for "acme/api#7"
      Then the review's status stays "ready"

  Rule: R16 A new reading carries over each answer whose decision still stands and still offers the chosen option, and drops the rest
    Always: a manual re-read keeps answers the same way
    Not: an answer survives for a decision the new brief no longer has

    @SIGN-035 @unit
    Example: Answers that still stand carry over
      Given a ready review of "acme/api#7" read at commit "aaa111" with "d1" answered "block" with comment "Please add a key.", "d2" answered "ask" and "d3" answered "accept"
      When the author pushes "bbb222" and the new brief has three-way decision "d1", decision "d2" offering only "fix" and "skip", and a new decision "d4"
      Then the review is "ready" at commit "bbb222"
      And its answers are "d1 block"
      And the answer for "d1" keeps comment "Please add a key."

    @SIGN-036 @unit
    Example: What changed since the last reading
      Given a ready review of "acme/api#7" read at commit "aaa111" with decisions "d1" and "d2"
      When the author pushes "bbb222" and the new brief says since the last reading "Adds an idempotency key", resolved "d1" and new "d4"
      Then the review's what-changed summary is "Adds an idempotency key"
      And it lists resolved "d1" and new "d4"
      And its queue row says re-read "true"

    @SIGN-037 @unit
    Example: Reread by hand keeps answers
      Given a ready review of "acme/api#7" with "d1" answered "block"
      When the reviewer asks to read it again and the new brief still has three-way decision "d1"
      Then the review is "ready" with answer "block" for "d1"

  Rule: R17 A review moves through "queued", "reading", then "ready" or "failed", and "posted"; its queue lane follows
    Always: a reading that was under way when Docket last quit starts over as "queued"
    Always: a reading that failed before any brief was written is tried again at the next sync

    @SIGN-038 @unit
    Scenario Outline: The lane of a review
      Given a review with status <status>, <decisions> decisions and <need> changed lines in judgment sections
      When the queue is listed
      Then its lane is <lane>
      Examples:
        | row | status    | decisions | need | lane       |
        | a   | "queued"  | 0         | 0    | "reading"  |
        | b   | "reading" | 0         | 0    | "reading"  |
        | c   | "failed"  | 0         | 0    | "failed"   |
        | d   | "posted"  | 2         | 40   | "done"     |
        | e   | "ready"   | 2         | 40   | "judgment" |
        | f   | "ready"   | 0         | 40   | "skim"     |
        | g   | "ready"   | 0         | 0    | "clear"    |

    @SIGN-039 @unit
    Example: The queue leads with the lane that needs judgment
      Given ready reviews "acme/a#1" in lane "clear", "acme/b#2" in lane "judgment" and "acme/c#3" in lane "skim", and "acme/d#4" posted
      When the queue is listed
      Then the order is "acme/b#2, acme/c#3, acme/a#1, acme/d#4"

    @SIGN-040 @unit
    Example: A reading cut off by quitting starts over
      Given Docket's saved state has review "acme/api#7" with status "reading" and activity "Running the tests"
      When Docket starts again
      Then the review's status is "queued" and its activity is ""

    @SIGN-041 @unit
    Example: A failed first reading is retried at the next sync
      Given review "acme/api#7" failed with "could not check out the pull request" before any brief
      When GitHub next reports it waiting on the reviewer
      Then the review's status becomes "queued" and its error is ""

  Rule: R18 Every change to a review tells each open window to fetch it again

    @SIGN-042 @unit
    Example: Answering a decision sends an event
      Given a window subscribed to events and a ready review of "acme/api#7"
      When the reviewer answers decision "d1" with option "accept"
      Then the window hears an event of type "review" for key "acme/api#7"

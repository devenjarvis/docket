Feature: The inbox
  Prefix: INBOX
  Reviews you were asked for and your own pull requests share two lists: Needs you, sorted by what to do first, and Waiting on others. Reviews you posted are under Posted.
  Each row has one button, the thing to do, and a "why" line. On a review, the why line is the agent's call: its own sentence on what you need to do and why.
  A snoozed row waits with the others until the pull request has new commits or comments.

  Terms:
    group: where a row sits, by its band id: "needs-you" (Needs you), "waiting" (Waiting on others), "done" (Posted)
    review: a pull request whose review was requested of you, as Docket's summary of its read
    lane: where the read of a review stands: "judgment" (it has questions), "skim" (behaviour changes but nothing to decide), "clear" (nothing to decide), "reading", "failed" or "done" (you posted it)
    pull request of mine: one of your own open pull requests, with its blockers in the order GitHub's state gives them
    blocker on me: a reason my pull request cannot merge whose next move is mine
    minutes: the row's estimate of your time, used to order rows
    call why: the agent's one sentence, in the brief, on what the reviewer needs to do and why
    the inbox is built: the rows are made from the reviews, my pull requests and the snoozes, at a given moment

  Rule: R1 A review with questions you have not all answered needs you, and its why line is the agent's call why
    Always: the button is "Review"

    @INBOX-001 @unit
    Scenario Outline: Questions left on a review
      Given a review by "ana" in lane "judgment" with <decisions> questions, <answered> of them answered, an estimate of 18 minutes and the call why "Three questions, and the migration is one-way."
      When the inbox is built
      Then its row is in "needs-you"
      And its button is "Review"
      And it takes 18 minutes
      And its why line is "Three questions, and the migration is one-way."
      Examples:
        | row | decisions | answered |
        | a   | 3         | 0        |
        | b   | 3         | 1        |

  Rule: R2 A review whose questions are all answered only needs posting, or a look over what the author changed since you answered
    Always: a re-read takes between 2 and 5 minutes, whatever the read's estimate

    @INBOX-003 @unit
    Example: Every question answered
      Given a review by "chen" in lane "judgment" with 2 questions, both answered, and an estimate of 9 minutes
      When the inbox is built
      Then its row is in "needs-you"
      And its button is "Post"
      And it takes 1 minutes
      And its why line is "You've answered every question. It only needs posting."

    @INBOX-004 @unit
    Scenario Outline: A re-read after the author pushed, with the answers carried over
      Given a review by "dmitri" in lane "judgment" with 2 questions, both answered, and an estimate of <estimate> minutes
      And the read is a re-read after "dmitri" pushed
      When the inbox is built
      Then its row is in "needs-you"
      And its button is "Re-review"
      And it takes <minutes> minutes
      And its why line is "dmitri pushed changes and your answers still apply. Look over what changed, then post."
      Examples:
        | row | estimate | minutes |
        | a   | 1        | 2       |
        | b   | 2        | 2       |
        | c   | 5        | 5       |
        | d   | 9        | 5       |

  Rule: R3 A review with nothing to decide needs you too: it offers Approve when the agent's call is approve, and Read otherwise
    Not: a review with a high risk offers Approve

    @INBOX-005 @unit
    Scenario Outline: Nothing to decide
      Given a review by "ben" in lane <lane> with no questions, an estimate of 2 minutes, the call <call> and the call why <why>
      When the inbox is built
      Then its row is in "needs-you"
      And its button is <action>
      And it takes 2 minutes
      And its why line is <why>
      Examples:
        | row | lane    | call        | action    | why                                               |
        | a   | "skim"  | "needs-you" | "Read"    | "Nothing to decide, but read the new retry loop." |
        | b   | "clear" | "approve"   | "Approve" | "Every claim checked out and the tests cover it." |
        | c   | "clear" | "needs-you" | "Read"    | "Checks out, but the description promises more."  |

  Rule: R4 Claims in the description that did not hold up lead the why line

    @INBOX-006 @unit
    Scenario Outline: Contradicted claims
      Given a review by "ben" in lane "clear" with no questions, <contradicted> contradicted claims and the call why "Small and well tested."
      When the inbox is built
      Then its why line is <why>
      Examples:
        | row | contradicted | why                                                                    |
        | a   | 1            | "One claim in the description didn't hold up. Small and well tested."  |
        | b   | 2            | "Two claims in the description didn't hold up. Small and well tested." |

  Rule: R5 A review being read, or one the agent failed to read, waits on others; a review you posted is under Posted
    Always: a row being read is marked live and its button is "Open"

    @INBOX-007 @unit
    Example: Being read
      Given a review by "chen" in lane "reading"
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Reading"
      And it is live "yes"
      And its button is "Open"
      And its why line is "Your agent is reading it. It comes back here when it's done."

    @INBOX-008 @unit
    Example: Being read again after the author pushed
      Given a review by "chen" in lane "reading" whose author pushed since the last read
      When the inbox is built
      Then its why line is "chen pushed since your agent read it, so it's reading it again."

    @INBOX-009 @unit
    Example: The agent failed to read it
      Given a review by "ben" in lane "failed" whose error has the line "agent exited" and then the line "stack"
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Couldn't read"
      And its why line is "agent exited"

    @INBOX-010 @unit
    Example: The agent failed to read it, and said nothing
      Given a review by "ben" in lane "failed" with no error text
      When the inbox is built
      Then its why line is "Your agent could not read it."

    @INBOX-011 @unit
    Example: A review you posted
      Given a review by "ana" in lane "done"
      When the inbox is built
      Then its row is in "done"
      And its button is "Open"
      And its why line is "You posted your review."

  Rule: R6 A pull request of mine that is approved with every check passing needs me to merge it, unless auto-merge is on

    @INBOX-012 @unit
    Example: Ready to merge
      Given a pull request of mine that is ready to merge
      When the inbox is built
      Then its row is in "needs-you"
      And its button is "Merge"
      And it takes 1 minutes
      And its why line is "Approved, and every check passes."

    @INBOX-013 @unit
    Example: Ready, with auto-merge on
      Given a pull request of mine that is ready to merge with auto-merge set to "SQUASH"
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Merging"
      And its button is "Open"
      And its why line is "Auto-merge is on, so GitHub will merge it."

  Rule: R8 A pull request of mine with a blocker on me needs me, and its button and why line follow the first such blocker

    @INBOX-016 @unit
    Scenario Outline: The first blocker on me
      Given a pull request of mine against "main" whose first blocker on me is <kind> with text <text>
      When the inbox is built
      Then its row is in <group>
      And its button is <action>
      And it takes <minutes> minutes
      And its why line is <why>
      Examples:
        | row | kind                 | text                                       | group       | action          | minutes | why                                                         |
        | a   | "draft"              | "It is a draft: mark it ready for review." | "needs-you" | "Mark ready"    | 1       | "It's still a draft."                                       |
        | b   | "behind"             | "The branch is behind its base."           | "needs-you" | "Update branch" | 1       | "It's behind main, and the repository wants it up to date." |
        | c   | "unresolved-threads" | "2 unresolved threads wait on your reply." | "needs-you" | "Reply"         | 2       | "2 unresolved threads wait on your reply."                  |
        | d   | "checks-failing"     | "1 check failing."                         | "needs-you" | "Fix checks"    | 5       | "1 check failing."                                          |
        | e   | "conflicts"          | "It conflicts with the base branch."       | "needs-you" | "Fix conflicts" | 10      | "It conflicts with main."                                   |

    @INBOX-017 @unit
    Example: Failing checks are counted
      Given a pull request of mine whose first blocker on me is "checks-failing"
      And its checks are one "FAILURE", one "TIMED_OUT" and one "SUCCESS"
      When the inbox is built
      Then its why line is "Two checks are failing."

    @INBOX-018 @unit
    Example: Requested changes name the latest reviewer who asked
      Given a pull request of mine whose first blocker on me is "changes-requested"
      And "ana" approved it 2 hours ago and "ben" requested changes 1 hour ago
      When the inbox is built
      Then its row is in "needs-you"
      And its button is "Respond"
      And it takes 5 minutes
      And the person waiting is "ben"
      And its why line is "ben asked for changes."

  Rule: R9 A pull request of mine with nothing on me waits on others, and says what it waits for
    Always: its button is "Open"

    @INBOX-019 @unit
    Scenario Outline: What it waits on
      Given a pull request of mine updated 1 hour ago whose first blocker is <kind>, not on me, with text "1 check still running."
      And its requested reviewers are <asked>
      When the inbox is built
      Then its row is in "waiting"
      And its status is <status>
      And its why line is <why>
      Examples:
        | row | kind              | asked      | status               | why                          |
        | a   | "checks-pending"  | ""         | "Checks running"     | "1 check still running."     |
        | b   | "review-required" | ""         | "Waiting for review" | "Needs an approving review." |
        | c   | "review-required" | "ana, ben" | "Waiting for review" | "Asked ana, ben."            |

    @INBOX-020 @unit
    Example: No blockers known yet
      Given a pull request of mine with no blockers that is not ready to merge
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Waiting"
      And its why line is "GitHub hasn't said what it's waiting on yet."

    @INBOX-021 @unit
    Example: The agent is working on it
      Given a pull request of mine whose first blocker on me is "checks-failing"
      And the agent is running on it, started by "1 check failing."
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Agent working"
      And it is live "yes"
      And its why line is "Your agent is working on it: 1 check failing."

  Rule: R13 The groups show in order: Needs you, Waiting on others, Posted

    @INBOX-031 @unit
    Example: One row in each group
      Given a review by "ana" in lane "done"
      And a review by "chen" in lane "reading"
      And a review by "dmitri" in lane "judgment" with 1 question, none answered
      When the inbox is built
      Then the groups of the rows, in order, are "needs-you, waiting, done"

  Rule: R14 Inside Needs you, a row that finishes on your move comes first, then the shortest, then the oldest
    Always: the rows that finish on your move are Merge, Post and Re-review
    Not: a review moves up for who wrote it or how long it has waited

    @INBOX-032 @unit
    Example: The mixed order of a busy inbox
      Given a review "o/r#1" by "ana" in lane "judgment" with 3 questions, none answered, 18 minutes, found 2 hours ago
      And a review "o/r#2" by "ben" in lane "clear" with no questions, 2 minutes, found 1 hour ago
      And a review "o/r#3" by "chen" in lane "judgment" with 2 questions, both answered, found 3 hours ago
      And a review "o/r#4" by "dmitri" in lane "judgment" with 1 question, none answered, 6 minutes, found 50 hours ago
      And a pull request of mine "o/r#10" that is ready to merge, updated 1 hour ago
      And a pull request of mine "o/r#11" whose first blocker on me is "conflicts", updated 1 hour ago
      When the inbox is built
      Then the rows, in order, are "o/r#3, o/r#10, o/r#2, o/r#4, o/r#11, o/r#1"

    @INBOX-036 @unit
    Example: The same estimate, the oldest first
      Given a review "o/r#1" by "ana" in lane "clear" with no questions, 3 minutes, found 2 hours ago
      And a review "o/r#2" by "ben" in lane "clear" with no questions, 3 minutes, found 5 hours ago
      When the inbox is built
      Then the rows, in order, are "o/r#2, o/r#1"

  Rule: R15 Posted rows show the most recently found first

    @INBOX-037 @unit
    Example: Two posted reviews
      Given a review "o/r#1" by "ana" in lane "done", found 5 hours ago
      And a review "o/r#2" by "ben" in lane "done", found 1 hour ago
      When the inbox is built
      Then the rows, in order, are "o/r#2, o/r#1"

  Rule: R16 A snoozed row waits on others, says until when, and is no longer live, until its snooze is over
    Not: a review you posted moves out of Posted for a snooze

    @INBOX-038 @unit
    Example: A snoozed row
      Given a review by "ana" in lane "judgment" with 1 question, none answered
      And it is snoozed "change"
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Snoozed"
      And its snooze is "change"
      And its why line is "Snoozed until it has new commits or comments."

    @INBOX-039 @unit
    Example: A snoozed pull request of mine that was ready to merge
      Given a pull request of mine that is ready to merge
      And it is snoozed "change" with nothing changed since
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Snoozed"

    @INBOX-040 @unit
    Example: A posted review stays under Posted
      Given a review by "ana" in lane "done"
      And it is snoozed "change"
      When the inbox is built
      Then its row is in "done"
      And its snooze is ""

  Rule: R17 A "change" snooze is over when the pull request has a new head commit or was updated after it was snoozed

    @INBOX-041 @unit
    Scenario Outline: Has it changed
      Given a pull request at head "a" updated at 15:00 snoozed "change"
      When it is at head <head> and updated at <updated>
      Then the snooze is over <over>
      Examples:
        | row | head | updated | over  |
        | a   | "a"  | 15:00   | "no"  |
        | b   | "b"  | 15:00   | "yes" |
        | c   | "a"  | 15:01   | "yes" |

  Rule: R19 You can snooze any row in the inbox until it changes, and wake it by hand; snoozes survive a restart
    Always: a snooze that is over, or whose pull request left the inbox, is forgotten the next time the inbox is built

    @INBOX-044 @unit
    Example: Waking by hand
      Given a review in the inbox snoozed "change"
      When I wake it
      Then the row is snoozed "no"

    @INBOX-045 @unit
    Example: A snooze survives a restart
      Given a review in the inbox snoozed "change"
      When Docket restarts on the same home
      Then the row is snoozed "yes"

    @INBOX-046 @unit
    Example: An ended snooze is forgotten
      Given a review in the inbox at head "a" snoozed "change"
      When it moves to head "b" and the inbox is built
      And it moves back to head "a" and the inbox is built again
      Then the row is snoozed "no"

    @INBOX-047 @unit
    Scenario Outline: Snoozes that are refused
      Given a review in the inbox
      When I snooze <key> <kind>
      Then the snooze is refused with <error>
      Examples:
        | row | key          | kind       | error                               |
        | a   | "o/nope#1"   | "change"   | "no such pull request in the inbox" |
        | b   | "the review" | "forever"  | "snooze until it changes"           |
        | c   | "the review" | "tomorrow" | "snooze until it changes"           |

  Rule: R20 After every sync, review checkouts no review needs any more are removed
    Always: the checkout at the head a brief was read at, and at the pull request's current head, stay
    Not: a review being read, or waiting to be read, loses any checkout

    @INBOX-048 @unit
    Example: Old heads and closed pull requests go
      Given the review of "acme/payments-api#4127" has been read
      And a checkout of "acme/payments-api#4127" at the older head "0ld0ld0ld0"
      And a checkout of "acme/gone#7", which is not in the queue, at head "abcdef1234"
      When the checkouts are swept
      Then the checkout at head "0ld0ld0ld0" is "removed"
      And the directory "reviews/acme/gone" is "removed"
      And the checkout the brief was read at is "kept"

  Rule: R21 A pull request's key is "owner/repo#number", and a reference to one is read from that form, a github.com path or a full URL

    @INBOX-050 @unit
    Scenario Outline: Reading a reference
      Given the reference <ref>
      When it is read
      Then it is understood <ok>
      And it names <key>
      Examples:
        | row | ref                                         | ok    | key           |
        | a   | "acme/api#12"                               | "yes" | "acme/api#12" |
        | b   | "github.com/acme/api/pull/12"               | "yes" | "acme/api#12" |
        | c   | "https://github.com/acme/api/pull/12/files" | "yes" | "acme/api#12" |
        | d   | "acme/api#0"                                | "no"  | ""            |
        | e   | "acme api 12"                               | "no"  | ""            |

  Rule: R22 Someone else's draft waits on its author under Waiting on others until it is marked ready, unless you added it by hand
    Always: a held draft's status is "Draft", its button is "Open", it is not live, and its why line is "<author> is still drafting it. It comes back here when it's ready for review."
    Not: a review you posted moves out of Posted when its pull request becomes a draft
    Not: a draft you added by hand is held: you asked for it by name

    @INBOX-051 @unit
    Scenario Outline: A draft waits, wherever its read stands
      Given a review by "ana" in lane <lane> of a pull request that is a draft
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Draft"
      And its button is "Open"
      And it is live "no"
      And its why line is "ana is still drafting it. It comes back here when it's ready for review."
      Examples:
        | row | lane       |
        | a   | "judgment" |
        | b   | "skim"     |
        | c   | "clear"    |
        | d   | "reading"  |
        | e   | "failed"   |

    @INBOX-052 @unit
    Example: A review you posted stays under Posted
      Given a review by "ana" in lane "done" of a pull request that is a draft
      When the inbox is built
      Then its row is in "done"
      And its why line is "You posted your review."

    @INBOX-053 @unit
    Example: A draft you added by hand is placed like any review
      Given a review by "ana" in lane "judgment" with 3 questions, 0 of them answered and the call why "Three questions for you.", of a pull request that is a draft I added by hand
      When the inbox is built
      Then its row is in "needs-you"
      And its button is "Review"
      And its why line is "Three questions for you."

  Rule: R23 Your agent does not read someone else's draft until it is marked ready, unless you added it by hand, and your answers on it are kept
    Not: pushes to a draft start a read
    Not: a draft turning back from ready drops the brief or your answers

    @INBOX-054 @unit
    Scenario Outline: A draft is read once it is ready
      Given a pull request by "ana" waiting on my review that <draft> a draft
      When Docket syncs
      Then the agent has read it <before> times
      When "ana" marks it ready for review and Docket syncs again
      Then the agent has read it <after> times
      Examples:
        | row | draft    | before | after |
        | a   | "is"     | 0      | 1     |
        | b   | "is not" | 1      | 1     |

    @INBOX-055 @unit
    Example: A draft you added by hand is read at once
      Given a pull request by "ana" that is a draft
      When I add it by hand
      Then the agent has read it 1 times

    @INBOX-056 @unit
    Example: Turned back to a draft, with answers given
      Given a review by "ana" that has been read, with 1 of its 2 questions answered
      When "ana" turns it back into a draft, pushes a new commit, and Docket syncs
      Then the agent has read it 1 times
      And the review has 1 answers
      When "ana" marks it ready for review and Docket syncs again
      Then the agent has read it 2 times
      And the review has 1 answers

Feature: The inbox
  Prefix: INBOX
  Reviews you were asked for and your own pull requests share one list, sorted by what to do first.
  Each row has one button, the thing to do, and a "why" line that says why it sits where it does.
  A snoozed row waits with the others until the pull request has new commits or comments, or until 8 the next morning.

  Terms:
    group: where a row sits, by its band id: "quick" (Quick), "closer" (Needs a closer look), "skim" (Skim and approve), "waiting" (Waiting on others), "done" (Reviewed)
    review: a pull request whose review was requested of you, as Docket's summary of its read
    lane: where the read of a review stands: "judgment" (it has questions), "skim" (behaviour changes but nothing to decide), "clear" (nothing to decide), "reading", "failed", "done" (you posted it) or "draft" (a draft your agent has not read)
    pull request of mine: one of your own open pull requests, with its blockers in the order GitHub's state gives them
    blocker on me: a reason my pull request cannot merge whose next move is mine
    self-review: your agent's review of your own pull request, whose findings you settle like a review's questions
    minutes: the row's estimate of your time, used to order rows
    on a draft: the pull request is still a draft, not yet marked ready for review
    added by hand: a review whose reasons include "added by hand", because you pasted its reference into Docket
    the inbox is built: the rows are made from the reviews, my pull requests, their self-reviews and the snoozes, at a given moment

  Rule: R1 A review with questions you have not all answered needs a closer look, and its why line counts the questions left
    Always: the button is "Review"

    @INBOX-001 @unit
    Scenario Outline: Questions left on a review
      Given a review by "ana" in lane "judgment" with <decisions> questions, <answered> of them answered, and an estimate of 18 minutes
      When the inbox is built
      Then its row is in "closer"
      And its button is "Review"
      And it takes 18 minutes
      And its why line is <why>
      Examples:
        | row | decisions | answered | why                                               |
        | a   | 3         | 0        | "Three questions for you."                        |
        | b   | 3         | 1        | "Two questions for you, and you've answered one." |
        | c   | 1         | 0        | "One question for you."                           |

  Rule: R2 A review whose questions are all answered is Quick: it only needs posting, or a look over what the author changed since you answered
    Always: a re-read takes between 2 and 5 minutes, whatever the read's estimate

    @INBOX-003 @unit
    Example: Every question answered
      Given a review by "chen" in lane "judgment" with 2 questions, both answered, and an estimate of 9 minutes
      When the inbox is built
      Then its row is in "quick"
      And its button is "Post"
      And it takes 1 minutes
      And its why line is "You've answered every question. It only needs posting."

    @INBOX-004 @unit
    Scenario Outline: A re-read after the author pushed, with the answers carried over
      Given a review by "dmitri" in lane "judgment" with 2 questions, both answered, and an estimate of <estimate> minutes
      And the read is a re-read after "dmitri" pushed
      When the inbox is built
      Then its row is in "quick"
      And its button is "Re-review"
      And it takes <minutes> minutes
      And its why line is "dmitri pushed changes and your answers still apply. Look over what changed, then post."
      Examples:
        | row | estimate | minutes |
        | a   | 1        | 2       |
        | b   | 2        | 2       |
        | c   | 5        | 5       |
        | d   | 9        | 5       |

  Rule: R3 A review with nothing to decide is under Skim and approve

    @INBOX-005 @unit
    Scenario Outline: Nothing to decide
      Given a review by "ben" in lane <lane> with no questions and an estimate of 2 minutes
      When the inbox is built
      Then its row is in "skim"
      And its button is <action>
      And it takes 2 minutes
      And its why line is <why>
      Examples:
        | row | lane    | action    | why                                                                |
        | a   | "skim"  | "Read"    | "No questions, but behaviour changes and a person should read it." |
        | b   | "clear" | "Approve" | "Every claim checked out. Spot-check one change and approve."      |

  Rule: R4 Claims in the description that did not hold up lead the why line

    @INBOX-006 @unit
    Scenario Outline: Contradicted claims
      Given a review by "ben" in lane "clear" with no questions and <contradicted> contradicted claims
      When the inbox is built
      Then its why line is <why>
      Examples:
        | row | contradicted | why                                                                                                         |
        | a   | 1            | "One claim in the description didn't hold up. Every claim checked out. Spot-check one change and approve."  |
        | b   | 2            | "Two claims in the description didn't hold up. Every claim checked out. Spot-check one change and approve." |

  Rule: R5 A review being read, or one the agent failed to read, waits on others; a review you posted is under Reviewed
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

  Rule: R6 A pull request of mine that is approved with every check passing is Quick to merge, unless auto-merge is on

    @INBOX-012 @unit
    Example: Ready to merge
      Given a pull request of mine that is ready to merge
      When the inbox is built
      Then its row is in "quick"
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

  Rule: R7 Changes the agent holds for your OK on a pull request of mine are Quick, ahead of everything else on it
    Always: it takes one minute per held change
    Always: the gate's reason for the first held change that has one ends the why line as a sentence

    @INBOX-014 @unit
    Example: A held fix
      Given a pull request of mine with a blocker on me "unresolved-threads"
      And the agent holds a fix for my OK because "It changes a config default"
      And the agent has a reply already done
      When the inbox is built
      Then its row is in "quick"
      And its button is "Check fix"
      And it takes 1 minutes
      And its why line is "Your agent has one change waiting for your OK. It changes a config default."

    @INBOX-015 @unit
    Example: Only replies held
      Given a pull request of mine with a blocker on me "unresolved-threads"
      And the agent holds 2 replies for my OK, the second because "It disagrees with the reviewer"
      When the inbox is built
      Then its row is in "quick"
      And its button is "Check reply"
      And it takes 2 minutes
      And its why line is "Your agent has two changes waiting for your OK. It disagrees with the reviewer."

  Rule: R8 A pull request of mine with a blocker on me is placed by the first such blocker
    Always: a draft, a branch behind its base and threads waiting on my reply are Quick; failing checks, conflicts and requested changes need a closer look

    @INBOX-016 @unit
    Scenario Outline: The first blocker on me
      Given a pull request of mine against "main" whose first blocker on me is <kind> with text <text>
      When the inbox is built
      Then its row is in <group>
      And its button is <action>
      And it takes <minutes> minutes
      And its why line is <why>
      Examples:
        | row | kind                 | text                                       | group    | action          | minutes | why                                                         |
        | a   | "draft"              | "It is a draft: mark it ready for review." | "quick"  | "Mark ready"    | 1       | "It's still a draft."                                       |
        | b   | "behind"             | "The branch is behind its base."           | "quick"  | "Update branch" | 1       | "It's behind main, and the repository wants it up to date." |
        | c   | "unresolved-threads" | "2 unresolved threads wait on your reply." | "quick"  | "Reply"         | 2       | "2 unresolved threads wait on your reply."                  |
        | d   | "checks-failing"     | "1 check failing."                         | "closer" | "Fix checks"    | 5       | "1 check failing."                                          |
        | e   | "conflicts"          | "It conflicts with the base branch."       | "closer" | "Fix conflicts" | 10      | "It conflicts with main."                                   |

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
      Then its row is in "closer"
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

  Rule: R10 A pull request of mine waiting for review with nothing happening on it for over two days is Quick, with a Nudge
    Not: a pull request waiting on checks gets a nudge

    @INBOX-022 @unit
    Scenario Outline: Two days without activity
      Given a pull request of mine updated <hours> hours ago whose only blocker is "review-required", not on me
      And its requested reviewers are "ana, ben"
      When the inbox is built
      Then its row is in <group>
      And its button is <action>
      Examples:
        | row | hours | group     | action  |
        | a   | 47    | "waiting" | "Open"  |
        | b   | 48    | "waiting" | "Open"  |
        | c   | 49    | "quick"   | "Nudge" |

    @INBOX-023 @unit
    Scenario Outline: The nudge's why line
      Given a pull request of mine updated 72 hours ago whose only blocker is "review-required", not on me
      And its requested reviewers are <asked>
      When the inbox is built
      Then it takes 1 minutes
      And its why line is <why>
      Examples:
        | row | asked    | why                                                                                       |
        | a   | "dmitri" | "Nothing has happened on it for 3 days. You asked dmitri; ping them or ask someone else." |
        | b   | ""       | "Nothing has happened on it for 3 days. Ask someone to review it."                        |

  Rule: R11 A self-review with open findings needs a closer look, and a settled one not yet wrapped up is Quick, unless something more concrete is on me first
    Not: a pull request that is ready to merge offers Merge while its self-review has open findings
    Always: of the blockers on me, only a draft or a branch behind its base comes after the self-review
    Always: when another button leads, the why line ends by saying the self-review is still open or not wrapped up

    @INBOX-024 @unit
    Example: Open findings
      Given a pull request of mine with no blockers on me that is waiting for review
      And its self-review is read with 3 findings, 1 of them settled, and an estimate of 4 minutes
      When the inbox is built
      Then its row is in "closer"
      And its button is "Self-review"
      And it takes 4 minutes
      And its why line is "Your agent reviewed it the way you review others and found two things to settle before anyone else looks."

    @INBOX-025 @unit
    Example: Open findings on a draft
      Given a draft pull request of mine whose first blocker on me is "draft"
      And its self-review is read with 2 findings, none settled
      When the inbox is built
      Then its row is in "closer"
      And its button is "Self-review"
      And its why line is "Your agent reviewed it the way you review others and found two things to settle before anyone else looks. It's still a draft."

    @INBOX-026 @unit
    Example: A failing check comes before the self-review
      Given a pull request of mine whose first blocker on me is "checks-failing" with text "1 check failing."
      And its self-review is read with 2 findings, none settled
      When the inbox is built
      Then its row is in "closer"
      And its button is "Fix checks"
      And its why line is "1 check failing. Your self-review has two findings open."

    @INBOX-027 @unit
    Example: Ready to merge with the self-review still open
      Given a pull request of mine that is ready to merge
      And its self-review is read with 2 findings, none settled
      When the inbox is built
      Then its row is in "closer"
      And its button is "Self-review"
      And its why line is "Your agent reviewed it the way you review others and found two things to settle before anyone else looks."

    @INBOX-028 @unit
    Example: Settled, not wrapped up
      Given a pull request of mine with no blockers on me that is waiting for review
      And its self-review is read with 3 findings, all settled: 1 to fix and 2 to note for reviewers
      When the inbox is built
      Then its row is in "quick"
      And its button is "Wrap up"
      And it takes 1 minutes
      And its why line is "You've settled your self-review: hand one fix to your agent and post two notes for reviewers."

  Rule: R12 While a self-review is being read, the pull request waits, and a draft does not offer Mark ready

    @INBOX-029 @unit
    Example: A draft being self-reviewed
      Given a draft pull request of mine whose first blocker on me is "draft"
      And its self-review is being read
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Self-reviewing"
      And it is live "yes"
      And its why line is "Your agent is reviewing it the way you review others. Mark it ready once you've seen what it found."

    @INBOX-030 @unit
    Example: Waiting for review while being self-reviewed
      Given a pull request of mine whose only blocker is "review-required", not on me
      And its self-review is being read
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Self-reviewing"
      And its why line is "Your agent is reviewing it the way you review others, before reviewers do."

  Rule: R13 The groups show in order: Quick, Needs a closer look, Skim and approve, Waiting on others, Reviewed

    @INBOX-031 @unit
    Example: One row in each group
      Given a review by "ben" in lane "clear" with no questions
      And a review by "ana" in lane "done"
      And a review by "chen" in lane "reading"
      And a review by "dmitri" in lane "judgment" with 1 question, none answered
      And a pull request of mine that is ready to merge
      When the inbox is built
      Then the groups of the rows, in order, are "quick, closer, skim, waiting, done"

  Rule: R14 Inside a group, a row that finishes on your move comes first, then a review by someone reviewing one of yours, then anyone who has waited over a day, then the shortest, then the oldest
    Always: the rows that finish on your move are Merge, Post, Re-review, Check fix, Check reply and Wrap up
    Always: a review by someone reviewing one of yours says so in its why line
    Not: a pull request of mine moves up for its age

    @INBOX-032 @unit
    Example: The mixed order of a busy inbox
      Given a review "o/r#1" by "ana" in lane "judgment" with 3 questions, none answered, 18 minutes, found 2 hours ago
      And a review "o/r#2" by "ben" in lane "clear" with no questions, 2 minutes, found 1 hour ago
      And a review "o/r#3" by "chen" in lane "judgment" with 2 questions, both answered, found 3 hours ago
      And a review "o/r#4" by "dmitri" in lane "judgment" with 1 question, none answered, 6 minutes, found 50 hours ago
      And a pull request of mine "o/r#10" that is ready to merge, updated 1 hour ago
      And a pull request of mine "o/r#11" whose first blocker on me is "conflicts", updated 1 hour ago
      When the inbox is built
      Then the rows, in order, are "o/r#3, o/r#10, o/r#4, o/r#11, o/r#1, o/r#2"

    @INBOX-033 @unit
    Example: A reviewer of yours goes ahead of a shorter review
      Given a pull request of mine "o/r#20" with "ana" requested as reviewer
      And a review "o/r#1" by "ben" in lane "judgment" with 1 question, none answered, 4 minutes, found 2 hours ago
      And a review "o/r#2" by "ana" in lane "judgment" with 1 question, none answered, 20 minutes, found 1 hour ago
      When the inbox is built
      Then the first row is "o/r#2"
      And its why line is "One question for you. ana is reviewing your #20."

    @INBOX-034 @unit
    Example: Someone who already reviewed one of yours counts as reviewing it
      Given a pull request of mine "o/r#50" on which "carl" left a review
      And a review "o/r#52" by "dan" in lane "clear" with no questions, 2 minutes
      And a review "o/r#51" by "carl" in lane "clear" with no questions, 9 minutes
      When the inbox is built
      Then the first row is "o/r#51"
      And its why line is "Every claim checked out. Spot-check one change and approve. carl is reviewing your #50."

    @INBOX-035 @unit
    Scenario Outline: Waiting over a day moves a review up
      Given a review "o/r#1" by "ana" in lane "clear" with no questions, 20 minutes, found <hours> hours ago
      And a review "o/r#2" by "ben" in lane "clear" with no questions, 4 minutes, found 2 hours ago
      When the inbox is built
      Then the first row is <first>
      And the why line of "o/r#1" is <why>
      Examples:
        | row | hours | first   | why                                                                                  |
        | a   | 23    | "o/r#2" | "Every claim checked out. Spot-check one change and approve."                        |
        | b   | 24    | "o/r#2" | "Every claim checked out. Spot-check one change and approve."                        |
        | c   | 25    | "o/r#1" | "Every claim checked out. Spot-check one change and approve. ana has waited a day."  |
        | d   | 50    | "o/r#1" | "Every claim checked out. Spot-check one change and approve. ana has waited 2 days." |

    @INBOX-036 @unit
    Example: The same estimate, the oldest first
      Given a review "o/r#1" by "ana" in lane "clear" with no questions, 3 minutes, found 2 hours ago
      And a review "o/r#2" by "ben" in lane "clear" with no questions, 3 minutes, found 5 hours ago
      When the inbox is built
      Then the rows, in order, are "o/r#2, o/r#1"

  Rule: R15 Reviewed rows show the most recently found first

    @INBOX-037 @unit
    Example: Two posted reviews
      Given a review "o/r#1" by "ana" in lane "done", found 5 hours ago
      And a review "o/r#2" by "ben" in lane "done", found 1 hour ago
      When the inbox is built
      Then the rows, in order, are "o/r#2, o/r#1"

  Rule: R16 A snoozed row waits on others, says until when, and is no longer live, until its snooze is over
    Not: a review you posted moves out of Reviewed for a snooze

    @INBOX-038 @unit
    Scenario Outline: A snoozed row
      Given a review by "ana" in lane "judgment" with 1 question, none answered
      And it is snoozed <kind>
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Snoozed"
      And its snooze is <kind>
      And its why line is <why>
      Examples:
        | row | kind       | why                                             |
        | a   | "tomorrow" | "Snoozed until tomorrow morning."               |
        | b   | "change"   | "Snoozed until it has new commits or comments." |

    @INBOX-039 @unit
    Example: A snoozed pull request of mine that was ready to merge
      Given a pull request of mine that is ready to merge
      And it is snoozed "change" with nothing changed since
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Snoozed"

    @INBOX-040 @unit
    Example: A posted review stays under Reviewed
      Given a review by "ana" in lane "done"
      And it is snoozed "tomorrow"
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

  Rule: R18 A "tomorrow" snooze is over at the next 8 in the morning in the snoozer's time zone: the same day when snoozed before 8, else the day after

    @INBOX-042 @unit
    Scenario Outline: Tomorrow morning
      Given a review in the inbox snoozed "tomorrow" on 2026-11-27 at <snoozed>
      When the inbox is built on <date> at <time>
      Then the row is snoozed <snoozed_still>
      Examples:
        | row | snoozed | date       | time  | snoozed_still |
        | a   | 15:00   | 2026-11-28 | 07:59 | "yes"         |
        | b   | 15:00   | 2026-11-28 | 08:00 | "no"          |
        | c   | 02:00   | 2026-11-27 | 07:59 | "yes"         |
        | d   | 02:00   | 2026-11-27 | 08:00 | "no"          |
        | e   | 08:00   | 2026-11-28 | 07:59 | "yes"         |
        | f   | 08:00   | 2026-11-28 | 08:00 | "no"          |

  Rule: R19 You can snooze any row in the inbox until it changes or until tomorrow, and wake it by hand; snoozes survive a restart
    Always: a snooze that is over, or whose pull request left the inbox, is forgotten the next time the inbox is built

    @INBOX-044 @unit
    Example: Waking by hand
      Given a review in the inbox snoozed "tomorrow"
      When I wake it
      Then the row is snoozed "no"

    @INBOX-045 @unit
    Example: A snooze survives a restart
      Given a review in the inbox snoozed "tomorrow"
      When Docket restarts on the same home
      Then the row is snoozed "yes"

    @INBOX-046 @unit
    Example: An ended snooze is forgotten
      Given a review in the inbox snoozed "tomorrow" on 2026-11-27 at 15:00
      When the inbox is built on 2026-11-29 at 15:00
      And the inbox is built again on 2026-11-27 at 16:00
      Then the row is snoozed "no"

    @INBOX-047 @unit
    Scenario Outline: Snoozes that are refused
      Given a review in the inbox
      When I snooze <key> <kind>
      Then the snooze is refused with <error>
      Examples:
        | row | key          | kind      | error                                       |
        | a   | "o/nope#1"   | "change"  | "no such pull request in the inbox"         |
        | b   | "the review" | "forever" | "snooze until it changes or until tomorrow" |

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

  Rule: R22 A review requested on a draft waits on others until its author marks it ready, and says so
    Always: its status is "Draft", its button is "Open", and it is not live
    Not: a review you posted moves out of Reviewed because its pull request is a draft
    Not: a draft you added by hand waits; it sits where its read puts it, and its why line starts with "Still a draft."

    @INBOX-051 @unit
    Example: A draft your agent has not read
      Given a review by "ana" in lane "draft"
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Draft"
      And its button is "Open"
      And it is live "no"
      And its why line is "ana hasn't marked it ready for review. Your agent reads it once they do."

    @INBOX-052 @unit
    Scenario Outline: A review already read whose pull request is a draft
      Given a review by "ana" in lane <lane> on a draft
      When the inbox is built
      Then its row is in "waiting"
      And its status is "Draft"
      And its button is "Open"
      And its why line is "ana hasn't marked it ready for review."
      Examples:
        | row | lane       |
        | a   | "judgment" |
        | b   | "skim"     |
        | c   | "clear"    |

    @INBOX-053 @unit
    Example: A posted review on a draft stays under Reviewed
      Given a review by "ana" in lane "done" on a draft
      When the inbox is built
      Then its row is in "done"
      And its why line is "You posted your review."

    @INBOX-054 @unit
    Example: A draft added by hand sits where its read puts it
      Given a review by "ana" in lane "clear" on a draft added by hand
      When the inbox is built
      Then its row is in "skim"
      And its button is "Approve"
      And its why line is "Still a draft. Every claim checked out. Spot-check one change and approve."

  Rule: R23 Your agent does not read a review requested on a draft until its author marks it ready
    Always: a read finished before the pull request became a draft is kept
    Not: a push to a draft starts a read
    Not: a draft added by hand waits to be read

    @INBOX-055 @unit
    Example: A draft waits to be read
      Given GitHub asks for my review of "acme/api#12", a draft
      When Docket syncs
      Then the review of "acme/api#12" is in lane "draft"
      And your agent has read it "no"

    @INBOX-056 @unit
    Example: Read once it is marked ready
      Given the review of "acme/api#12" waits in lane "draft"
      When the author marks it ready and Docket syncs
      Then your agent has read it "yes"

    @INBOX-057 @unit
    Example: A push to a draft waits for ready
      Given the review of "acme/api#12" read at commit "aaa111"
      When the author turns it back to a draft, pushes commit "bbb222" and Docket syncs
      Then the review of "acme/api#12" is read at commit "aaa111"
      And it is in lane "draft"

    @INBOX-058 @unit
    Example: A draft added by hand is read at once
      Given "acme/api#12" is a draft
      When I add "acme/api#12" by hand
      Then your agent has read it "yes"

Feature: Your own pull requests and self-review
  Prefix: MINE
  Every open pull request the user wrote is watched: Docket says in plain words what stands between it and merging, offers the actions that move it on, and tells the user when it changes.
  The user's agent also reviews each of their pull requests before anyone else looks, and the user settles each finding before wrapping up.

  Terms:
    blocker: one reason a pull request cannot merge yet, with a kind, a plain sentence and whether the next move is the user's
    lane: "needs-you" when a blocker is on the user, "waiting" when every blocker is on someone else, "ready" with no blocker
    look: one pass of Docket over the user's open pull requests
    finding: one decision in a self-review's brief
    risk finding: a finding Docket adds to a self-review for one way to lower its risk
    Fix first: the answer to a finding whose option has effect "blocking"
    Note for reviewers: the answer to a finding whose option has effect "ask"
    Fine as is: the answer to a finding whose option has effect "accept"
    wrap up: handing the fixes to the agent or to oneself, and posting the notes
    self-review mode: "auto" reads every new head, "ask" reads only when the user asks, "off" never reads

  Rule: R1 Each thing that stands in the way of merging is said in plain words, in a fixed order
    Always: the order is draft, conflicts or behind, failing checks, running checks, review, threads
    Not: an unknown mergeability is a blocker

    @MINE-001 @unit
    Scenario Outline: One blocker at a time
      Given my pull request is <draft> a draft, with mergeable <mergeable>, merge state <status> and review decision <decision>
      And it has <failing> failing checks and <running> running checks
      When its blockers are listed
      Then the blocker kinds are <kinds>
      And the blocker texts are <texts>
      Examples:
        | row | draft | mergeable     | status     | decision            | failing | running | kinds               | texts                                                                            |
        | a   | "is"  | "MERGEABLE"   | "CLEAN"    | "APPROVED"          | 0       | 0       | "draft"             | "It is a draft: mark it ready for review."                                       |
        | b   | "not" | "CONFLICTING" | "DIRTY"    | "APPROVED"          | 0       | 0       | "conflicts"         | "It conflicts with the base branch."                                             |
        | c   | "not" | "MERGEABLE"   | "BEHIND"   | "APPROVED"          | 0       | 0       | "behind"            | "The branch is behind its base and the repository requires it to be up to date." |
        | d   | "not" | "MERGEABLE"   | "UNSTABLE" | "APPROVED"          | 1       | 0       | "checks-failing"    | "1 check failing."                                                               |
        | e   | "not" | "MERGEABLE"   | "UNSTABLE" | "APPROVED"          | 2       | 0       | "checks-failing"    | "2 checks failing."                                                              |
        | f   | "not" | "MERGEABLE"   | "CLEAN"    | "APPROVED"          | 0       | 1       | "checks-pending"    | "1 check still running."                                                         |
        | g   | "not" | "MERGEABLE"   | "CLEAN"    | "CHANGES_REQUESTED" | 0       | 0       | "changes-requested" | "A reviewer requested changes."                                                  |
        | h   | "not" | "MERGEABLE"   | "CLEAN"    | "REVIEW_REQUIRED"   | 0       | 0       | "review-required"   | "It needs an approving review."                                                  |
        | i   | "not" | "UNKNOWN"     | "UNKNOWN"  | "APPROVED"          | 0       | 0       | ""                  | ""                                                                               |
        | j   | "not" | "MERGEABLE"   | "BLOCKED"  | ""                  | 0       | 0       | "review-required"   | "Branch protection is not satisfied yet, most likely a required approval."       |

    @MINE-002 @unit
    Example: Several blockers come in the fixed order
      Given my pull request is a draft, with mergeable "CONFLICTING", merge state "BEHIND" and review decision "CHANGES_REQUESTED"
      And it has 1 failing check and 1 running check
      When its blockers are listed
      Then the blocker kinds are "draft, conflicts, checks-failing, checks-pending, changes-requested"

  Rule: R2 Only a check that finished without passing counts as failing
    Always: a check that has not completed counts as running

    @MINE-003 @unit
    Scenario Outline: Check conclusions
      Given a check with status <status> and conclusion <conclusion>
      When it is classed
      Then it is <failed> failing
      And it is <pending> running
      Examples:
        | row | status        | conclusion        | failed | pending |
        | a   | "COMPLETED"   | "FAILURE"         | "is"   | "not"   |
        | b   | "COMPLETED"   | "TIMED_OUT"       | "is"   | "not"   |
        | c   | "COMPLETED"   | "CANCELLED"       | "is"   | "not"   |
        | d   | "COMPLETED"   | "STARTUP_FAILURE" | "is"   | "not"   |
        | e   | "COMPLETED"   | "SUCCESS"         | "not"  | "not"   |
        | f   | "COMPLETED"   | "NEUTRAL"         | "not"  | "not"   |
        | g   | "COMPLETED"   | "SKIPPED"         | "not"  | "not"   |
        | h   | "IN_PROGRESS" | ""                | "not"  | "is"    |
        | i   | "QUEUED"      | ""                | "not"  | "is"    |

  Rule: R3 An unresolved thread waits on the user unless the user wrote its last comment
    Not: a resolved thread is a blocker

    @MINE-004 @unit
    Scenario Outline: Threads
      Given my login is "me" and my pull request is otherwise clean and approved
      And it has <theirs> unresolved threads last answered by "maya" and <mine> unresolved threads last answered by "me" and 1 resolved thread
      When its blockers are listed
      Then the blocker texts are <texts>
      And the lane is <lane>
      Examples:
        | row | theirs | mine | texts                                                     | lane        |
        | a   | 1      | 0    | "1 unresolved thread waits on your reply."                | "needs-you" |
        | b   | 2      | 1    | "2 unresolved threads wait on your reply."                | "needs-you" |
        | c   | 0      | 1    | "1 unresolved thread you answered waits on the reviewer." | "waiting"   |
        | d   | 0      | 2    | "2 unresolved threads you answered wait on the reviewer." | "waiting"   |
        | e   | 0      | 0    | ""                                                        | "ready"     |

  Rule: R4 The lane says whose move it is, and the user's own list puts the ones that want them first
    Always: a blocker on the user puts the pull request in "needs-you", even beside blockers on others
    Always: inside a lane, the most recently updated comes first

    @MINE-005 @unit
    Scenario Outline: Lanes from blockers
      Given my pull request's blockers are <kinds>
      When its lane is worked out
      Then the lane is <lane>
      Examples:
        | row | kinds                             | lane        |
        | a   | ""                                | "ready"     |
        | b   | "checks-pending"                  | "waiting"   |
        | c   | "checks-pending, review-required" | "waiting"   |
        | d   | "checks-pending, checks-failing"  | "needs-you" |
        | e   | "draft"                           | "needs-you" |

    @MINE-006 @unit
    Example: The list is sorted by lane, then by last update
      Given my open pull requests "acme/a#1" in "waiting", "acme/b#2" in "ready", "acme/c#3" in "needs-you" updated 2026-11-01 and "acme/d#4" in "needs-you" updated 2026-11-20
      When Docket looks at them and lists them
      Then they are in the order "acme/d#4, acme/c#3, acme/b#2, acme/a#1"

  Rule: R5 Only the user's open pull requests in repositories Docket is on are listed
    Not: a pull request that was merged or closed stays listed after the next look

    @MINE-007 @unit
    Example: A closed pull request leaves the list
      Given Docket has listed my open pull request "acme/ledger#318"
      When the next look no longer finds it open
      Then "acme/ledger#318" is listed 0 times

    @MINE-008 @unit
    Example: A repository turned off is left alone
      Given my open pull request "acme/ledger#318" and Docket turned off for "acme/ledger"
      When Docket looks at my pull requests
      Then "acme/ledger#318" is listed 0 times

  Rule: R6 A merge is done only with a method the repository allows
    Always: the method is read in any letter case
    Not: a merged pull request stays listed

    @MINE-009 @unit
    Scenario Outline: Merge methods
      Given my pull request "acme/ledger#318" in a repository that allows "SQUASH, MERGE"
      When I merge it with method <method>
      Then the result is <result>
      Examples:
        | row | method   | result                                         |
        | a   | "SQUASH" | "merged"                                       |
        | b   | "squash" | "merged"                                       |
        | c   | "MERGE"  | "merged"                                       |
        | d   | "REBASE" | "this repository does not allow rebase merges" |

    @MINE-010 @unit
    Example: A merged pull request leaves the list and takes its self-review with it
      Given my pull request "acme/payments-api#4133" with a self-review, in a repository that allows "SQUASH"
      When I merge it with method "SQUASH"
      Then "acme/payments-api#4133" is listed 0 times
      And the self-review of "acme/payments-api#4133" is found 0 times

  Rule: R7 Auto-merge is turned on only with an allowed method, and turned off without one

    @MINE-011 @unit
    Scenario Outline: Auto-merge
      Given my pull request "acme/ledger#318" in a repository that allows "SQUASH"
      When I set auto-merge <on> with method <method>
      Then the result is <result>
      Examples:
        | row | on    | method   | result                                         |
        | a   | "on"  | "SQUASH" | "done"                                         |
        | b   | "on"  | "REBASE" | "this repository does not allow rebase merges" |
        | c   | "off" | ""       | "done"                                         |

  Rule: R8 Updating the branch, marking ready, asking for review and re-running failed jobs are offered only on the user's own pull requests
    Always: after an action the pull request is read again at once

    @MINE-012 @unit
    Scenario Outline: Own-only actions on someone else's pull request
      Given a pull request "acme/payments-api#4127" I was asked to review
      When I do <kind> on it
      Then the error is "only your own pull requests can do that"
      Examples:
        | row | kind             |
        | a   | "merge"          |
        | b   | "auto-merge"     |
        | c   | "update-branch"  |
        | d   | "ready"          |
        | e   | "request-review" |
        | f   | "rerun"          |

    @MINE-013 @unit
    Example: Marking a draft ready is read back at once
      Given my draft pull request "acme/payments-api#4140" with blocker "draft"
      When I do "ready" on it and GitHub marks it ready
      Then its blocker kinds include "draft" 0 times

    @MINE-014 @unit
    Scenario Outline: Actions that need text or a thread
      Given my pull request "acme/ledger#318"
      When I do <kind> with thread <thread> and body <body>
      Then the error is <error>
      Examples:
        | row | kind      | thread | body  | error                   |
        | a   | "reply"   | "t1"   | "  "  | "write a reply first"   |
        | b   | "reply"   | ""     | "Ok." | "write a reply first"   |
        | c   | "comment" | ""     | ""    | "write a comment first" |
        | d   | "resolve" | ""     | ""    | "no thread named"       |

    @MINE-015 @unit
    Example: An unknown action is refused
      Given my pull request "acme/ledger#318"
      When I do "explode" on it
      Then the error contains "unknown action"

  Rule: R9 A failed job's log is read only for a job on the user's own pull request

    @MINE-016 @unit
    Scenario Outline: Failed logs
      Given my pull request "acme/ledger#318" with a check whose job is 77
      When I ask for the log of job <job>
      Then the result is <result>
      Examples:
        | row | job | result                             |
        | a   | 77  | "the log"                          |
        | b   | 78  | "no such job on this pull request" |
        | c   | 0   | "no such job on this pull request" |

  Rule: R10 The user is notified when one of theirs becomes ready to merge, starts to need them, or gets a review or comment from someone else
    Always: the notification's title is the repository and number, as "acme/ledger #318"
    Not: the first look, a pull request seen for the first time, or the user's own action or comment is news
    Not: a move into "waiting" is news

    @MINE-017 @unit
    Scenario Outline: Lane changes
      Given Docket has looked at my pull request "acme/ledger#318" in lane <before>
      When the next look finds it in lane <after> with first blocker on me <text>
      Then the notification body is <body>
      Examples:
        | row | before      | after       | text               | body                             |
        | a   | "waiting"   | "ready"     | ""                 | "It is ready to merge."          |
        | b   | "waiting"   | "needs-you" | "1 check failing." | "It needs you. 1 check failing." |
        | c   | "needs-you" | "waiting"   | ""                 | ""                               |
        | d   | "waiting"   | "waiting"   | ""                 | ""                               |

    @MINE-018 @unit
    Scenario Outline: What others said
      Given my login is "me" and Docket has looked at my pull request "acme/ledger#318"
      When the next look finds a new <what> by <who>
      Then the notification body is <body>
      Examples:
        | row | what                       | who    | body                     |
        | a   | "APPROVED review"          | "sam"  | "sam approved."          |
        | b   | "CHANGES_REQUESTED review" | "sam"  | "sam requested changes." |
        | c   | "COMMENTED review"         | "sam"  | "sam reviewed."          |
        | d   | "thread reply"             | "maya" | "maya commented."        |
        | e   | "comment"                  | "maya" | "maya commented."        |
        | f   | "comment"                  | "me"   | ""                       |

    @MINE-019 @unit
    Example: Lane news and activity go in one notification, each person once
      Given my login is "me" and Docket has looked at my pull request "acme/ledger#318" in lane "waiting"
      When the next look finds it in lane "ready" with a new "APPROVED review" by "sam" and 2 new comments by "maya"
      Then the notification title is "acme/ledger #318"
      And the notification body is "It is ready to merge. sam approved, maya commented."

    @MINE-020 @unit
    Example: The first look notifies nobody
      Given my open pull requests "acme/ledger#318" in "needs-you" and "acme/payments-api#4133" in "ready"
      When Docket looks at them for the first time
      Then 0 notifications are sent

    @MINE-021 @unit
    Example: My own action is not news
      Given Docket has looked at my pull request "acme/ledger#318" in lane "needs-you"
      When I reply "Renamed." on its thread "t1"
      Then 0 notifications are sent
      And the last comment of thread "t1" is "Renamed."

    @MINE-022 @unit
    Scenario Outline: Notification kinds turned off
      Given notifications of kind <off> are turned off
      And Docket has looked at my pull request "acme/ledger#318" in lane "waiting"
      When the next look finds it in lane "ready" with a new "comment" by "maya"
      Then the notification body is <body>
      Examples:
        | row | off        | body                                    |
        | a   | ""         | "It is ready to merge. maya commented." |
        | b   | "lane"     | "maya commented."                       |
        | c   | "activity" | "It is ready to merge."                 |

  Rule: R11 Self-review follows its mode: every new head, on demand, or off, and each repository can override the default
    Always: the default mode is "auto"
    Always: a repository's own mode wins over the default when set to "auto", "ask" or "off"

    @MINE-023 @unit
    Scenario Outline: Settings resolve the mode for a repository
      Given the default self-review mode is <default> and "acme/ledger" has its own mode <own>
      When the mode for <repo> is worked out
      Then the mode is <mode>
      Examples:
        | row | default | own    | repo                | mode   |
        | a   | ""      | ""     | "acme/ledger"       | "auto" |
        | b   | "ask"   | ""     | "acme/ledger"       | "ask"  |
        | c   | "ask"   | "off"  | "acme/ledger"       | "off"  |
        | d   | "off"   | "auto" | "acme/ledger"       | "auto" |
        | e   | "off"   | "auto" | "acme/payments-api" | "off"  |
        | f   | "junk"  | ""     | "acme/ledger"       | "auto" |

    @MINE-024 @unit
    Scenario Outline: What the first look does
      Given self-review mode <mode> and my open pull request "acme/payments-api#4140"
      When Docket looks at my pull requests
      Then a self-review of "acme/payments-api#4140" is found <found> times
      Examples:
        | row | mode   | found |
        | a   | "auto" | 1     |
        | b   | "ask"  | 0     |
        | c   | "off"  | 0     |

    @MINE-025 @unit
    Example: In ask mode the user starts it
      Given self-review mode "ask" and my open pull request "acme/payments-api#4140" after a look
      When I ask for its self-review
      Then a self-review of "acme/payments-api#4140" is found 1 time
      And a new read is queued "yes"

    @MINE-026 @unit
    Example: Turning it off removes the self-review on the next look
      Given self-review mode "auto" and a self-review of my pull request "acme/payments-api#4140"
      When the mode becomes "off" and Docket looks again
      Then a self-review of "acme/payments-api#4140" is found 0 times

    @MINE-027 @unit
    Scenario Outline: Asking for a self-review it cannot start
      Given <setup>
      When I ask for the self-review of "acme/payments-api#4140"
      Then the error is <error>
      Examples:
        | row | setup                                               | error                                                                         |
        | a   | "self-review mode off"                              | "self-review is off for this repository: change it in Settings, under Policy" |
        | b   | "no own pull request acme/payments-api#4140 listed" | "no such pull request of yours"                                               |

    @MINE-028 @unit
    Scenario Outline: A new head is read again in auto mode
      Given self-review mode "auto" and a self-review of "acme/payments-api#4140" read at head "abc", now with status <status> and last seen at head <known>
      When the next look finds head <head>
      Then a new read is queued <queued>
      Examples:
        | row | status   | known | head  | queued |
        | a   | "ready"  | "abc" | "def" | "yes"  |
        | b   | "ready"  | "abc" | "abc" | "no"   |
        | c   | "failed" | "def" | "def" | "no"   |
        | d   | "failed" | "def" | "ghi" | "yes"  |

  Rule: R12 A self-review belongs to the pull request's own row, never to the review queue
    Always: pasting one of the user's own pull requests starts its self-review

    @MINE-029 @unit
    Example: A self-review is not listed as a review
      Given self-review mode "auto" and a self-review of my pull request "acme/payments-api#4140"
      When the review queue is listed
      Then "acme/payments-api#4140" is in it 0 times

    @MINE-030 @unit
    Example: Pasting my own pull request starts a self-review
      Given my login is "devenjarvis" and self-review mode "auto"
      When I add "acme/payments-api#4140", which I wrote
      Then the key returned is "acme/payments-api#4140"
      And the review of "acme/payments-api#4140" is a self-review "yes"

  Rule: R13 Each finding takes one of three answers: Fix first, Note for reviewers, or Fine as is
    Always: only a Note for reviewers posts, labelled "Note", and only when it has text
    Not: a self-review is ever locked

    @MINE-031 @unit
    Example: The answers decide what wraps up
      Given a ready self-review with findings "d1", "d2" and "d3"
      When I answer "d1" Fix first, "d2" Note for reviewers with "The gateway dedupes refunds by id." and "d3" Fine as is
      Then the draft's event is "COMMENT"
      And the draft has 1 comment, for finding "d2", labelled "Note"
      And the draft has 0 locks
      And the draft includes the receipt "no"
      And the queue row counts 1 fix and 1 note

    @MINE-032 @unit
    Example: Unsettled findings and fixes not handed off are warnings
      Given a ready self-review with findings "d1", "d2" and "d3"
      When I answer only "d1" Fix first
      Then the draft warnings are "2 findings not settled yet; 1 finding you chose to fix: hand it to the agent, or fix it yourself"

    @MINE-033 @unit
    Example: A push since the read is a warning
      Given a ready self-review read at head "abc" whose pull request is now at head "def"
      When its draft is composed
      Then the draft warnings include "You pushed since this was read. Notes would attach to the commit that was read."

  Rule: R14 Wrapping up posts the notes as one comment review in the user's words, and never approves
    Not: a self-review posts an approval or a request for changes
    Not: the posted note carries a label or a receipt

    @MINE-034 @unit
    Scenario Outline: Verdicts on a self-review
      Given a ready self-review with "d1" answered Note for reviewers
      When I post it with event <event>
      Then the result is <result>
      Examples:
        | row | event             | result                                                           |
        | a   | "APPROVE"         | "your own pull request takes notes for reviewers, not a verdict" |
        | b   | "REQUEST_CHANGES" | "your own pull request takes notes for reviewers, not a verdict" |
        | c   | "COMMENT"         | "posted"                                                         |

    @MINE-035 @unit
    Example: The note posts as written
      Given a ready self-review with "d1" answered Note for reviewers with "The gateway dedupes refunds by id."
      When I post it with event "COMMENT" and the receipt asked for
      Then the posted review's event is "COMMENT"
      And its text contains "The gateway dedupes refunds by id."
      And its text contains "**Note" 0 times
      And its text contains "How this was reviewed" 0 times

  Rule: R15 Fixes the user hands to the agent become one run on their branch that names the findings
    Always: each fix's ask is the user's own comment, else the option's comment, else the option's label
    Always: handing fixes to "you" records them as the user's to make, and starts no run

    @MINE-036 @unit
    Example: Handing two fixes to the agent
      Given a ready self-review with "d1" and "d2" answered Fix first
      When I hand the fixes to "agent"
      Then the run's trigger is "Fixing two findings from your self-review."
      And the run's tasks are "d1, d2"

    @MINE-037 @unit
    Example: Handing the fixes to myself
      Given a ready self-review with "d1" answered Fix first
      When I hand the fixes to "you"
      Then the self-review's fixes are handed by "you" for "d1"
      And 0 runs are started

    @MINE-038 @unit
    Scenario Outline: Hand-offs that cannot happen
      Given <setup>
      When I hand the fixes to <by>
      Then the error is <error>
      Examples:
        | row | setup                                             | by        | error                                        |
        | a   | "a ready self-review with d1 answered Fix first"  | "someone" | "hand the fixes to the agent or to yourself" |
        | b   | "a ready self-review with d1 answered Fine as is" | "agent"   | "no finding is marked to fix"                |
        | c   | "a self-review with no read yet"                  | "agent"   | "this self-review is not ready yet"          |

  Rule: R16 The inbox row of a pull request with a self-review says what the self-review needs, unless a failing check, a conflict or a reviewer's request comes first

    @MINE-039 @unit
    Scenario Outline: Self-review rows
      Given my pull request whose only blocker is <blocker>, with <failing> failing checks, and a ready self-review with 2 findings of which <answered> are answered, <fixes> to fix and <notes> to note
      When the inbox is built
      Then the row's band is <band>
      And the row's action is <action>
      And the row's reason is <why>
      Examples:
        | row | blocker           | failing | answered | fixes | notes | band     | action        | why                                                                                                                             |
        | a   | "review-required" | 0       | 0        | 0     | 0     | "closer" | "Self-review" | "Your agent reviewed it the way you review others and found two things to settle before anyone else looks."                     |
        | b   | "draft"           | 0       | 0        | 0     | 0     | "closer" | "Self-review" | "Your agent reviewed it the way you review others and found two things to settle before anyone else looks. It's still a draft." |
        | c   | "review-required" | 0       | 2        | 2     | 0     | "quick"  | "Wrap up"     | "You've settled your self-review: hand two fixes to your agent."                                                                |
        | d   | "review-required" | 0       | 2        | 1     | 1     | "quick"  | "Wrap up"     | "You've settled your self-review: hand one fix to your agent and post one note for reviewers."                                  |
        | e   | "checks-failing"  | 1       | 0        | 0     | 0     | "closer" | "Fix checks"  | "One check is failing. Your self-review has two findings open."                                                                 |
        | f   | "none"            | 0       | 0        | 0     | 0     | "closer" | "Self-review" | "Your agent reviewed it the way you review others and found two things to settle before anyone else looks."                     |

    @MINE-040 @unit
    Example: A draft being self-reviewed waits instead of offering Mark ready
      Given my draft pull request whose only blocker is "draft" and a self-review with status "reading"
      When the inbox is built
      Then the row's band is "waiting"
      And the row's status is "Self-reviewing"
      And the row's reason is "Your agent is reviewing it the way you review others. Mark it ready once you've seen what it found."

  Rule: R17 When the branch is read again, answers carry over for every finding that still stands with the option chosen
    Not: an answer carries over for a finding that is gone, or whose option is no longer offered

    @MINE-041 @unit
    Example: Answers carry over after a push
      Given a self-review with "d1" answered "a" and "d2" answered "b"
      When the next read has "d1" with options "a, b, c" and "d2" with options "a, c"
      Then "d1" is answered "a"
      And "d2" has 0 answers

  Rule: R18 On a self-review whose overall risk is medium or high, Docket adds one finding for each way to lower it, once the brief passes its checks
    Always: a risk finding's id is "risk-", the axis it lowers, "-" and its place among that axis's ways, from 1
    Always: its headline is the axis's word; its title is the axis's name with a capital, " is ", the axis's level, ". " and the axis's why; its question is "Make this change before anyone reviews it?"
    Always: it offers Fix first, whose comment is the way's change, Note for reviewers, whose comment is the finding's title, and Fine as is, with no comment
    Always: a risk finding counts as a finding everywhere a finding counts: the inbox row, the draft's warnings, handing fixes to the agent, and answers that carry over
    Not: a self-review whose overall risk is low or not scored gets a risk finding, even when its brief gives ways to lower it
    Not: a review of someone else's pull request gets a risk finding
    Not: a risk finding is sent back to the agent or counts toward its tries

    @MINE-042 @unit
    Scenario Outline: Which reads get risk findings
      Given a <whose> pull request whose brief has 1 finding, overall risk <risk> and <ways> ways to lower it, each bringing reversibility to "low"
      When the pull request is read
      Then the review has <total> findings
      And the agent is prompted 1 times
      Examples:
        | row | whose       | risk         | ways | total |
        | a   | "my own"    | "low"        | 1    | 1     |
        | b   | "my own"    | "medium"     | 1    | 2     |
        | c   | "my own"    | "high"       | 2    | 3     |
        | d   | "my own"    | "not scored" | 0    | 1     |
        | e   | "someone's" | "high"       | 1    | 1     |

    @MINE-043 @unit
    Example: What a risk finding says and offers
      Given my pull request whose brief rates reversibility "high", word "One-way", why "It drops last_status, and a rollback won't bring it back."
      And one way to lower it: "Keep last_status and drop it in a later release.", bringing reversibility to "low"
      When the pull request is read
      Then finding "risk-reversibility-1" has headline "One-way"
      And its title is "Reversibility is high. It drops last_status, and a rollback won't bring it back."
      And its question is "Make this change before anyone reviews it?"
      And its options are "Fix first, Note for reviewers, Fine as is"
      And its Fix first comment is "Keep last_status and drop it in a later release."
      And its Note for reviewers comment is "Reversibility is high. It drops last_status, and a rollback won't bring it back."
      And its Fine as is comment is ""

    @MINE-044 @unit
    Example: Ids follow the axis and the place among its ways
      Given my pull request whose brief rates reversibility "high" and reach "medium"
      And ways to lower it bringing, in order, reversibility to "low", reach to "low" and reversibility to "medium"
      When the pull request is read
      Then the risk findings are "risk-reversibility-1, risk-reach-1, risk-reversibility-2"

    @MINE-045 @unit
    Example: Handing a risk fix to the agent
      Given my pull request read with one way to lower its risk: "Keep last_status and drop it in a later release.", bringing reversibility to "low"
      And "risk-reversibility-1" answered Fix first
      When I hand the fixes to "agent"
      Then the run's trigger is "Fixing one finding from your self-review."
      And the run's tasks are "risk-reversibility-1"
      And the task's ask is "Keep last_status and drop it in a later release."

    @MINE-046 @unit
    Scenario Outline: After the fix is pushed
      Given my pull request read with reversibility "high" and one way to lower it, and "risk-reversibility-1" answered Fix first
      When the next read rates reversibility <level> with <ways> ways to lower it
      Then "risk-reversibility-1" is a finding <present>
      And "risk-reversibility-1" has <answers> answers
      Examples:
        | row | level  | ways | present | answers |
        | a   | "high" | 1    | "yes"   | 1       |
        | b   | "low"  | 0    | "no"    | 0       |

    @MINE-047 @unit
    Example: Risk findings put the row under a closer look
      Given my pull request whose only blocker is "review-required", and a ready self-review whose brief has no findings and overall risk "high" with 1 way to lower it
      When the inbox is built
      Then the row's band is "closer"
      And the row's action is "Self-review"
      And the row's reason is "Your agent reviewed it the way you review others and found one thing to settle before anyone else looks."

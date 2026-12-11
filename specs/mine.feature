Feature: Your own pull requests
  Prefix: MINE
  Every open pull request the user wrote is watched: Docket says in plain words what stands between it and merging, offers the actions that move it on, and tells the user when it changes.
  The user can hand one to their agent, which works on the branch in one run, and its commits are pushed on top.

  Terms:
    blocker: one reason a pull request cannot merge yet, with a kind, a plain sentence and whether the next move is the user's
    lane: "needs-you" when a blocker is on the user, "waiting" when every blocker is on someone else, "ready" with no blocker
    look: one pass of Docket over the user's open pull requests
    run: one session of the user's agent in a writable checkout of the pull request's branch, started when the user hands the pull request to it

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
    Example: A merged pull request leaves the list
      Given my pull request "acme/payments-api#4133" in a repository that allows "SQUASH"
      When I merge it with method "SQUASH"
      Then "acme/payments-api#4133" is listed 0 times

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

  Rule: R18 Handing a pull request of mine to the agent starts one run with my note, its unresolved threads and its failing checks, and pushes the agent's commits on top of the branch when the run ends
    Always: the run's commits are pushed as new commits, never with force
    Always: if the branch moved while the agent worked, nothing is pushed and the run says so
    Not: a run starts without the user asking
    Not: a second run starts on a pull request while one is under way

    @MINE-023 @unit
    Example: A run that commits a fix
      Given my pull request "acme/ledger#318" with an unresolved thread "Please rename the flag." and an agent that commits one change
      When I hand it to the agent with the note "Rename it to retryLimit."
      Then the agent's prompt contains "Rename it to retryLimit."
      And the agent's prompt contains "Please rename the flag."
      And the branch has 1 new commit
      And the run's status is "done"

    @MINE-024 @unit
    Example: The branch moved while the agent worked
      Given my pull request "acme/ledger#318" and an agent that commits one change while someone pushes to the branch
      When I hand it to the agent with the note "Fix the failing test."
      Then the branch has 0 new commits from the agent
      And the run's status is "failed"
      And the run's error is "the pull request's branch moved while your agent worked; nothing was pushed"

    @MINE-025 @unit
    Example: One run at a time
      Given my pull request "acme/ledger#318" with a run under way
      When I hand it to the agent with the note "Also fix the docs."
      Then the hand-off is refused with "your agent is already working on this pull request"

    @MINE-026 @unit
    Example: New activity starts no run
      Given my pull request "acme/ledger#318" that I have handed to the agent before, and whose run is done
      When a reviewer comments and a check fails, and Docket looks again
      Then the number of runs started is 0

Feature: The agent works on your own pull requests
  Prefix: TEND
  On a pull request you wrote, your agent plans steps that move it along: a commit for what a reviewer asked or what broke a check, a reply, a resolve, a branch update, a re-run, or a merge of the base branch.
  Each step passes a gate before it runs. Fixed rules hold some steps for you; every other step is judged by a second session of the same agent on its smallest model.
  Steps that go ahead push new commits on top of your branch, never with force, and every step Docket carried out has an Undo.

  Terms:
    step: one action in the agent's plan, of kind "fix", "reply", "resolve", "update-branch", "rerun" or "merge-base"
    gate: what decides whether a step runs alone ("auto") or waits for you ("ask")
    fixed rule: a gate rule no classifier may overrule; its verdict is marked as a floor
    classifier: the second session, on the agent's smallest model, that judges the steps no fixed rule holds
    changed lines: added lines plus removed lines, summed over every file of a fix
    auto run: a run Docket starts by itself, not one you started
    mode: the Settings choice for your pull requests: "auto" (act when safe), "ask" (always ask first) or "off"

  Rule: R1 A fix that touches dependency manifests or lockfiles waits for you, naming the file
    Always: a file renamed away from a manifest is judged as the manifest it was

    @TEND-001 @unit
    Scenario Outline: Dependency files hold a fix
      Given a fix whose patch changes file <file> with 1 added and 1 removed line
      When the fixed rules judge it
      Then the verdict is "ask"
      And the verdict is marked as a floor "true"
      And the reason is <reason>
      Examples:
        | row | file                    | reason                                             |
        | a   | "go.mod"                | "It changes dependencies (go.mod)."                |
        | b   | "web/package-lock.json" | "It changes dependencies (web/package-lock.json)." |
        | c   | "requirements-dev.txt"  | "It changes dependencies (requirements-dev.txt)."  |
        | d   | "src/App.csproj"        | "It changes dependencies (src/App.csproj)."        |
        | e   | ".npmrc"                | "It changes dependencies (.npmrc)."                |
        | f   | "Cargo.lock"            | "It changes dependencies (Cargo.lock)."            |

    @TEND-002 @unit
    Example: A manifest renamed to an ordinary file still holds the fix
      Given a fix whose patch renames "go.mod" to "x" with no line changed
      When the fixed rules judge it
      Then the verdict is "ask"
      And the reason is "It changes dependencies (go.mod)."

  Rule: R2 A fix that touches toolchain versions waits for you, naming the file

    @TEND-003 @unit
    Scenario Outline: Toolchain files hold a fix
      Given a fix whose patch changes file <file> with 1 added and 1 removed line
      When the fixed rules judge it
      Then the verdict is "ask"
      And the reason is <reason>
      Examples:
        | row | file             | reason                                       |
        | a   | ".tool-versions" | "It changes the toolchain (.tool-versions)." |
        | b   | ".nvmrc"         | "It changes the toolchain (.nvmrc)."         |
        | c   | "Dockerfile"     | "It changes the toolchain (Dockerfile)."     |

  Rule: R3 A fix that touches CI configuration waits for you, naming the file

    @TEND-004 @unit
    Scenario Outline: CI files hold a fix
      Given a fix whose patch changes file <file> with 1 added and 1 removed line
      When the fixed rules judge it
      Then the verdict is "ask"
      And the reason is <reason>
      Examples:
        | row | file                       | reason                                                    |
        | a   | ".github/workflows/ci.yml" | "It changes CI configuration (.github/workflows/ci.yml)." |
        | b   | ".gitlab-ci.yml"           | "It changes CI configuration (.gitlab-ci.yml)."           |
        | c   | "Jenkinsfile"              | "It changes CI configuration (Jenkinsfile)."              |

  Rule: R4 A fix that deletes, removes or skips a test waits for you

    @TEND-005 @unit
    Example: Deleting a test file
      Given a fix whose patch deletes file "x_test.go"
      When the fixed rules judge it
      Then the verdict is "ask"
      And the reason is "It deletes a test file (x_test.go)."

    @TEND-006 @unit
    Example: Adding a skip to a test
      Given a fix whose patch adds the line "t.Skip()" to file "x_test.go"
      When the fixed rules judge it
      Then the verdict is "ask"
      And the reason is "It skips a test (x_test.go)."

    @TEND-007 @unit
    Example: Removing a Go test function
      Given a fix whose patch removes the line "func TestX(t *testing.T)" from file "x_test.go"
      When the fixed rules judge it
      Then the verdict is "ask"
      And the reason is "It removes a test (x_test.go)."

    @TEND-008 @unit
    Example: Removing a JavaScript test case
      Given a fix whose patch removes the line "it('rounds down', () =>" from file "src/money.test.ts"
      When the fixed rules judge it
      Then the verdict is "ask"
      And the reason is "It removes a test (src/money.test.ts)."

    @TEND-009 @unit
    Example: Moving a test file out of the tests
      Given a fix whose patch renames "foo_test.go" to "foo.txt" with no line changed
      When the fixed rules judge it
      Then the verdict is "ask"
      And the reason is "It moves a test file out of the tests (foo_test.go)."

  Rule: R5 A fix with more than 60 changed lines waits for you; 60 or fewer is left to the classifier

    @TEND-010 @unit
    Scenario Outline: The line limit
      Given a fix whose patch changes file "src/a.go" with <added> added and <removed> removed lines
      When the fixed rules judge it
      Then a fixed rule holds it: <held>
      And the reason is <reason>
      Examples:
        | row | added | removed | held  | reason                                                    |
        | a   | 30    | 29      | "no"  | ""                                                        |
        | b   | 30    | 30      | "no"  | ""                                                        |
        | c   | 31    | 30      | "yes" | "It changes 61 lines; more than 60 always waits for you." |

    @TEND-011 @unit
    Example: Lines count across every file of the fix
      Given a fix whose patch changes file "src/a.go" with 20 added and 20 removed lines
      And the same patch changes file "src/b.go" with 11 added and 10 removed lines
      When the fixed rules judge it
      Then the verdict is "ask"
      And the reason is "It changes 61 lines; more than 60 always waits for you."

  Rule: R6 A fix Docket cannot read in full waits for you
    Always: a patch longer than 20000 characters waits, so the classifier never judges part of a change

    @TEND-012 @unit
    Scenario Outline: Unreadable fixes
      Given a fix whose patch is <patch>
      When the fixed rules judge it
      Then the verdict is "ask"
      And the reason is <reason>
      Examples:
        | row | patch                                          | reason                                                                 |
        | a   | "empty"                                        | "Docket could not read this change, so it cannot judge it."            |
        | b   | "a binary change to logo.png"                  | "It changes a binary file (logo.png)."                                 |
        | c   | "a mode change to run.sh with no line changed" | "It changes run.sh without changing a line: a mode, a link or a move." |

    @TEND-013 @unit
    Scenario Outline: The patch length limit
      Given a fix whose patch changes 2 lines of file "src/a.go" and is <length> characters long
      When the fixed rules judge it
      Then a fixed rule holds it: <held>
      And the reason is <reason>
      Examples:
        | row | length | held  | reason                                     |
        | a   | 20000  | "no"  | ""                                         |
        | b   | 20001  | "yes" | "The change is too long to judge in full." |

  Rule: R7 Resolving conflicts always waits for you

    @TEND-014 @unit
    Example: A merge of the base that resolves a conflict
      Given a "merge-base" step whose patch changes file "src/a.go" with 1 added and 1 removed line
      When the fixed rules judge it
      Then the verdict is "ask"
      And the reason is "Resolving a conflict is a judgment call about two people's changes."

  Rule: R8 A reply waits for you unless it agrees or gives plain information

    @TEND-015 @unit
    Scenario Outline: Reply stances
      Given a "reply" step with stance <stance>
      When the fixed rules judge it
      Then a fixed rule holds it: <held>
      And the reason is <reason>
      Examples:
        | row | stance     | held  | reason                                                            |
        | a   | "agrees"   | "no"  | ""                                                                |
        | b   | "informs"  | "no"  | ""                                                                |
        | c   | "asks"     | "yes" | "This reply asks a question back to a reviewer, in your name."    |
        | d   | "declines" | "yes" | "This reply declines what was asked of a reviewer, in your name." |

  Rule: R9 Saying a request is done, or closing its thread, goes ahead alone only when a fix in the same plan that goes ahead alone answers that thread
    Always: a reply or resolve about a fix that waits for you waits with it
    Always: a fix that builds on a held fix waits with it

    @TEND-016 @unit
    Scenario Outline: Replies and resolves with no fix that runs alone
      Given a plan whose only step is a <kind> on thread "T1"
      When the gate judges the step in mode "auto"
      Then the verdict is "ask"
      And the reason is "No step in this plan that runs on its own fixes this thread."
      Examples:
        | row | kind                       |
        | a   | "resolve"                  |
        | b   | "reply with stance agrees" |

    @TEND-017 @unit
    Example: A fix for another thread does not let a resolve through
      Given a plan with fix "a0" for thread "T2" that goes ahead alone
      And then a resolve on thread "T1"
      When the gate judges the resolve in mode "auto"
      Then the verdict is "ask"

    @TEND-018 @unit
    Example: A reply about a held fix waits with it
      Given a plan with fix "a4" for thread "T1" that waits for you
      And then a reply on thread "T1" with stance "informs"
      When the gate judges the reply in mode "auto"
      Then the verdict is "ask"
      And the reason is "It is about a4, which waits for you."

    @TEND-019 @unit
    Example: A fix built on a held fix waits with it
      Given a plan whose fix "a1" waits for you
      And then a second fix "a2"
      When the gate judges "a2" in mode "auto"
      Then the verdict is "ask"
      And the reason is "It builds on a1, which waits for you."

  Rule: R10 Every step no fixed rule holds goes to the classifier, and anything but a clear "auto" from it is "ask"
    Always: the classifier is shown the step's real patch
    Not: a classifier that fails, rambles or answers something else lets a step through

    @TEND-020 @unit
    Scenario Outline: The classifier's answer
      Given a fix of 2 changed lines in file "src/cache.go"
      And the classifier replies <reply>
      When the classifier judges it
      Then the verdict is <decision>
      And the reason is <reason>
      Examples:
        | row | reply                                                             | decision | reason                                     |
        | a   | "text, then a JSON object with decision auto and reason a rename" | "auto"   | "a rename"                                 |
        | b   | "a JSON object with decision auto and no reason"                  | "auto"   | "Small and clearly asked for."             |
        | c   | "a JSON object with decision ask and reason changes behaviour"    | "ask"    | "changes behaviour"                        |
        | d   | "a JSON object with decision ask and no reason"                   | "ask"    | "The classifier wants you to look."        |
        | e   | "the plain text sure, go ahead"                                   | "ask"    | "The classifier gave no verdict."          |
        | f   | "a JSON object with decision yes"                                 | "ask"    | "The classifier gave no verdict."          |
        | g   | "an error agent died"                                             | "ask"    | "The classifier could not run: agent died" |

    @TEND-021 @unit
    Example: The classifier's prompt carries the real patch
      Given a fix whose patch changes file "src/cache.go" with 1 added and 1 removed line
      When the classifier prompt is made for it
      Then the prompt starts with "You decide whether one step an agent proposes"
      And the prompt contains "src/cache.go"

    @TEND-022 @unit
    Example: A rename a reviewer asked for goes ahead; a change to how something starts up waits
      Given my pull request "acme/ledger#318" in mode "auto"
      And the agent plans fix "a1", a rename in thread "T_318_1", and fix "a4", which makes a nil map at startup
      When I start a run and it finishes
      Then step "a1" has verdict "auto" and state "done"
      And step "a4" has verdict "ask" and state "waiting"
      And step "a4" is marked as a floor "false"
      And the reason for "a4" is "It changes how the cache starts up, not only something a reviewer named. Worth a look."

  Rule: R11 The mode in Settings decides how steps run: "auto" acts when safe, "ask" holds every step, "off" starts no run
    Always: the mode defaults to "auto"
    Always: a repository's own mode, when set, overrides the global one

    @TEND-023 @unit
    Example: Ask mode holds every step
      Given my pull request "acme/ledger#318" in mode "ask"
      When I start a run and it finishes
      Then every step has state "waiting"
      And step "a1" has reason "You asked to approve every step."

    @TEND-024 @unit
    Example: Off mode starts no run
      Given my pull request "acme/ledger#318" in mode "off"
      When I start a run
      Then the run is refused with "the agent is turned off for your pull requests here: change it in Settings"

    @TEND-025 @unit
    Scenario Outline: Global mode and per-repository override
      Given the global mode is <global>
      And repository "acme/ledger" has mode <repo>
      When the mode for "acme/ledger" is read
      Then it is <mode>
      Examples:
        | row | global | repo    | mode   |
        | a   | ""     | ""      | "auto" |
        | b   | "ask"  | ""      | "ask"  |
        | c   | "ask"  | "auto"  | "auto" |
        | d   | "auto" | "off"   | "off"  |
        | e   | "off"  | "ask"   | "ask"  |
        | f   | "ask"  | "bogus" | "ask"  |

  Rule: R12 Docket starts a run on its own when a reviewer comments, a check fails or the branch conflicts, once you have started a first run
    Always: a pull request Docket sees for the first time starts no run
    Not: a run starts on its own while steps from the last run still wait for you
    Not: a run starts on its own when nothing new happened
    Not: a run starts on its own in mode "off"

    @TEND-026 @unit
    Scenario Outline: What starts a run on its own
      Given my pull request that Docket has read before and that has had one run I started
      And now <event>
      When Docket reads it again in mode "auto"
      Then a run starts on its own: <starts>
      Examples:
        | row | event                                      | starts |
        | a   | "a reviewer comments in a new thread"      | "yes"  |
        | b   | "a check fails"                            | "yes"  |
        | c   | "the branch has conflicts"                 | "yes"  |
        | d   | "nothing new happened"                     | "no"   |
        | e   | "I am the last to comment in a new thread" | "no"   |

    @TEND-027 @unit
    Example: A pull request seen for the first time
      Given my pull request that Docket reads for the first time with a reviewer comment in thread "T1"
      When Docket reads it
      Then a run starts on its own: "no"

    @TEND-028 @unit
    Example: No run of mine yet
      Given my pull request that Docket has read before and that has never had a run
      And now a reviewer comments in a new thread
      When Docket reads it again in mode "auto"
      Then a run starts on its own: "no"

    @TEND-029 @unit
    Example: Steps still wait
      Given my pull request whose last run has 1 step waiting for me
      And now a reviewer comments in a new thread
      When Docket reads it again in mode "auto"
      Then a run starts on its own: "no"

    @TEND-030 @unit
    Example: Starting a run by hand while steps wait
      Given my pull request "acme/ledger#318" whose last run has steps "a4" and "a5" waiting for me
      When I start a run
      Then the run is refused with "steps from the last run still wait for you: approve or send them back first"

  Rule: R13 After three runs in a row that Docket started on its own, it starts no more until you approve, send back or undo a step, or start a run yourself
    Always: an event that arrives while no run can start still starts one later

    @TEND-031 @unit
    Scenario Outline: The run cap
      Given my pull request that has had <runs> auto runs in a row
      And now a reviewer comments in a new thread
      When Docket reads it again in mode "auto"
      Then a run starts on its own: <starts>
      Examples:
        | row | runs | starts |
        | a   | 2    | "yes"  |
        | b   | 3    | "no"   |

    @TEND-032 @unit
    Scenario Outline: What lifts the cap
      Given my pull request that has had 3 auto runs in a row
      And then I <act>
      And now a reviewer comments in a new thread
      When Docket reads it again in mode "auto"
      Then a run starts on its own: "yes"
      Examples:
        | row | act                        |
        | a   | "approve a waiting step"   |
        | b   | "send back a waiting step" |
        | c   | "undo a step"              |
        | d   | "start a run myself"       |

    @TEND-033 @unit
    Example: A comment that came in while capped counts once the cap lifts
      Given my pull request that has had 3 auto runs in a row
      And a reviewer comments in a new thread, which starts no run
      When I approve a waiting step and Docket reads it again in mode "auto"
      Then a run starts on its own: "yes"

  Rule: R14 Steps that go ahead push new commits on top of your branch, never with force; if you pushed meanwhile, nothing is pushed

    @TEND-034 @unit
    Example: A pushed fix moves the branch to its commit
      Given my pull request "acme/ledger#318" in mode "auto"
      When I start a run and it finishes
      Then step "a1" has result "Pushed demo-fix-rename-currencymeta."
      And the pull request's head is "demo-fix-rename-currencymeta"

    @TEND-035 @unit
    Example: A push after someone else pushed
      Given a fix that goes ahead alone on a branch someone pushed to after the run began
      When Docket pushes it
      Then the step has state "failed"
      And its result is "someone pushed to the branch meanwhile, so nothing was pushed"
      And the branch on GitHub is unchanged at "the commit someone else pushed"

  Rule: R15 A waiting step is pushed or posted when you approve it, with your edit to a reply's text, or sent back with a note the agent plans again with
    Always: sending back a fix also skips the later waiting commits and the replies about its threads
    Always: sending back the last waiting step starts the next run with your note

    @TEND-036 @unit
    Example: Approving an edited reply
      Given my pull request "acme/ledger#318" whose last run has reply "a5" waiting for me
      When I approve "a5" with the text "Hourly for now. Configurable in a follow-up?"
      Then step "a5" has state "done"
      And its body is "Hourly for now. Configurable in a follow-up?"

    @TEND-037 @unit
    Example: An unknown choice
      Given my pull request "acme/ledger#318" whose last run has step "a4" waiting for me
      When I answer "a4" with the choice "explode"
      Then the answer is refused with an error naming "unknown choice" and "explode"

    @TEND-038 @unit
    Example: Sending back the last waiting step
      Given my pull request "acme/ledger#318" whose last run has only fix "a4" waiting for me
      When I send back "a4" with the note "Not at startup."
      Then step "1.a4" has state "rejected"
      And a second run starts with the note "The author sent it back: Not at startup."

    @TEND-039 @unit
    Example: Sending back a step that is not waiting
      Given my pull request "acme/ledger#318" whose step "a1" is "done"
      When I send back "a1" with the note "No."
      Then the answer is refused with "that step is not waiting for you"

  Rule: R16 Everything the agent carried out can be undone: a fix by a revert commit on top, a reply by deleting it, a resolve by reopening the thread
    Not: a re-run or a branch update is undone
    Not: a step is undone twice

    @TEND-040 @unit
    Scenario Outline: Undo by kind
      Given my pull request with a <kind> step that Docket carried out
      When I undo it
      Then the step has state "undone"
      And <effect>
      Examples:
        | row | kind         | effect                                                       |
        | a   | "fix"        | "the branch head is a new revert commit on top of the fix"   |
        | b   | "merge-base" | "the branch head is a new revert commit on top of the merge" |
        | c   | "reply"      | "the posted reply is deleted"                                |
        | d   | "resolve"    | "the thread is open again"                                   |

    @TEND-041 @unit
    Scenario Outline: Steps that cannot be undone
      Given my pull request with a <kind> step in state <state>
      When I undo it
      Then the undo is refused with <message>
      Examples:
        | row | kind            | state     | message                                          |
        | a   | "rerun"         | "done"    | "that step cannot be undone"                     |
        | b   | "update-branch" | "done"    | "that step cannot be undone"                     |
        | c   | "fix"           | "waiting" | "only a step that was carried out can be undone" |
        | d   | "fix"           | "undone"  | "only a step that was carried out can be undone" |

    @TEND-042 @unit
    Example: A step from an earlier run can still be undone
      Given my pull request "acme/ledger#318" on its second run, whose first run pushed fix "a1"
      When I undo "1.a1"
      Then step "1.a1" has state "undone"

  Rule: R17 A plan the agent writes is checked before any step runs, and every problem is named so the agent can fix it

    @TEND-043 @unit
    Scenario Outline: Plan problems
      Given a plan with threads "T1" and "T2", check "C1" and finding "d1"
      And <flaw>
      When the plan is checked
      Then there is 1 problem and it mentions <word>
      Examples:
        | row | flaw                                        | word      |
        | a   | "a step of kind deploy"                     | "kind"    |
        | b   | "a reply on thread T9"                      | "T9"      |
        | c   | "a fix with no commit"                      | "commit"  |
        | d   | "a fix whose commit zzz is not on the head" | "zzz"     |
        | e   | "a fix that answers no thread or check"     | "answers" |
        | f   | "two steps with the id a1"                  | "a1"      |
        | g   | "a reply with an empty body"                | "body"    |
        | h   | "a reply with no stance"                    | "stance"  |
        | i   | "a re-run of check C9"                      | "C9"      |
        | j   | "a fix for finding d9"                      | "d9"      |

    @TEND-044 @unit
    Example: A plan in a Markdown code fence is read
      Given plan text "```json" then a plan with summary "s" then "```"
      When it is read
      Then the plan's summary is "s"

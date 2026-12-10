Feature: A context page grounded in the code
  Prefix: FIG
  The context page points at code. Each step of its path and each fact can name the lines it rests on, and Docket checks they exist and prints them under the claim, so the reviewer reads the code and not the agent's account of it.

  Terms:
    problem: one line of text Docket returns, in words the agent can act on
    single quotes: in this spec a name Docket puts in double quotes is written in single quotes, so 'a.go' stands for the text "a.go" with double quotes
    at: where a step or a fact points: "path:line" or "path:start-end" in the head checkout, or the same after "base:" for the base checkout
    head files: the head checkout holds "a.go" with the 20 lines "a1" to "a20" and "b.go" with the 3 lines "b1" to "b3"; the base checkout holds "a.go" with the 2 lines "old1" and "old2"; the diff changes "a.go" only
    good context: title "How it works", path steps "Queue" (not changed, no at) and "deliver()" (changed, at "a.go:2"), and one fact "It retries." with at "a.go:3-4"

  Rule: R10 Where a context's step or fact names an at, the lines must exist, and Docket copies them into the brief
    Always: an at quotes at most 12 lines
    Always: the copied lines carry their path, their side and the number of their first line

    @FIG-017 @unit
    Example: Lines are copied from the head and from the base
      Given the head files
      And the good context with a second fact "It used to stop." with at "base:a.go:1-2"
      When the context is grounded
      Then the number of problems is 0
      And step "deliver()" quotes "a.go" on "head" from line 2: "a2"
      And fact 1 quotes "a.go" on "head" from line 3: "a3 / a4"
      And fact 2 quotes "a.go" on "base" from line 1: "old1 / old2"

    @FIG-018 @unit
    Scenario Outline: An at that does not hold
      Given the head files
      And the good context with fact 1's at set to <at>
      When the context is grounded
      Then the problems are <problems>
      Examples:
        | row | at            | problems                                                                       |
        | a   | "nope.go:1"   | "context: fact 1: 'nope.go' is not in the head checkout"                       |
        | b   | "b.go:4"      | "context: fact 1: 'b.go:4' is past the end of the file, which has 3 lines"     |
        | c   | "b.go:3"      | ""                                                                             |
        | d   | "a.go"        | "context: fact 1: 'a.go' names no line: write path:line or path:start-end"     |
        | e   | "a.go:1-13"   | "context: fact 1: 'a.go:1-13' quotes 13 lines: quote at most 12"               |
        | f   | "a.go:1-12"   | ""                                                                             |
        | g   | "a.go:5-4"    | "context: fact 1: 'a.go:5-4' names no line: write path:line or path:start-end" |
        | h   | "base:b.go:1" | "context: fact 1: 'b.go' is not in the base checkout"                          |
        | i   | "a.go:0"      | "context: fact 1: 'a.go:0' names no line: write path:line or path:start-end"   |

  Rule: R11 A context's path is left out or has 2 to 7 steps, at least one of them changed, and a changed step points at a file in the diff
    Not: exactly one changed step
    Not: a step outside this repository needs an at

    @FIG-019 @unit
    Scenario Outline: Paths
      Given the head files
      And the good context with <change>
      When the context is grounded
      Then the problems are <problems>
      Examples:
        | row | change                                        | problems                                                                             |
        | a   | "no path"                                     | ""                                                                                   |
        | b   | "only the step 'deliver()'"                   | "context: the path has 1 step: give 2 to 7, or leave the path out"                   |
        | c   | "8 steps, the last one 'deliver()'"           | "context: the path has 8 steps: give 2 to 7, or leave the path out"                  |
        | d   | "7 steps, the last one 'deliver()'"           | ""                                                                                   |
        | e   | "step 'deliver()' not changed"                | "context: no step of the path is marked changed: mark each step this change touches" |
        | f   | "step 'deliver()' with no at"                 | "context: step 'deliver()' is marked changed but has no at"                          |
        | g   | "step 'deliver()' with at 'b.go:1'"           | "context: step 'deliver()' is marked changed, but 'b.go' is not a file in the diff"  |
        | h   | "step 'Queue' also changed, with at 'a.go:9'" | ""                                                                                   |

  Rule: R12 A context has at least one fact that points at code, and every fact has an at or a source
    @FIG-020 @unit
    Scenario Outline: Facts
      Given the head files
      And the good context with <change>
      When the context is grounded
      Then the problems are <problems>
      Examples:
        | row | change                                                      | problems                                                        |
        | a   | "fact 1 with no at and the source 'docs/runbook.md'"        | "context: no fact points at code: give at least one fact an at" |
        | b   | "a second fact 'Docs are silent.' with source 'PR #12'"     | ""                                                              |
        | c   | "a second fact 'Docs are silent.' with no at and no source" | "context: fact 2 has neither an at nor a source"                |
        | d   | "no facts"                                                  | "context: no fact points at code: give at least one fact an at" |

    @FIG-021 @unit
    Example: A brief with no context has nothing to ground
      Given the head files
      And a brief with no context
      When the context is grounded
      Then the number of problems is 0

  Rule: R14 A brief whose context does not hold up is sent back like any other brief that fails
    @FIG-024 @unit
    Example: An agent that points its context at a file that is not there
      Given an agent named "test agent" that writes, on every try, a brief whose context has one fact with at "nope.go:1"
      When the pull request is read
      Then the agent is prompted 3 times
      And the review's status is "failed"
      And its error contains "context: fact 1: 'nope.go' is not in the head checkout"

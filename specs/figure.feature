Feature: Before and after figures and a context page grounded in the code
  Prefix: FIG
  A before and after shows one scenario on the base and on the head. The agent does not draw it: it runs one probe through the sides command, which runs it in both checkouts and records what each printed, and Docket builds the figure from that recording. Only a recording or a pair of saved screenshots makes a figure measured.
  The context page points at code. Each step of its path and each fact can name the lines it rests on, and Docket checks they exist and prints them under the claim, so the reviewer reads the code and not the agent's account of it.

  Terms:
    recording: what the sides command saved for one probe: its name, its form, the command, and for the base and the head what the command printed and its exit code
    form: how a recording's output is read: "text", "table" or "timeline"
    problem: one line of text Docket returns, in words the agent can act on
    single quotes: in this spec a name Docket puts in double quotes is written in single quotes, so 'a.go' stands for the text "a.go" with double quotes
    lines: a recording's output is written here as its lines joined by " / "
    at: where a step or a fact points: "path:line" or "path:start-end" in the head checkout, or the same after "base:" for the base checkout
    head files: the head checkout holds "a.go" with the 20 lines "a1" to "a20" and "b.go" with the 3 lines "b1" to "b3"; the base checkout holds "a.go" with the 2 lines "old1" and "old2"; the diff changes "a.go" only
    good context: title "How it works", path steps "Queue" (not changed, no at) and "deliver()" (changed, at "a.go:2"), one fact "It retries." with at "a.go:3-4", no before and after

  Rule: R1 The sides command runs one command in the base checkout and then in the head checkout, and saves what each printed under the out directory
    Always: each run has the environment variable DOCKET_SIDE set to "base" or "head"
    Always: what a side printed is its standard output and standard error together
    Always: the recording is saved as sides/NAME.json under the out directory, and loading it by name gives the same recording back

    @FIG-001 @unit
    Example: A probe that prints which side it is on
      Given a base checkout and a head checkout
      When the command "sh -c 'echo side=$DOCKET_SIDE; pwd'" is recorded as "which" in the form "text"
      Then the base side printed "side=base" and then the path of the base checkout
      And the head side printed "side=head" and then the path of the head checkout
      And loading "which" from the out directory gives the command "sh -c 'echo side=$DOCKET_SIDE; pwd'"

    @FIG-002 @unit
    Example: Exit codes are kept
      Given a base checkout that holds a file "flag" and a head checkout that does not
      When the command "test -f flag" is recorded as "flag" in the form "text"
      Then the base side's exit code is 0
      And the head side's exit code is 1

  Rule: R2 A recording needs a name of lowercase letters, digits and hyphens, a known form and a command, and is refused before anything runs when one is missing
    @FIG-003 @unit
    Scenario Outline: Refused recordings
      Given a base checkout and a head checkout
      When the command <command> is recorded as <name> in the form <form>
      Then it is refused with <error>
      And the number of files under the out directory is 0
      Examples:
        | row | command  | name       | form    | error                                                              |
        | a   | "echo x" | ""         | "text"  | "give the recording a name: lowercase letters, digits and hyphens" |
        | b   | "echo x" | "My Probe" | "text"  | "the name 'My Probe' is not lowercase letters, digits and hyphens" |
        | c   | "echo x" | "p"        | "chart" | "the form must be text, table or timeline, not 'chart'"            |
        | d   | ""       | "p"        | "text"  | "there is no command to run: put it after --"                      |
        | e   | "echo x" | "../p"     | "text"  | "the name '../p' is not lowercase letters, digits and hyphens"     |

  Rule: R3 A text recording becomes a figure with each side's output as its text
    Always: the figure is measured
    Always: the figure carries the two exit codes when they differ, and none when they are the same

    @FIG-004 @unit
    Example: Two different outputs
      Given a "text" recording "resp" where base printed "status: 200" with exit 0 and head printed "status: 404" with exit 0
      When its figure is built
      Then the number of problems is 0
      And the figure's kind is "text"
      And the figure is measured "yes"
      And the before text is "status: 200" and the after text is "status: 404"
      And the figure's exit codes are "none"

    @FIG-005 @unit
    Example: The same output with different exit codes is still a difference
      Given a "text" recording "exit" where base printed "done" with exit 0 and head printed "done" with exit 2
      When its figure is built
      Then the number of problems is 0
      And the figure's exit codes are "0, 2"

  Rule: R4 A recording whose two sides are the same shows no change, so it is a problem and not a figure
    @FIG-006 @unit
    Scenario Outline: Recordings that show nothing
      Given a <form> recording "same" where base printed <base> with exit 0 and head printed <head> with exit 0
      When its figure is built
      Then the problems are <problems>
      Examples:
        | row | form       | base            | head            | problems                                                                                                                                          |
        | a   | "text"     | "ok"            | "ok"            | "recording 'same': base and head printed the same thing, so it shows no change: pick a case where they differ, or leave the before and after out" |
        | b   | "table"    | "rows: 3"       | "rows: 3"       | "recording 'same': base and head printed the same thing, so it shows no change: pick a case where they differ, or leave the before and after out" |
        | c   | "timeline" | "@0..5 w: POST" | "@0..5 w: POST" | "recording 'same': base and head printed the same thing, so it shows no change: pick a case where they differ, or leave the before and after out" |

  Rule: R5 A table recording is read as one "label: value" per line, and Docket computes which rows changed
    Always: rows keep the order of the base's lines, then the labels only the head printed
    Always: a label one side did not print has an empty value on that side and counts as changed
    Always: blank lines are skipped
    Not: the agent says which rows changed

    @FIG-007 @unit
    Example: Rows from two outputs
      Given a "table" recording "cost" where base printed "requests: 1 / slot held: 5 s / status: failed" with exit 0 and head printed "requests: 5 / slot held: 40 s / status: failed / retries: 4" with exit 0
      When its figure is built
      Then the number of problems is 0
      And the figure's kind is "table"
      And the rows are "requests | 1 | 5 | changed; slot held | 5 s | 40 s | changed; status | failed | failed | same; retries |  | 4 | changed"

    @FIG-008 @unit
    Scenario Outline: Lines that are not rows
      Given a "table" recording "bad" where base printed <base> with exit 0 and head printed <head> with exit 0
      When its figure is built
      Then the problems are <problems>
      Examples:
        | row | base                 | head       | problems                                                       |
        | a   | "requests: 1 / oops" | "x: 2"     | "recording 'bad': base line 2 is not 'label: value': oops"     |
        | b   | "x: 1"               | "no colon" | "recording 'bad': head line 1 is not 'label: value': no colon" |

  Rule: R6 A timeline recording is read as one event per line, "@time lane: label" for an instant and "@from..to lane: label" for a span, and Docket lays out the lanes and the scale
    Always: a span whose label starts with "~" is a wait, and the "~" is not part of its label
    Always: both sides get the same lanes in the same order: the base's lanes in the order they first appear, then lanes only the head has
    Always: the figure's max is the largest time on either side
    Always: blank lines are skipped
    Not: the agent writes coordinates, lanes or a max in the brief

    @FIG-009 @unit
    Example: A retry loop on the head
      Given a "timeline" recording "retry" where base printed "@0..5 Worker slot: POST / @5 Worker slot: failed" with exit 0 and head printed "@0..5 Worker slot: POST / @5..6 Worker slot: ~backoff / @6..11 Worker slot: POST / @6 Endpoint: evt_81" with exit 0
      When its figure is built
      Then the number of problems is 0
      And the figure's kind is "timeline"
      And the figure's max is 11
      And the base lanes are "Worker slot: span 0-5 work POST, mark 5 failed; Endpoint: empty"
      And the head lanes are "Worker slot: span 0-5 work POST, span 5-6 wait backoff, span 6-11 work POST; Endpoint: mark 6 evt_81"

    @FIG-010 @unit
    Scenario Outline: Lines that are not events
      Given a "timeline" recording "bad" where base printed <base> with exit 0 and head printed "@0..1 w: x" with exit 0
      When its figure is built
      Then the problems are <problems>
      Examples:
        | row | base            | problems                                                                                           |
        | a   | "started"       | "recording 'bad': base line 1 is not '@time lane: label' or '@from..to lane: label': started"      |
        | b   | "@5..2 w: back" | "recording 'bad': base line 1 ends before it starts: @5..2 w: back"                                |
        | c   | "@-1 w: early"  | "recording 'bad': base line 1 is not '@time lane: label' or '@from..to lane: label': @-1 w: early" |

  Rule: R7 A before and after in the brief that names a recording is replaced by that recording's figure, keeping the agent's title, scenario and each side's summary
    Always: the figure keeps the recording's name and command, so the reviewer can see how it was made
    Always: a problem names where the figure sits, "decision ID" or "context", the way the brief's other problems do

    @FIG-011 @unit
    Example: A decision's figure comes from its recording
      Given a brief whose decision "d1" has a before and after naming the recording "resp", titled "A missing user" with scenario "GET /users/9 for a user that does not exist."
      And a "text" recording "resp" of the command "curl -s localhost/users/9" where base printed "200" with exit 0 and head printed "404" with exit 0
      When the brief's figures are filled in
      Then the number of problems is 0
      And decision "d1"'s figure has kind "text", before text "200" and after text "404"
      And decision "d1"'s figure is measured "yes"
      And decision "d1"'s figure has title "A missing user" and scenario "GET /users/9 for a user that does not exist."
      And decision "d1"'s figure has command "curl -s localhost/users/9"

    @FIG-012 @unit
    Example: A timeline keeps the summaries the agent wrote for each side
      Given a brief whose context has a before and after naming the recording "retry", with scenario "An endpoint that never answers.", before summary "1 request." and after summary "2 requests."
      And a "timeline" recording "retry" where base printed "@0..5 w: POST" with exit 0 and head printed "@0..5 w: POST / @6..11 w: POST" with exit 0
      When the brief's figures are filled in
      Then the number of problems is 0
      And the context's figure has before summary "1 request." and after summary "2 requests."
      And the context's figure has max 11

    @FIG-013 @unit
    Scenario Outline: Figures that cannot be built from a recording
      Given a brief whose decision "d1" has a before and after naming the recording <run> with scenario <scenario>
      And a "text" recording "same" where base printed "ok" with exit 0 and head printed "ok" with exit 0
      And a "text" recording "resp" where base printed "200" with exit 0 and head printed "404" with exit 0
      When the brief's figures are filled in
      Then the problems are <problems>
      Examples:
        | row | run    | scenario  | problems                                                                                                                                                       |
        | a   | "nope" | "A case." | "decision d1: there is no recording 'nope': run the sides command first and use the name you gave it"                                                          |
        | b   | "same" | "A case." | "decision d1: recording 'same': base and head printed the same thing, so it shows no change: pick a case where they differ, or leave the before and after out" |
        | c   | "resp" | " "       | "decision d1: the before and after has no scenario: name the exact case shown, in one sentence"                                                                |

  Rule: R8 A before and after with no recording is reasoned, never measured, and is a text or a table that shows a difference
    Always: Docket computes which rows of a table changed
    Not: a timeline written by hand
    Not: the agent's own "measured" is kept

    @FIG-014 @unit
    Example: A hand-written table is marked reasoned and its changed rows are worked out
      Given a brief whose decision "d1" has a table before and after with scenario "A case.", marked measured, with rows "calls | 1 | 5 | marked same; status | ok | ok | marked changed"
      When the brief's figures are filled in
      Then the number of problems is 0
      And decision "d1"'s figure is measured "no"
      And decision "d1"'s rows are "calls | 1 | 5 | changed; status | ok | ok | same"

    @FIG-015 @unit
    Scenario Outline: Hand-written figures that are sent back
      Given a brief whose decision "d1" has a hand-written before and after: <figure>
      When the brief's figures are filled in
      Then the problems are <problems>
      Examples:
        | row | figure                                                           | problems                                                                                                   |
        | a   | "a table with scenario 'A case.' and the one row 'x, 1, 1'"      | "decision d1: the table shows no difference between base and head"                                         |
        | b   | "a text with scenario 'A case.', before 'same' and after 'same'" | "decision d1: the two texts are the same, so they show no change"                                          |
        | c   | "a timeline with scenario 'A case.' and one lane on each side"   | "decision d1: a timeline comes from a recording: run the sides command with --as timeline, or use a table" |
        | d   | "a text with no scenario, before 'a' and after 'b'"              | "decision d1: the before and after has no scenario: name the exact case shown, in one sentence"            |
        | e   | "a text with scenario 'A case.', before 'a' and after 'b'"       | ""                                                                                                         |

  Rule: R9 An image before and after names two screenshots saved under the out directory, and is measured when both are there
    @FIG-016 @unit
    Scenario Outline: Screenshots
      Given the out directory holds the file "before.png"
      And a brief whose decision "d1" has an image before and after with scenario "The empty cart." naming <before> and <after>
      When the brief's figures are filled in
      Then the problems are <problems>
      And decision "d1"'s figure is measured <measured>
      Examples:
        | row | before       | after        | problems                                                                 | measured |
        | a   | "before.png" | "before.png" | ""                                                                       | "yes"    |
        | b   | "before.png" | "after.png"  | "decision d1: the image 'after.png' is not in the out directory"         | "no"     |
        | c   | ""           | "before.png" | "decision d1: an image before and after needs a screenshot of each side" | "no"     |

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

  Rule: R13 The reading prompt tells the agent how to run the sides command when running code is on, and leaves the command out when it is off
    @FIG-022 @unit
    Scenario Outline: The sides command in the prompt
      Given a review whose base is "/r/base", head "/r/head" and out directory "/r/out", with Docket installed at "/opt/docket"
      When the reading prompt is written with running code <code>
      Then the prompt mentions "/opt/docket sides --base /r/base --head /r/head --out /r/out" <mentioned>
      Examples:
        | row | code  | mentioned |
        | a   | "on"  | "yes"     |
        | b   | "off" | "no"      |

  Rule: R14 A brief whose figures or context do not hold up is sent back like any other brief that fails
    @FIG-023 @unit
    Example: An agent that keeps naming a recording it never made
      Given an agent named "test agent" that writes, on every try, a brief whose decision "d1" has a before and after naming the recording "nope"
      When the pull request is read
      Then the agent is prompted 3 times
      And the review's status is "failed"
      And its error contains "decision d1: there is no recording 'nope'"

    @FIG-024 @unit
    Example: An agent that points its context at a file that is not there
      Given an agent named "test agent" that writes, on every try, a brief whose context has one fact with at "nope.go:1"
      When the pull request is read
      Then the agent is prompted 3 times
      And the review's status is "failed"
      And its error contains "context: fact 1: 'nope.go' is not in the head checkout"

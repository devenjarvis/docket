Feature: Validating the agent's brief and parsing the diff
  Prefix: BRIEF
  The agent reads a pull request and writes brief.json. Docket parses the diff itself, checks the brief against it, and sends a brief that does not hold up back to the agent with the list of problems, twice at most.
  Docket counts the changed lines in each section from the diff, so the reviewer never relies on the agent's arithmetic.

  Terms:
    problem: one line of text the validator returns, in words the agent can act on
    single quotes: in this spec a name the validator puts in double quotes is written in single quotes, so 'a.go' stands for the text "a.go" with double quotes
    two-file diff: a diff of "a.go", whose one hunk adds new line 1, and "b.go", with no hunks
    good brief: summary "Does a thing."; section "s1", judgment, titled "A", naming "a.go"; section "s2", mechanical, titled "B", proof "trees equal", naming "b.go"; claim "c1" contradicted, evidence "probe", decision "d1"; decision "d1" in section "s1", title "It is not safe.", headline "Not safe.", question "Accept?", rule "R01", option "a" blocking with comment "Fix it." and option "b" accept, anchor "a.go" line 1, one probe evidence
    given rules: the ids of the rules the agent was handed, here "R01" unless an example says otherwise
    sample diff: "a.txt" with one hunk "@@ -1,6 +1,7 @@ func top()": context "one", removes "two" and "three", adds "TWO", "THREE" and "three and a half", context "four", "five" and "six"; then "old.go" renamed to "new.go" with one hunk at line 10 replacing "y" with "z" between context "x" and "w"; then "gone.txt" deleted, removing "bye" and "now"

  Rule: R1 A brief that holds up has no problems, and one that does not gets every problem at once
    Always: the problems come back in one list, in the order the brief is read: summary, sections, uncovered files, decisions, claims, rule hits, context

    @BRIEF-001 @unit
    Example: The good brief passes
      Given the good brief
      When it is validated against the two-file diff with given rules "R01"
      Then the number of problems is 0

    @BRIEF-002 @unit
    Example: Several problems are all reported together
      Given the good brief with summary " " and section "s2" with no proof
      When it is validated against the two-file diff with given rules "R01"
      Then the problems are "summary is empty; section 's2' is mechanical but gives no proof: say what you ran or compared, or make it judgment"

  Rule: R2 A brief needs a summary and at least one section
    @BRIEF-003 @unit
    Scenario Outline: Brief-level problems
      Given the good brief with <change>
      When it is validated against the two-file diff with given rules "R01"
      Then the problems are <problems>
      Examples:
        | row | change                                    | problems                                                                                                            |
        | a   | "summary set to blank spaces"             | "summary is empty"                                                                                                  |
        | b   | "no sections, no decisions and no claims" | "sections is empty: every changed file must appear in a section; these changed files are in no section: a.go, b.go" |

  Rule: R3 Every changed file in the diff appears in some section, and the problem names the missing files, at most 12 of them
    Always: past 12 missing files, the list ends with "and N more" for the rest

    @BRIEF-004 @unit
    Example: One changed file in no section
      Given the good brief without section "s2"
      When it is validated against the two-file diff with given rules "R01"
      Then the problems are "these changed files are in no section: b.go"

    @BRIEF-005 @unit
    Scenario Outline: The list of missing files is cut at 12
      Given a brief with summary "x" and no sections
      And a diff of <count> files named "f0.go", "f1.go" and so on
      When it is validated with no given rules
      Then the problem about missing files is <problem>
      Examples:
        | row | count | problem                                                                                                                                   |
        | a   | 12    | "these changed files are in no section: f0.go, f1.go, f2.go, f3.go, f4.go, f5.go, f6.go, f7.go, f8.go, f9.go, f10.go, f11.go"             |
        | b   | 13    | "these changed files are in no section: f0.go, f1.go, f2.go, f3.go, f4.go, f5.go, f6.go, f7.go, f8.go, f9.go, f10.go, f11.go, and 1 more" |
        | c   | 14    | "these changed files are in no section: f0.go, f1.go, f2.go, f3.go, f4.go, f5.go, f6.go, f7.go, f8.go, f9.go, f10.go, f11.go, and 2 more" |

  Rule: R4 A renamed file can be named by its new path or its old path, and either one counts as covering it
    Not: a section that names a renamed file by its old path leaves that file in no section

    @BRIEF-006 @unit
    Scenario Outline: A section names a renamed file
      Given the sample diff, cut to the renamed file
      And a brief with summary "x" and one judgment section "s1" titled "Rename" naming <path>
      When it is validated with no given rules
      Then the number of problems is 0
      Examples:
        | row | path     |
        | a   | "new.go" |
        | b   | "old.go" |

  Rule: R5 Each section has a unique id, a kind of judgment, skim or mechanical, a title, files that are in the diff, and valid line ranges; skim and mechanical sections give their proof
    @BRIEF-007 @unit
    Scenario Outline: Section problems
      Given the good brief with <change>
      When it is validated against the two-file diff with given rules "R01"
      Then the problems include <problem>
      Examples:
        | row | change                                        | problem                                                                                      |
        | a   | "section s2 id set to empty"                  | "sections[1] has no id"                                                                      |
        | b   | "section s2 id set to s1"                     | "section id 's1' is used twice"                                                              |
        | c   | "section s1 kind set to important"            | "section 's1': kind must be judgment, skim or mechanical, not 'important'"                   |
        | d   | "section s1 title set to empty"               | "section 's1' has no title"                                                                  |
        | e   | "section s2 kind set to skim and proof empty" | "section 's2' is skim but gives no proof: say what you ran or compared, or make it judgment" |
        | f   | "section s2 files removed"                    | "section 's2' lists no files"                                                                |
        | g   | "section s1 file path set to zzz.go"          | "section 's1' names 'zzz.go', which is not in the diff"                                      |

    @BRIEF-008 @unit
    Example: A judgment section needs no proof
      Given the good brief with section "s1" kind "judgment" and proof ""
      When it is validated against the two-file diff with given rules "R01"
      Then the number of problems is 0

    @BRIEF-009 @unit
    Scenario Outline: Line ranges run from start to end, starting at line 1
      Given the good brief with section "s1" naming "a.go" with range <start> to <end>
      When it is validated against the two-file diff with given rules "R01"
      Then the number of problems is <count>
      And the problems are <problems>
      Examples:
        | row | start | end | count | problems                                                                         |
        | a   | 0     | 5   | 1     | "section 's1': range [0 5] in 'a.go' is not [start, end] with 1 <= start <= end" |
        | b   | 1     | 1   | 0     | ""                                                                               |
        | c   | 5     | 4   | 1     | "section 's1': range [5 4] in 'a.go' is not [start, end] with 1 <= start <= end" |

  Rule: R6 Each decision has a unique id, a section that exists, a title and a question, and evidence
    @BRIEF-010 @unit
    Scenario Outline: Decision problems
      Given the good brief with <change>
      When it is validated against the two-file diff with given rules "R01"
      Then the problems include <problem>
      Examples:
        | row | change                              | problem                                                                                                    |
        | a   | "decision d1 id set to empty"       | "decisions[0] has no id"                                                                                   |
        | b   | "decision d1 added a second time"   | "decision id 'd1' is used twice"                                                                           |
        | c   | "decision d1 section set to nope"   | "decision 'd1': section 'nope' does not exist"                                                             |
        | d   | "decision d1 title set to empty"    | "decision 'd1' needs both a title (the finding, as a fact) and a question (what the reviewer must decide)" |
        | e   | "decision d1 question set to empty" | "decision 'd1' needs both a title (the finding, as a fact) and a question (what the reviewer must decide)" |
        | f   | "decision d1 evidence removed"      | "decision 'd1' has no evidence: show what you ran or read"                                                 |

  Rule: R7 A decision's headline is at most 48 characters, counted after trimming spaces
    @BRIEF-011 @unit
    Scenario Outline: Headline length
      Given the good brief with decision "d1" headline of <length> characters
      When it is validated against the two-file diff with given rules "R01"
      Then the problems are <problems>
      Examples:
        | row | length | problems                                                                           |
        | a   | 47     | ""                                                                                 |
        | b   | 48     | ""                                                                                 |
        | c   | 49     | "decision 'd1': the headline is 49 characters; keep it to a few words, at most 48" |

  Rule: R8 A decision offers at least two options with unique ids, each with an effect of blocking, accept or ask, and every blocking or ask option carries a draft comment
    Not: an accept option needs a comment

    @BRIEF-012 @unit
    Scenario Outline: Option problems
      Given the good brief with <change>
      When it is validated against the two-file diff with given rules "R01"
      Then the problems include <problem>
      Examples:
        | row | change                                      | problem                                                                         |
        | a   | "only option a kept"                        | "decision 'd1' needs at least two options"                                      |
        | b   | "option b id set to a"                      | "decision 'd1': option ids must be present and unique"                          |
        | c   | "option b id set to empty"                  | "decision 'd1': option ids must be present and unique"                          |
        | d   | "option b effect set to maybe"              | "decision 'd1' option 'b': effect must be blocking, accept or ask, not 'maybe'" |
        | e   | "option a comment set to empty"             | "decision 'd1' option 'a': a blocking option needs a draft comment"             |
        | f   | "option a effect set to ask, comment empty" | "decision 'd1' option 'a': an ask option needs a draft comment"                 |

  Rule: R9 A decision's anchor and hot lines point only at files in the diff
    @BRIEF-013 @unit
    Scenario Outline: Paths outside the diff
      Given the good brief with <change>
      When it is validated against the two-file diff with given rules "R01"
      Then the problems are <problems>
      Examples:
        | row | change                                 | problems                                                |
        | a   | "decision d1 anchor path set to zz.go" | "decision 'd1': anchor path 'zz.go' is not in the diff" |
        | b   | "decision d1 hot path q.go added"      | "decision 'd1': hot path 'q.go' is not in the diff"     |
        | c   | "decision d1 hot path b.go added"      | ""                                                      |

  Rule: R10 Decisions and rule hits cite only rules the agent was given, or "repo" for the repository's own conventions, and each rule hit is violated, passed or unclear
    @BRIEF-014 @unit
    Scenario Outline: Citing rules
      Given the good brief with <change>
      When it is validated against the two-file diff with given rules "R01"
      Then the problems are <problems>
      Examples:
        | row | change                                    | problems                                                     |
        | a   | "decision d1 rule set to R99"             | "decision 'd1' cites rule 'R99', which you were not given"   |
        | b   | "decision d1 rule set to repo"            | ""                                                           |
        | c   | "rule hit R02 with result violated added" | "ruleHits cites rule 'R02', which you were not given"        |
        | d   | "rule hit repo with result passed added"  | ""                                                           |
        | e   | "rule hit R01 with result ok added"       | "ruleHits 'R01': result must be violated, passed or unclear" |

  Rule: R11 Each claim has a status of proved, contradicted, unproven or unstated and evidence; a claim names only a decision that exists, and a contradicted claim always names one
    Always: the reviewer rules on every contradicted claim

    @BRIEF-015 @unit
    Scenario Outline: Claim problems
      Given the good brief with <change>
      When it is validated against the two-file diff with given rules "R01"
      Then the problems are <problems>
      Examples:
        | row | change                             | problems                                                                             |
        | a   | "claim c1 status set to maybe"     | "claim 'c1': status must be proved, contradicted, unproven or unstated, not 'maybe'" |
        | b   | "claim c1 evidence set to empty"   | "claim 'c1' has no evidence"                                                         |
        | c   | "claim c1 decision set to d9"      | "claim 'c1' points at decision 'd9', which does not exist"                           |
        | d   | "claim c1 decision set to empty"   | "claim 'c1' is contradicted but has no decision: the reviewer has to rule on it"     |
        | e   | "claim c1 proved with no decision" | ""                                                                                   |

  Rule: R12 A before and after on a decision or on the context page is a timeline, table, text or image, with what that kind needs, unless it names a recording to be built from
    Not: a before and after that names a recording is checked here; its figure comes from the recording
    Always: a timeline has before, after and a max above 0, and every span sits within 0 to max
    Always: a table has rows; text and image have a beforeText or an afterText

    @BRIEF-016 @unit
    Scenario Outline: Before and after problems
      Given the good brief with <change>
      When it is validated against the two-file diff with given rules "R01"
      Then the problems are <problems>
      Examples:
        | row | change                                                                                | problems                                                                           |
        | a   | "decision d1 beforeAfter of kind timeline with nothing else"                          | "decision d1: a timeline beforeAfter needs before, after and a max greater than 0" |
        | b   | "decision d1 timeline max 10, an empty after, and a before lane api spanning 2 to 11" | "decision d1: before lane 'api' has a span outside 0..max"                         |
        | c   | "decision d1 beforeAfter of kind table with no rows"                                  | "decision d1: a table beforeAfter needs rows"                                      |
        | d   | "decision d1 beforeAfter of kind text with no texts"                                  | "decision d1: a text beforeAfter needs beforeText and afterText"                   |
        | e   | "decision d1 beforeAfter of kind image with only afterText shot.png"                  | ""                                                                                 |
        | f   | "context beforeAfter of kind chart"                                                   | "context: beforeAfter kind must be timeline, table, text or image, not 'chart'"    |
        | g   | "decision d1 beforeAfter naming the recording resp, with no kind"                     | ""                                                                                 |

  Rule: R13 When a panel of lenses read the change, a decision credits only a lens that ran
    @BRIEF-017 @unit
    Scenario Outline: Crediting a lens
      Given a brief whose decision "d1" credits lens "x"
      And the lenses that ran are <ran>
      When its lenses are validated
      Then the problems are <problems>
      Examples:
        | row | ran                  | problems                                                                         |
        | a   | "tests, correctness" | "decision 'd1': lens 'x' is not one of the lenses that ran (correctness, tests)" |
        | b   | ""                   | "decision 'd1': lens 'x' did not run; leave lens empty"                          |
        | c   | "x"                  | ""                                                                               |

  Rule: R14 A brief is read as JSON, with or without a Markdown code fence around it
    @BRIEF-018 @unit
    Example: A fenced brief
      Given the file text "```json" then a line with the JSON summary "x" then a line "```"
      When it is parsed
      Then the summary is "x"

    @BRIEF-019 @unit
    Example: Text that is not JSON
      Given the file text "nope"
      When it is parsed
      Then the error starts with "brief.json is not valid JSON: "

  Rule: R15 The diff is read into files with a path, a status, and counts of added and removed lines
    Always: a renamed file keeps its new path as its path and its old path beside it
    Always: a deleted file keeps the path it had

    @BRIEF-020 @unit
    Scenario Outline: Files in the sample diff
      Given the sample diff
      When it is parsed
      Then file number <n> is <path> with status <status>, <added> lines added and <removed> removed
      Examples:
        | row | n | path       | status     | added | removed |
        | a   | 1 | "a.txt"    | "modified" | 3     | 2       |
        | b   | 2 | "new.go"   | "renamed"  | 1     | 1       |
        | c   | 3 | "gone.txt" | "deleted"  | 0     | 2       |

    @BRIEF-021 @unit
    Example: The old path of a renamed file
      Given the sample diff
      When it is parsed
      Then the renamed file's old path is "old.go"
      And looking up the path "old.go" finds the file "new.go"

    @BRIEF-022 @unit
    Example: A new file
      Given a diff of one file "fresh.go" with mode line "new file mode 100644" and a hunk "@@ -0,0 +1,2 @@" adding "a" and "b"
      When it is parsed
      Then file number 1 is "fresh.go" with status "added", 2 lines added and 0 removed

    @BRIEF-023 @unit
    Example: The hunk header keeps the text after the line numbers
      Given the sample diff
      When it is parsed
      Then the first hunk of "a.txt" has header "func top()" and starts at old line 1 and new line 1

  Rule: R16 Lines are numbered on both sides: added and context lines carry their new-side number, removed and context lines their old-side number
    @BRIEF-024 @unit
    Scenario Outline: Line numbers in the first hunk of the sample diff
      Given the sample diff
      When it is parsed
      Then the line <text> in "a.txt" has kind <kind>, old number <old> and new number <new>
      Examples:
        | row | text               | kind | old | new |
        | a   | "one"              | " "  | 1   | 1   |
        | b   | "two"              | "-"  | 2   | 0   |
        | c   | "three and a half" | "+"  | 0   | 4   |
        | d   | "four"             | " "  | 4   | 5   |

    @BRIEF-025 @unit
    Scenario Outline: Whether a new-side line is in the diff, so a comment can attach there
      Given the sample diff
      When new line <line> of "a.txt" is looked up
      Then the answer is <present>
      Examples:
        | row | line | present |
        | a   | 1    | "yes"   |
        | b   | 7    | "yes"   |
        | c   | 8    | "no"    |

  Rule: R17 A section's changed-line count is filled in by Docket from the diff: added and removed lines within its ranges, or the whole file's when it gives none
    Always: a removed line counts toward the range that holds the next new line, so a range over a replacement includes what it replaced
    Not: the agent's own count is kept

    @BRIEF-026 @unit
    Scenario Outline: Changed lines in a section over "a.txt"
      Given the sample diff
      And a brief whose section "s1" names "a.txt" with ranges <ranges> and says it has 99 lines
      When its line counts are filled in
      Then section "s1" has <lines> lines
      Examples:
        | row | ranges   | lines |
        | a   | "none"   | 5     |
        | b   | "2 to 2" | 3     |
        | c   | "4 to 4" | 1     |
        | d   | "6 to 7" | 0     |

    @BRIEF-027 @unit
    Example: Lines are summed across a section's files
      Given the sample diff
      And a brief whose section "s1" names "a.txt" and "new.go" with no ranges
      When its line counts are filled in
      Then section "s1" has 7 lines

  Rule: R18 A brief that fails goes back to the agent with every problem as a bullet, asking for the whole file again
    @BRIEF-028 @unit
    Example: The retry prompt
      Given the out directory "/r/out" and the problems "summary is empty" and "claim 'c1' has no evidence"
      When the retry prompt is written
      Then its first line is "The file at /r/out/brief.json cannot be used yet. Fix these and write it again, complete:"
      And its bullets are "- summary is empty; - claim 'c1' has no evidence"
      And its last line is "Change only what these point at. Do not drop evidence you already gathered."

  Rule: R19 A brief is sent back at most twice, so a read fails after three tries, with every problem of the last try in its error
    Always: a missing brief.json and a brief.json that is not JSON count as problems and are sent back the same way

    @BRIEF-029 @unit
    Example: An agent that writes the same unusable brief every time
      Given an agent named "test agent" that writes, on every try, a brief whose decision "d1" cites rule "R07"
      And the rulebook for the repository has no rule "R07"
      When the pull request is read
      Then the agent is prompted 3 times
      And the review's status is "failed"
      And its error starts with "test agent wrote a brief Docket could not use after 3 tries: "
      And its error contains "decision 'd1' cites rule 'R07', which you were not given"

    @BRIEF-030 @unit
    Example: An agent that writes no brief at all
      Given an agent named "test agent" that never writes brief.json
      When the pull request is read
      Then the agent is prompted 3 times
      And the review's status is "failed"
      And its error contains "wrote a brief Docket could not use after 3 tries: there is no file at "

    @BRIEF-031 @unit
    Example: An agent that fixes its brief on the second try
      Given an agent that writes a brief with summary " " on its first try and a brief with no problems on its second
      When the pull request is read
      Then the agent is prompted 2 times
      And the second prompt starts with "The file at "
      And the second prompt contains "- summary is empty"
      And the review's status is "ready"

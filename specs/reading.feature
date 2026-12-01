Feature: How a pull request is read, and what Docket learns from it
  Prefix: READ
  Docket reads each pull request with one of five strategies: one reader, a lens panel then one reader, a lens swarm on the smallest model, one reader then a critic, or a pair of small readers then a merge.
  Every strategy ends in one brief. Lenses, the rulebook, CODEOWNERS and the familiarity map shape what the reader is given, and the ledger keeps what each read, question and posted review did and cost, for Metrics.

  Terms:
    strategy: how a pull request is read: "single", "panel", "swarm", "critic" or "pair"
    lens: a focused, read-only reviewer: a Markdown file under lenses/ with a name, an on switch and a focus
    lead: one finding a lens hands to the lead reader
    lead reader: the session that writes the brief
    smallest model: the agent model whose id or name has the word haiku, mini, flash, small or lite
    rulebook: the reviewer's rules, one Markdown file each under rules/, with counts in stats.json
    area: the part of a repository a file belongs to, used by the familiarity map
    ledger: ledger.jsonl, one line per finished read, question, posted review, run and step
    report: what Metrics shows for one period, built from the ledger
    changed lines: a pull request's added lines plus its removed lines
    pair's line limit: the global setting under which a change gets one reader instead of a pair; 100 unless the user sets it
    blind reader: the pair's reader whose pr.json has no description
    sighted reader: the pair's reader whose pr.json has the description
    merge: the session on the agent's own model that writes one brief from the readers' briefs

  Rule: R1 A repository's own valid strategy wins, then the global strategy, and anything else reads as "single"
    Not: an unknown strategy name stops a read

    @READ-001 @unit
    Scenario Outline: Picking the strategy for a repository
      Given the global strategy is <global>
      And repository "acme/web" has the strategy <own>
      When the strategy for "acme/web" is looked up
      Then it is <result>
      Examples:
        | row | global  | own      | result   |
        | a   | ""      | ""       | "single" |
        | b   | "panel" | ""       | "panel"  |
        | c   | "panel" | "critic" | "critic" |
        | d   | "panel" | "bogus"  | "panel"  |
        | e   | "bogus" | ""       | "single" |
        | f   | "swarm" | "single" | "single" |

  Rule: R2 Under "single" one session on the agent's own model reads the change, with no lens and no critic

    @READ-002 @unit
    Example: A single read
      Given the reading strategy is "single"
      When pull request "acme/payments-api#4127" is read
      Then the review's strategy is "single"
      And it has 0 lens runs
      And its critic run is "absent"
      And the ledger's read entry for number 4127 has strategy "single"

  Rule: R3 Under "panel" every lens that is on reads first on the smallest model, then the lead reader on the agent's own model writes the brief from their leads
    Always: each lens run records its lens id, the model it ran on and how many leads it gave
    Always: the leads are written to lenses.json beside the checkouts for the lead reader
    Not: a lens that is off runs

    @READ-003 @unit
    Example: The built-in panel feeds the lead reader
      Given the reading strategy is "panel"
      And the 7 built-in lenses are as shipped, with "performance" off
      When pull request "acme/payments-api#4127" is read
      Then the review's strategy is "panel"
      And it has 6 lens runs
      And every lens run's model is the agent's smallest model "Scripted small model (mini)"
      And no lens run is for "performance"
      And the review's model is not "Scripted small model (mini)"
      And lenses.json names the lens "correctness"

    @READ-004 @unit
    Example: The ledger records the panel and splits usage by model
      Given the reading strategy is "panel"
      And 6 lenses are on
      When pull request "acme/payments-api#4127" is read
      Then the ledger's read entry for number 4127 has strategy "panel"
      And it has 6 lens runs
      And its usage is split across at least 2 models

  Rule: R4 Under "swarm" the panel runs as for "panel" and the lead reader also runs on the smallest model

    @READ-005 @unit
    Example: Everything on the small model
      Given the reading strategy is "swarm"
      And 6 lenses are on
      When pull request "acme/payments-api#4127" is read
      Then the review's model is "Scripted small model (mini)"
      And it has 6 lens runs

  Rule: R5 A panel or swarm with no lens on is read by one reader and recorded as "single"

    @READ-006 @unit
    Scenario Outline: No lens on
      Given the reading strategy is <strategy>
      And every lens is off
      When pull request "acme/payments-api#4127" is read
      Then the review's strategy is "single"
      And it has 0 lens runs
      Examples:
        | row | strategy |
        | a   | "panel"  |
        | b   | "swarm"  |

  Rule: R6 The smallest model is the first whose id or name has the word "haiku", else "mini", then "flash", "small", "lite", in that order
    Not: a word inside a longer word counts, so "gemini-2.5-pro" is not "mini"

    @READ-007 @unit
    Scenario Outline: Choosing the smallest model
      Given the agent offers the models <models>
      When the smallest model is chosen
      Then it is <chosen>
      Examples:
        | row | models                                | chosen             |
        | a   | "opus, claude-haiku-4"                | "claude-haiku-4"   |
        | b   | "gpt-5, gpt-5-mini, gemini-2.5-flash" | "gpt-5-mini"       |
        | c   | "gemini-2.5-pro, gemini-2.5-flash"    | "gemini-2.5-flash" |
        | d   | "gemini-2.5-pro"                      | "none"             |
        | e   | "big-model, flash-lite"               | "flash-lite"       |

  Rule: R7 A lens's findings file is read leniently: a code fence is allowed, untitled findings are dropped, an unknown severity becomes "medium", and at most 8 are kept
    Always: a findings file that is not JSON fails that lens with "findings.json is not valid JSON"

    @READ-008 @unit
    Example: A fenced findings file with an untitled and an odd finding
      Given a findings file in a json code fence with findings titled "A" severity "high", "" and "B" severity "urgent"
      When the leads are parsed
      Then there are 2 leads
      And the second lead's severity is "medium"

    @READ-009 @unit
    Scenario Outline: At most 8 leads from one lens
      Given a findings file with <given> titled findings
      When the leads are parsed
      Then there are <kept> leads
      Examples:
        | row | given | kept |
        | a   | 7     | 7    |
        | b   | 8     | 8    |
        | c   | 9     | 8    |

    @READ-010 @unit
    Example: A findings file that is not JSON
      Given a findings file containing "not json"
      When the leads are parsed
      Then the error starts with "findings.json is not valid JSON"

  Rule: R8 A decision names the lens that raised it, or none; a lens that did not run sends the brief back, and each lens run counts how many decisions it was kept for
    Not: a decision with no lens is a problem

    @READ-011 @unit
    Example: A decision naming a lens that did not run
      Given the lenses "security" and "tests" ran
      And a brief with decision "d1" from lens "security", "d2" from lens "made-up" and "d3" from no lens
      When the brief's lenses are checked
      Then there is 1 problem
      And it names the decision "d2" and the lens "made-up"
      And it ends "is not one of the lenses that ran (security, tests)"

    @READ-012 @unit
    Example: A decision naming a lens when no lens ran
      Given no lens ran
      And a brief with decision "d1" from lens "security"
      When the brief's lenses are checked
      Then there is 1 problem
      And it names the decision "d1" and the lens "security"
      And it ends "did not run; leave lens empty"

    @READ-013 @unit
    Example: Kept counts follow the brief's decisions
      Given the reading strategy is "panel"
      And the lead reader's brief has 3 decisions, each naming a lens that ran
      When pull request "acme/payments-api#4127" is read
      Then the lens runs' kept counts add up to 3

  Rule: R9 Under "critic" a fresh session tries to knock down each decision and claim, and the brief it rewrites replaces the first, which is kept as first-brief.json
    Always: the critic run lists the titles of the decisions it removed, and the ledger's read entry counts them as dropped

    @READ-014 @unit
    Example: The critic removes one of three decisions
      Given the reading strategy is "critic"
      And the first brief of "acme/payments-api#4127" has 3 decisions
      And the critic removes the last decision
      When the pull request is read
      Then the brief has 2 decisions
      And the critic run lists 1 dropped decision and is not "failed"
      And the work log has an entry starting "Critic removed"
      And the review's out directory holds "first-brief.json"
      And the ledger's read entry has strategy "critic" and 1 dropped

  Rule: R10 Standing instructions go to every reading session in every strategy, under "## Standing instructions"
    Not: a prompt mentions standing instructions when there are none

    @READ-015 @unit
    Scenario Outline: Instructions in each prompt
      Given the standing instructions "Flag every new SQL query."
      When the <prompt> prompt is written
      Then it contains "## Standing instructions"
      And it contains "Flag every new SQL query."
      Examples:
        | row | prompt   |
        | a   | "reader" |
        | b   | "lens"   |
        | c   | "critic" |
        | d   | "merge"  |

    @READ-016 @unit
    Example: No instructions, no section
      Given no standing instructions
      When the "reader" prompt is written for a single read
      Then it does not contain "Standing instructions"
      And it does not contain "lenses.json"

  Rule: R11 Docket ships 7 lenses and writes them once, the first time; after that the lens folder is the user's
    Always: the built-ins list in the order "correctness", "claims", "tests", "security", "conventions", "compatibility", "performance"
    Always: "performance" ships off and the rest ship on
    Not: a built-in lens the user deleted comes back on its own

    @READ-017 @unit
    Example: The first open seeds the built-ins
      Given a Docket home with no lenses folder
      When the lenses are opened
      Then there are 7 lenses
      And the first is "correctness"
      And 6 are on

    @READ-018 @unit
    Example: A deleted built-in stays deleted until restored
      Given the lenses are opened and "security" is deleted
      When the lenses are opened again
      Then there is no lens "security"
      And after a restore there is a lens "security"

  Rule: R12 A lens is saved with an id from its name, a name, a focus under 4000 characters, and a built-in one says when it is edited and can be reset
    Always: a reset brings back the shipped name and text and keeps whether the lens is on

    @READ-019 @unit
    Example: A custom lens takes its id from its name
      Given the lenses are opened
      When a lens named "Accessibility & i18n" with focus "Look for missing labels." is saved
      Then its id is "accessibility-i18n"
      And it is not "builtin"
      And it is listed "last"

    @READ-020 @unit
    Example: Editing and resetting a built-in lens
      Given the lenses are opened
      And lens "tests" is saved off with focus "Only look at integration tests."
      When lens "tests" is reset
      Then its focus contains "would still pass"
      And it is not "edited"
      And it is "off"

    @READ-021 @unit
    Scenario Outline: Lenses that are refused
      Given the lenses are opened
      When a lens named <name> with a focus of <length> characters is saved
      Then the result is <result>
      Examples:
        | row | name  | length | result                                                   |
        | a   | "!!!" | 10     | "give the lens a name with at least one letter or digit" |
        | b   | "Big" | 0      | "say what the lens looks for"                            |
        | c   | "Big" | 3999   | "saved"                                                  |
        | d   | "Big" | 4000   | "saved"                                                  |
        | e   | "Big" | 4001   | "keep a lens under 4000 characters; this one is 4001"    |

    @READ-022 @unit
    Example: Resetting a lens Docket does not ship
      Given the lenses are opened and a lens named "Docs" is saved
      When lens "docs" is reset
      Then the error is "only a lens Docket ships can be reset"

  Rule: R13 A hand-written lens file is read with or without front matter, and files that are not lenses are ignored
    Always: with no front matter, the lens is on and its name is its file name
    Always: "on: false", "on: no" and "on: off" turn a lens off

    @READ-023 @unit
    Example: A file with no front matter
      Given the lens file "docs.md" containing "Check the docs changed with the code."
      When the lenses are listed
      Then lens "docs" is "on"
      And its name is "docs"
      And its focus is "Check the docs changed with the code."

    @READ-024 @unit
    Example: Front matter turning a lens off, with Windows line endings
      Given the lens file "i18n.md" with name "Translations", "on: no" and focus "Strings." written with CRLF line endings
      When the lenses are listed
      Then lens "i18n" is "off"
      And its name is "Translations"

    @READ-025 @unit
    Example: Files that are not lenses
      Given the 7 built-in lenses
      And the files "README.txt" and "Bad Name.md" in the lens folder
      When the lenses are listed
      Then there are 7 lenses

  Rule: R14 The rules that hold in a repository are those not retired, scoped "everywhere" or to that repository, and not excepting it, matching repository names in any case

    @READ-026 @unit
    Scenario Outline: Which rules hold where
      Given rule "R01" scoped "everywhere", rule "R02" scoped "acme/web", rule "R03" retired, and rule "R04" scoped "everywhere" except "Acme/Web"
      When the rules for <repo> are listed
      Then they are <ids>
      Examples:
        | row | repo         | ids        |
        | a   | "acme/web"   | "R01, R02" |
        | b   | "ACME/WEB"   | "R01, R02" |
        | c   | "acme/infra" | "R01, R04" |

    @READ-027 @unit
    Example: A rule file with no id or no sentence is skipped
      Given the rule files "R01.md" with id "R01" and text "Use contexts.", and "R02.md" with id "R02" and no text
      When the rules are listed
      Then the ids are "R01"

  Rule: R15 A new rule gets the next id after the highest, and defaults to scope "everywhere", severity "note" and status "active"
    Always: every save is committed to the rulebook's git history with why

    @READ-028 @unit
    Scenario Outline: The next id
      Given the rulebook holds <existing>
      When a rule "Name the error." with no id is saved
      Then its id is <id>
      And its scope is "everywhere"
      And its severity is "note"
      And its status is "active"
      Examples:
        | row | existing   | id     |
        | a   | ""         | "R01"  |
        | b   | "R03, R09" | "R10"  |
        | c   | "R99"      | "R100" |

    @READ-029 @unit
    Example: A rule with no sentence is refused
      Given an empty rulebook
      When a rule with the text "   " is saved
      Then the error is "a rule needs its sentence"

  Rule: R16 Each judged firing of a rule counts once: "useful" counts as agreed, "not-here" and "stop" as overrode, and changing the verdict moves the count
    Not: answering the same verdict twice counts twice

    @READ-030 @unit
    Example: Counting and moving a verdict
      Given an empty rulebook
      When rule "R01" is recorded "useful" with no earlier verdict
      And then recorded "stop" over the earlier "useful"
      Then its fired count is 1
      And its agreed count is 0
      And its overrode count is 1

    @READ-031 @unit
    Example: Acting on a rule's decision counts as useful
      Given the review of "acme/payments-api#4127" is ready, with decision "d1" raised by rule "R07"
      When the reviewer answers "d1" with "block" and no feedback
      Then the answer's feedback is "useful"
      And rule "R07"'s agreed count rises by 1

    @READ-032 @unit
    Example: Saying a rule does not hold here exempts the repository
      Given the review of "acme/payments-api#4127" is ready, with decision "d1" raised by rule "R07" scoped "everywhere"
      When the reviewer answers "d1" with "accept" and feedback "not-here"
      Then rule "R07" excepts "acme/payments-api"
      And the rules for "acme/payments-api" do not include "R07"

    @READ-033 @unit
    Example: Saying stop retires a rule
      Given the review of "acme/payments-api#4127" is ready, with decision "d1" raised by rule "R07"
      When the reviewer answers "d1" with "accept" and feedback "stop"
      Then rule "R07"'s status is "retired"

  Rule: R17 A rule is fading when, over at least 5 judged firings, the reviewer overrode it at least 60% of the time

    @READ-034 @unit
    Scenario Outline: Fading
      Given a rule agreed <agreed> times and overridden <overrode> times
      When it is checked for fading
      Then fading is <fading>
      Examples:
        | row | agreed | overrode | fading  |
        | a   | 0      | 4        | "false" |
        | b   | 2      | 3        | "true"  |
        | c   | 3      | 2        | "false" |
        | d   | 4      | 6        | "true"  |
        | e   | 5      | 5        | "false" |

  Rule: R18 CODEOWNERS gives a path the owners of the last pattern that matches it, and a review narrows to the reviewer's slice only when the file names them
    Always: a leading slash anchors at the root, a trailing slash means a directory, a bare name matches at any depth, "*" matches within one segment and "**" across segments
    Always: "#" starts a comment and a line starting with "[" is skipped
    Always: owners match the reviewer's login as "@login" in any case

    @READ-035 @unit
    Scenario Outline: Owners of a path
      Given a CODEOWNERS file whose lines are <codeowners>, split at "; "
      When the owners of <path> are looked up
      Then they are <owners>
      Examples:
        | row | codeowners                | path                | owners |
        | a   | "*.js @a"                 | "src/app.js"        | "@a"   |
        | b   | "/build/ @b"              | "build/out.txt"     | "@b"   |
        | c   | "/build/ @b"              | "src/build/out.txt" | ""     |
        | d   | "docs/ @c"                | "src/docs/a.md"     | "@c"   |
        | e   | "* @all; /src/ @src"      | "src/a.go"          | "@src" |
        | f   | "apps/** @d"              | "apps/x/y.go"       | "@d"   |
        | g   | "docs/* @e"               | "docs/a.md"         | "@e"   |
        | h   | "docs/* @e"               | "docs/a/b.md"       | ""     |
        | i   | "[Backend]; *.go @g # Go" | "main.go"           | "@g"   |

    @READ-036 @unit
    Scenario Outline: The reviewer's slice
      Given a CODEOWNERS file whose lines are "/api/ @Pat; /web/ @sam", split at "; "
      And a pull request changing "api/a.go" and "web/b.ts"
      When the slice for <login> is taken
      Then the slice is <slice>
      And narrowing is <narrowed>
      Examples:
        | row | login | slice      | narrowed |
        | a   | "pat" | "api/a.go" | "true"   |
        | b   | "lee" | ""         | "false"  |

  Rule: R19 A file's area is its top-level directory, or its first two levels under src, internal, pkg, lib, app, apps, packages, services or cmd
    Always: a file at the root is in the area "(root)"

    @READ-037 @unit
    Scenario Outline: Naming an area
      Given the file <path>
      When its area is named
      Then it is <area>
      Examples:
        | row | path                      | area              |
        | a   | "README.md"               | "(root)"          |
        | b   | "web/app.js"              | "web"             |
        | c   | "src/delivery/deliver.ts" | "src/delivery"    |
        | d   | "src/main.go"             | "src"             |
        | e   | "internal/review/x/y.go"  | "internal/review" |
        | f   | "docs/a/b.md"             | "docs"            |

  Rule: R20 Posting a review adds one review to each area the reviewer read: the judgment sections, and any section they spent time on or audited
    Not: a skimmed or mechanical section the reviewer did not open counts

    @READ-038 @unit
    Example: Posting a review updates the familiarity map
      Given the familiarity map has "acme/payments-api" area "src/delivery" seen in 2 reviews
      And the brief of "acme/payments-api#4127" has judgment sections in "src/delivery" and "db" and a skim section in "web"
      When the reviewer answers every decision and posts without opening any section
      Then the map has "src/delivery" seen in 3 reviews
      And it has "db" seen in 1 review
      And it has no area "web"

  Rule: R21 The ledger only grows: each entry is stamped with the time when it has none, and lines that do not parse are skipped
    Always: clearing the ledger removes every entry

    @READ-039 @unit
    Example: Adding, reading and clearing
      Given an empty ledger
      When a "post" entry and then a "read" entry are added with no time
      Then reading the ledger gives 2 entries
      And the first has a "time"
      And the second is "read"
      And after clearing it gives 0 entries

    @READ-040 @unit
    Example: A broken line is skipped
      Given a ledger file with one valid "read" line, the line "not json" and a line with no time
      When the ledger is read
      Then it gives 1 entry

    @READ-041 @unit
    Example: Recording a posted review
      Given the review of "acme/payments-api#4127" is ready with 3 decisions
      And the reviewer answers "d1" with "block", "d2" and "d3" with "accept"
      And spends 30 seconds on "d1" and 10 seconds on the brief
      When the review is posted with the receipt
      Then the ledger's post entry has event "REQUEST_CHANGES"
      And it has 3 answered and 1 blocking
      And its your-seconds are 40, with "decisions" 30 and "brief" 10
      And its receipt is "true"

  Rule: R22 A report covers entries from its start to its end inclusive, compares against the period of equal length before, and buckets by day, week or month by its length
    Always: with no start, the report runs from the first entry
    Always: a period of up to 15 days is bucketed by "day", over 200 days by "month", and anything between by "week"

    @READ-042 @unit
    Example: Signed reviews in the period and the period before
      Given posted reviews on 2026-10-18, 2026-11-17 and 2026-11-27 at 12:00 and on 2026-11-28
      When a report runs from 2026-10-28 12:00 to 2026-11-27 12:00
      Then signed is 2
      And signed before is 1

    @READ-043 @unit
    Scenario Outline: Bucket size
      Given a report period of <days> days
      When the report is built
      Then its unit is <unit>
      Examples:
        | row | days | unit    |
        | a   | 15   | "day"   |
        | b   | 16   | "week"  |
        | c   | 200  | "week"  |
        | d   | 201  | "month" |

  Rule: R23 Read metrics count every read, but only finished reads count toward the median read time, and each try after the first counts as sent back by the validator

    @READ-044 @unit
    Example: Reads, failures and send-backs
      Given read entries taking 100 seconds with 1 try, 300 seconds with 3 tries, and a failed one taking 999 seconds
      When the report is built
      Then reads is 3
      And reads failed is 1
      And the read median is 200 seconds
      And sent back is 2

    @READ-045 @unit
    Example: Your time on posted reviews
      Given posted reviews with 300 and 100 seconds of your time, the first with "brief" 100 and "decisions" 200
      When the report is built
      Then your median is 200 seconds
      And your total is 400 seconds
      And time on "decisions" is 200

  Rule: R24 Cost uses the agent's own figure in dollars, else an estimate from the model's price per million tokens, and splits by job and by model
    Always: output and thought tokens are priced at the output price, and cache reads and writes at their own
    Always: a model's price is found by its exact name, else the same name in another case
    Always: a model with tokens but no cost and no price is listed as unpriced and adds nothing to the total
    Always: a cost reported in another currency is listed and left out of the total
    Not: reads, questions and runs on your own pull requests share one job

    @READ-046 @unit
    Example: Reported, estimated and unpriced cost
      Given a read that reported $1.50 in "USD"
      And a question on model "Priced" with 1000000 input and 1000000 output tokens over 1 turn, priced for "priced" at $3 input and $15 output per million
      And a run on your own pull request on model "Nobody" with 505 tokens over 1 turn and no price
      When the report is built
      Then the reported cost is $1.50
      And the estimated cost is $18.00
      And the total cost is $19.50
      And the unpriced models are "Nobody"
      And the "reading" job cost $1.50
      And the "questions" job cost $18.00
      And the "mine" job has 1 run

    @READ-047 @unit
    Scenario Outline: Estimating from prices
      Given a model priced $3 input, $15 output, $0.30 cache read and $3.75 cache write per million tokens
      When 1000000 <kind> tokens are estimated
      Then the estimate is <cost>
      Examples:
        | row | kind          | cost   |
        | a   | "input"       | $3.00  |
        | b   | "output"      | $15.00 |
        | c   | "thought"     | $15.00 |
        | d   | "cache read"  | $0.30  |
        | e   | "cache write" | $3.75  |

    @READ-048 @unit
    Example: A cost in another currency
      Given a read that reported a cost of 2 in "EUR"
      When the report is built
      Then the total cost is $0.00
      And the other currencies are "EUR"

    @READ-049 @unit
    Example: Cost per signed review
      Given reading cost $1.50, questions cost $18.00 and 2 signed reviews in the period
      When the report is built
      Then the cost per signed review is $9.75

  Rule: R25 Metrics compares each strategy and each lens over the period
    Always: a read with no strategy counts as "single"
    Always: strategies are listed in the order "single", "panel", "swarm", "critic", "pair", and only those that read
    Always: "pair" also counts the decisions found only by the blind reader, only by the sighted reader and by both, and its reads that had one reader
    Always: a failed read counts toward reads and failed, but not toward decisions or the median read time
    Always: lenses are listed by most kept first, then by id

    @READ-050 @unit
    Example: Strategies side by side
      Given a read with no strategy taking 100 seconds with 2 decisions and costing $1.00
      And a "panel" read taking 300 seconds with 3 decisions and costing $0.50
      And a failed "critic" read, and a "critic" read taking 200 seconds with 1 decision and 2 dropped
      And a posted review read by "panel" with 3 decisions, 1 of them made blocking
      When the report is built
      Then the strategies are "single, panel, critic"
      And "single" has 1 read costing $1.00 with 2 decisions
      And "panel" has a median read of 300 seconds, 1 signed and 1 blocking of 3 signed decisions
      And "critic" has 2 reads, 1 failed, 2 dropped and a median read of 200 seconds

    @READ-051 @unit
    Example: Lenses side by side
      Given a "panel" read whose lens "security" named "Security" gave 2 leads and was kept 1 time, lens "tests" gave 3 leads and was kept 2 times, and lens "claims" failed
      And a posted review with 1 decision from "security" made blocking and 2 from "tests"
      When the report is built
      Then the first lens is "tests"
      And "tests" has 3 leads, 2 kept, 2 signed and 0 blocking
      And "security" is named "Security" with 1 blocking
      And "claims" has 1 run and 1 failed

  Rule: R26 With run-code off for a repository, no reading or follow-up question of its pull requests runs a command through Docket; with it on, commands run in the checkouts
    Not: run-code off only refuses the agent's permission prompts while its own command requests still run

    @READ-052 @unit
    Scenario Outline: The agent asks Docket to run a command
      Given run-code is <setting> for the repository
      And the reading agent asks Docket to run a command during the <job>
      When the pull request is read
      Then the command ran <ran>
      Examples:
        | row | setting | job                  | ran   |
        | a   | "off"   | "reading"            | "no"  |
        | b   | "on"    | "reading"            | "yes" |
        | c   | "off"   | "follow-up question" | "no"  |
        | d   | "on"    | "follow-up question" | "yes" |

  Rule: R27 Under "pair", a change of at least the pair's line limit is read by the blind and the sighted reader at once on the smallest model, then the merge on the agent's own model writes the brief from their two briefs
    Always: each reader has its own head and base checkouts, with run-code as set for the repository
    Always: the readers' briefs are kept beside the brief as "blind-brief.json" and "sighted-brief.json"
    Always: the pair run records each reader's model, whether it failed and how many decisions its brief had
    Always: with no smallest model, the readers run on the agent's own model
    Not: a lens runs under "pair"

    @READ-053 @unit
    Example: Two readers and a merge
      Given the reading strategy is "pair"
      And the pair's line limit is 100
      And pull request "acme/payments-api#4127" has 250 changed lines
      When the pull request is read
      Then the review's strategy is "pair"
      And it has 2 pair readers
      And every pair reader's model is the agent's smallest model "Scripted small model (mini)"
      And the review's model is not "Scripted small model (mini)"
      And it has 0 lens runs
      And the review's out directory holds "blind-brief.json" and "sighted-brief.json"
      And the ledger's read entry has strategy "pair" and 2 readers

    @READ-054 @unit
    Example: Only the sighted reader gets the description
      Given the reading strategy is "pair"
      And pull request "acme/payments-api#4127" has 250 changed lines and the description "Adds retry to webhook delivery."
      When the pull request is read
      Then the blind reader's pr.json has the description ""
      And the sighted reader's pr.json has the description "Adds retry to webhook delivery."
      And the two readers' head checkouts are "different"

  Rule: R28 A change under the pair's line limit gets one sighted reader on the smallest model and no merge, and is still recorded as "pair"; a limit of 0 pairs every change
    Always: a pair run with one reader says so, and Metrics count it as a one-reader read

    @READ-055 @unit
    Scenario Outline: The line limit
      Given the reading strategy is "pair"
      And the pair's line limit is <limit>
      And pull request "acme/payments-api#4127" has <lines> changed lines
      When the pull request is read
      Then the review's strategy is "pair"
      And it has <readers> pair readers
      And the merge is <merge>
      And the review's model is the smallest model: <small>
      Examples:
        | row | limit | lines | readers | merge    | small   |
        | a   | 100   | 99    | 1       | "absent" | "true"  |
        | b   | 100   | 100   | 2       | "ran"    | "false" |
        | c   | 100   | 101   | 2       | "ran"    | "false" |
        | d   | 0     | 1     | 2       | "ran"    | "false" |

  Rule: R29 Each decision in the merged brief names the readers that raised it, "blind", "sighted" or both, and the ledger counts decisions found only by the blind reader, only by the sighted reader and by both
    Always: a decision naming any other reader sends the brief back
    Not: a decision naming no reader is a problem; it is the merge's own and counts toward none

    @READ-056 @unit
    Example: Counting who found what
      Given the reading strategy is "pair"
      And the merge's brief has decision "d1" from "blind", "d2" from "sighted", "d3" from "blind, sighted" and "d4" from no reader
      When pull request "acme/payments-api#4127" is read
      Then the ledger's read entry counts 1 found only blind, 1 found only sighted and 1 found by both

    @READ-057 @unit
    Example: A decision naming a reader that does not exist
      Given a merged brief with decision "d1" from "blind" and "d2" from "critic"
      When the brief's readers are checked
      Then there is 1 problem
      And it names the decision "d2" and the reader "critic"
      And it ends "is not one of the readers (blind, sighted)"

  Rule: R30 When a reader fails the merge reads the brief that finished, when both fail the read fails, and when the merge fails the sighted reader's brief stands, or the blind reader's when it alone finished
    Always: the pair run says which reader or the merge failed, and why

    @READ-058 @unit
    Scenario Outline: Failures in a pair
      Given the reading strategy is "pair"
      And pull request "acme/payments-api#4127" has 250 changed lines
      And the blind reader <blind>
      And the sighted reader <sighted>
      And the merge <merge>
      When the pull request is read
      Then the review is <status>
      And its brief is <brief>
      And its error starts with <error>
      Examples:
        | row | blind      | sighted    | merge      | status   | brief     | error                     |
        | a   | "fails"    | "finishes" | "finishes" | "ready"  | "merged"  | ""                        |
        | b   | "finishes" | "fails"    | "finishes" | "ready"  | "merged"  | ""                        |
        | c   | "fails"    | "fails"    | "finishes" | "failed" | "none"    | "neither reader finished" |
        | d   | "finishes" | "finishes" | "fails"    | "ready"  | "sighted" | ""                        |
        | e   | "finishes" | "fails"    | "fails"    | "ready"  | "blind"   | ""                        |

  Rule: R31 Metrics shows the pair beside the other strategies with who found what

    @READ-059 @unit
    Example: The pair side by side
      Given a "pair" read whose merged brief had 1 decision found only blind, 2 found only sighted and 3 found by both
      And a "pair" read with one reader and 1 decision
      When the report is built
      Then the strategies are "pair"
      And "pair" has 2 reads, 1 of them with one reader
      And "pair" has 1 found only blind, 2 found only sighted and 3 found by both

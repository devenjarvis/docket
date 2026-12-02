Feature: Rating the risk of a pull request
  Prefix: RISK
  The agent rates every pull request it reads on four axes: reach, severity, reversibility and detectability. The overall risk is the highest of the four.
  The user's floor rules, in Settings, set the lowest level an axis can have when the change touches certain paths. The agent can rate an axis above its floor, and below it only with a reason and evidence.
  For a medium or high overall risk, the brief says how the author could lower it. A high risk keeps a review out of Skim and approve.

  Terms:
    axis: one of "reach" (how many users or systems the change could affect), "severity" (how bad it is if it's wrong, including security, privacy and money), "reversibility" (how hard it is to undo) and "detectability" (whether it would fail silently)
    level: "low", "medium" or "high"; for every axis, high means riskier
    an axis's rating: its level, a word or two that names it ("One-way"), a why sentence, and the evidence or the files it rests on
    full risk: reach low, severity low, reversibility low and detectability low, each with a word, a why and one probe as evidence
    overall risk: the highest level of the four axes, or "not scored" when the brief gives no risk
    floor rule: an axis, a level of medium or high, a path glob and a why, set in Settings for every repository or for one
    floor: the highest level among the floor rules that apply to the change, for one axis
    way to lower it: a change the author could make, the axis it lowers and the level it brings that axis to
    risk after: the overall risk once a way to lower it is made, computed by Docket
    the risk is checked: Docket checks the brief's risk against the diff and the floors, and returns every problem
    single quotes: as in the brief spec, a name a problem puts in double quotes is written here in single quotes
    one-file diff: a diff of "db/migrations/0042.sql" only

  Rule: R1 A brief that gives no risk is accepted and its overall risk is "not scored"; a brief that gives a risk rates all four axes
    Not: a brief without a risk is sent back to the agent

    @RISK-001 @unit
    Example: No risk at all
      Given a brief with no risk
      When the risk is checked against the one-file diff with no floors
      Then the number of problems is 0
      And the overall risk is "not scored"

    @RISK-002 @unit
    Scenario Outline: An axis left out
      Given the full risk without <axis>
      When the risk is checked against the one-file diff with no floors
      Then the problems are <problems>
      Examples:
        | row | axis            | problems                           |
        | a   | "reach"         | "risk: reach is not rated"         |
        | b   | "severity"      | "risk: severity is not rated"      |
        | c   | "reversibility" | "risk: reversibility is not rated" |
        | d   | "detectability" | "risk: detectability is not rated" |

  Rule: R2 Each axis has a level of low, medium or high, a word, a why, and at least one piece of evidence or one file
    Always: every problem with the risk starts with "risk: "

    @RISK-003 @unit
    Scenario Outline: Rating problems
      Given the full risk with reversibility's <change>
      When the risk is checked against the one-file diff with no floors
      Then the problems are <problems>
      Examples:
        | row | change                     | problems                                                               |
        | a   | "level set to extreme"     | "risk: reversibility level must be low, medium or high, not 'extreme'" |
        | b   | "word set to blank spaces" | "risk: reversibility needs a word or two that names it"                |
        | c   | "why set to empty"         | "risk: reversibility needs a why: one sentence"                        |
        | d   | "evidence removed"         | "risk: reversibility cites no evidence and no files"                   |

    @RISK-004 @unit
    Example: Files alone are enough
      Given the full risk with reversibility's evidence removed and its files set to "db/migrations/0042.sql"
      When the risk is checked against the one-file diff with no floors
      Then the number of problems is 0

  Rule: R3 An axis names only files in the diff, by their new or their old path
    @RISK-005 @unit
    Scenario Outline: Files an axis names
      Given the full risk with reach's files set to <path>
      When the risk is checked against a diff that renames <old> to "db/migrations/0042.sql"
      Then the problems are <problems>
      Examples:
        | row | path                     | old                      | problems                                                   |
        | a   | "db/migrations/0042.sql" | "db/migrations/0041.sql" | ""                                                         |
        | b   | "db/migrations/0041.sql" | "db/migrations/0041.sql" | ""                                                         |
        | c   | "src/app.ts"             | "db/migrations/0041.sql" | "risk: reach names 'src/app.ts', which is not in the diff" |

  Rule: R4 The overall risk is the highest level of the four axes
    Not: an average, a sum or a product of the levels

    @RISK-006 @unit
    Scenario Outline: Overall risk
      Given the full risk with reach <reach>, severity <severity>, reversibility <reversibility> and detectability <detectability>
      When the risk is checked against the one-file diff with no floors
      Then the overall risk is <overall>
      Examples:
        | row | reach    | severity | reversibility | detectability | overall  |
        | a   | "low"    | "low"    | "low"         | "low"         | "low"    |
        | b   | "medium" | "low"    | "low"         | "low"         | "medium" |
        | c   | "medium" | "medium" | "medium"      | "medium"      | "medium" |
        | d   | "low"    | "low"    | "low"         | "high"        | "high"   |
        | e   | "high"   | "low"    | "medium"      | "low"         | "high"   |

  Rule: R5 A floor rule applies when a changed file's new or old path matches its glob; an axis's floor is the highest level among the rules that apply, from every repository's list and the repository's own
    Always: a glob is matched against the whole path; "*" matches within one path segment and "**" matches any number of segments, none included
    Not: a floor rule of another repository applies

    @RISK-007 @unit
    Scenario Outline: Matching a glob
      Given a floor rule for every repository: reversibility "high" on <glob>, why "Migrations are one-way."
      When the floors are computed for "acme/api" and a diff that changes <path>
      Then the floor of reversibility is <floor>
      Examples:
        | row | glob               | path                            | floor  |
        | a   | "**/migrations/**" | "db/migrations/0042.sql"        | "high" |
        | b   | "**/migrations/**" | "migrations/0001.sql"           | "high" |
        | c   | "**/migrations/**" | "db/migrations.go"              | "low"  |
        | d   | "src/payments/*"   | "src/payments/charge.ts"        | "high" |
        | e   | "src/payments/*"   | "src/payments/stripe/client.ts" | "low"  |
        | f   | "*.proto"          | "api/v1/user.proto"             | "low"  |
        | g   | "**/*.proto"       | "api/v1/user.proto"             | "high" |

    @RISK-008 @unit
    Example: A renamed file matches by its old path
      Given a floor rule for every repository: reversibility "high" on "**/migrations/**", why "Migrations are one-way."
      When the floors are computed for "acme/api" and a diff that renames "db/migrations/0042.sql" to "db/archive/0042.sql"
      Then the floor of reversibility is "high"

    @RISK-009 @unit
    Scenario Outline: Rules for every repository and for one
      Given a floor rule for every repository: reversibility "medium" on "**/*.proto", why "Contracts reach other teams."
      And a floor rule for "acme/api": reversibility "high" on "api/**", why "Mobile clients pin this API."
      And a floor rule for "acme/ledger": severity "high" on "**", why "The ledger is money."
      When the floors are computed for <repo> and a diff that changes "api/v1/user.proto"
      Then the floor of reversibility is <reversibility>
      And the floor of severity is <severity>
      Examples:
        | row | repo          | reversibility | severity |
        | a   | "acme/api"    | "high"        | "low"    |
        | b   | "acme/web"    | "medium"      | "low"    |
        | c   | "acme/ledger" | "medium"      | "high"   |

  Rule: R6 An axis below its floor is a problem unless it says why it is lower and cites evidence
    Always: the problem names the level, the floor, the glob and the why of the rule that set the floor
    Not: files alone are enough evidence to go below a floor

    @RISK-010 @unit
    Scenario Outline: Below the floor
      Given the floor of reversibility is "high" from "**/migrations/**", why "Migrations are one-way."
      And the full risk with reversibility <level>, the reason it is lower <reason>, and <evidence> pieces of evidence
      When the risk is checked against the one-file diff with those floors
      Then the problems are <problems>
      Examples:
        | row | level    | reason                                       | evidence | problems                                                                                                                                                    |
        | a   | "high"   | ""                                           | 1        | ""                                                                                                                                                          |
        | b   | "medium" | ""                                           | 1        | "risk: reversibility is medium, below its floor of high from '**/migrations/**' (Migrations are one-way.): say why it is lower, with evidence, or raise it" |
        | c   | "low"    | "The new column is only read behind a flag." | 0        | "risk: reversibility is low, below its floor of high from '**/migrations/**' (Migrations are one-way.): say why it is lower, with evidence, or raise it"    |
        | d   | "low"    | "The new column is only read behind a flag." | 1        | ""                                                                                                                                                          |

  Rule: R7 A medium or high overall risk gives at least one way to lower it, and each way says what to change, names an axis and brings that axis to a lower level than it has
    Not: a low overall risk needs a way to lower it

    @RISK-011 @unit
    Scenario Outline: Ways to lower it, or none
      Given the full risk with reversibility <level> and <ways> ways to lower it
      When the risk is checked against the one-file diff with no floors
      Then the problems are <problems>
      Examples:
        | row | level    | ways | problems                                                                 |
        | a   | "low"    | 0    | ""                                                                       |
        | b   | "medium" | 0    | "risk: the overall risk is medium, so give at least one way to lower it" |
        | c   | "high"   | 0    | "risk: the overall risk is high, so give at least one way to lower it"   |
        | d   | "high"   | 1    | ""                                                                       |

    @RISK-012 @unit
    Scenario Outline: Problems with a way to lower it
      Given the full risk with reversibility "high" and one way to lower it with <change>
      When the risk is checked against the one-file diff with no floors
      Then the problems are <problems>
      Examples:
        | row | change                       | problems                                                 |
        | a   | "axis set to speed"          | "risk: way 1 names 'speed', which is not an axis"        |
        | b   | "level set to high"          | "risk: way 1 must bring reversibility below high"        |
        | c   | "level set to extreme"       | "risk: way 1 level must be low or medium, not 'extreme'" |
        | d   | "change set to blank spaces" | "risk: way 1 does not say what to change"                |

  Rule: R8 Docket computes the risk after each way to lower it: the highest level of the four axes, with that one axis at the way's level
    @RISK-013 @unit
    Scenario Outline: Risk after
      Given the full risk with reach <reach>, severity <severity>, reversibility "high" and detectability "low"
      And a way to lower it that brings reversibility to <to>
      When the risk is checked against the one-file diff with no floors
      Then the way's risk after is <after>
      Examples:
        | row | reach    | severity | to       | after    |
        | a   | "low"    | "low"    | "low"    | "low"    |
        | b   | "medium" | "low"    | "low"    | "medium" |
        | c   | "low"    | "low"    | "medium" | "medium" |
        | d   | "low"    | "high"   | "low"    | "high"   |

  Rule: R9 Risk problems go back to the agent with the brief's other problems, and count toward the same three tries
    @RISK-014 @unit
    Example: A brief sent back for its risk
      Given an agent that writes a brief whose risk leaves out detectability, then a brief with the full risk
      When the pull request is read
      Then the agent is prompted 2 times
      And the second prompt contains "- risk: detectability is not rated"
      And the review's status is "ready"
      And its overall risk is "low"

    @RISK-015 @unit
    Example: A brief with no risk is not sent back
      Given an agent that writes a brief with no risk
      When the pull request is read
      Then the agent is prompted 1 times
      And the review's status is "ready"
      And its overall risk is "not scored"

  Rule: R10 The prompt for every session that writes a brief lists the floors that apply to the change under "## Risk floors", one line per rule
    Always: each line reads "- " then the axis, the level, the glob in backticks and the why, as in "- reversibility high on `**/migrations/**`: Migrations are one-way."
    Always: with no floor rule that applies, the section says "No floor rules apply to this change."

    @RISK-016 @unit
    Scenario Outline: Floors in the prompt
      Given the floor of reversibility is "high" from "**/migrations/**", why "Migrations are one-way."
      When the <prompt> prompt is written with those floors
      Then it contains "## Risk floors"
      And it contains "- reversibility high on `**/migrations/**`: Migrations are one-way."
      Examples:
        | row | prompt    |
        | a   | "reading" |
        | b   | "self"    |
        | c   | "critic"  |
        | d   | "merge"   |

    @RISK-017 @unit
    Example: No floors apply
      When the "reading" prompt is written with no floors
      Then it contains "## Risk floors"
      And it contains "No floor rules apply to this change."

  Rule: R11 A review with a high overall risk and nothing to decide needs a closer look, and its why line says the risk is high and why
    Always: the why named is the high axis's, taken first from severity, then reversibility, then detectability, then reach
    Always: a review that has a why line already keeps it, followed by " The risk is high. " and the axis's why
    Not: a review with a medium or low risk, or one whose risk is not scored, moves or changes its why line
    Not: a review whose questions are all answered leaves Quick
    Not: one of my own pull requests moves for its self-review's risk itself; its ways to lower it come as findings instead (MINE R18)

    @RISK-018 @unit
    Scenario Outline: Nothing to decide, but high risk
      Given a review by "ben" in lane <lane> with no questions, an estimate of 4 minutes and overall risk "high"
      And its high axes are reversibility, why "It drops last_status, and a rollback won't bring it back." and reach, why "Every merchant goes through it."
      When the inbox is built
      Then its row is in "closer"
      And its button is "Review"
      And its why line is "Nothing to decide, but the risk is high. It drops last_status, and a rollback won't bring it back."
      And its row shows risk "high"
      Examples:
        | row | lane    |
        | a   | "skim"  |
        | b   | "clear" |

    @RISK-019 @unit
    Example: Contradicted claims still lead
      Given a review by "ben" in lane "clear" with no questions, an estimate of 4 minutes and overall risk "high"
      And 1 contradicted claims
      And its high axes are severity, why "Rounding changes what merchants are paid."
      When the inbox is built
      Then its why line is "One claim in the description didn't hold up. Nothing to decide, but the risk is high. Rounding changes what merchants are paid."

    @RISK-020 @unit
    Scenario Outline: High risk on a review that already has a place
      Given a review by "ana" in lane "judgment" with 2 questions, <answered> of them answered, and overall risk "high"
      And its high axes are detectability, why "No test reads the old rows." and severity, why "Rounding changes what merchants are paid."
      When the inbox is built
      Then its row is in <group>
      And its why line is <why>
      Examples:
        | row | answered | group    | why                                                                                                                  |
        | a   | 0        | "closer" | "Two questions for you. The risk is high. Rounding changes what merchants are paid."                                 |
        | b   | 2        | "quick"  | "You've answered every question. It only needs posting. The risk is high. Rounding changes what merchants are paid." |

    @RISK-021 @unit
    Scenario Outline: Medium, low or not scored stays put
      Given a review by "ben" in lane "clear" with no questions, an estimate of 4 minutes and overall risk <risk>
      When the inbox is built
      Then its row is in "skim"
      And its button is "Approve"
      And its why line is "Every claim checked out. Spot-check one change and approve."
      And its row shows risk <risk>
      Examples:
        | row | risk         |
        | a   | "medium"     |
        | b   | "low"        |
        | c   | "not scored" |

  Rule: R12 Floor rules are saved in Settings for every repository and for each one, and a rule without a known axis, a level of medium or high, a glob or a why is refused
    Always: a refused list gets status 400 and the error names the rule by its place in the list, from 0
    Always: posting a list replaces the whole list, so an empty list clears it

    @RISK-022 @api
    Scenario Outline: Refused floor rules
      Given the server
      When a floor rule with axis <axis>, level <level>, glob <glob> and why <why> is posted to <path>
      Then the status is 400
      And the error is <error>
      Examples:
        | row | path            | axis    | level  | glob               | why                       | error                                                                     |
        | a   | "/api/settings" | "speed" | "high" | "**/migrations/**" | "Migrations are one-way." | "floors[0]: axis must be reach, severity, reversibility or detectability" |
        | b   | "/api/settings" | "reach" | "low"  | "**/migrations/**" | "Migrations are one-way." | "floors[0]: level must be medium or high"                                 |
        | c   | "/api/repo"     | "reach" | "high" | " "                | "Migrations are one-way." | "floors[0]: the glob is empty"                                            |
        | d   | "/api/repo"     | "reach" | "high" | "**/migrations/**" | ""                        | "floors[0]: say why the floor is there"                                   |

    @RISK-023 @api
    Example: Saved floor rules show in the settings and the repository list
      Given the server
      When a floor rule with axis "reversibility", level "high", glob "**/migrations/**" and why "Migrations are one-way." is posted to "/api/settings"
      And a floor rule with axis "severity", level "high", glob "src/payments/**" and why "Payments are money." is posted to "/api/repo" for repository "acme/ledger"
      Then the state's floor rules are "reversibility high **/migrations/**"
      And the repository list row "acme/ledger" has floor rules "severity high src/payments/**"
      And the row "acme/web-app" has floor rules ""

    @RISK-024 @api
    Example: An empty list clears the floor rules
      Given the server
      When a floor rule with axis "severity", level "high", glob "src/payments/**" and why "Payments are money." is posted to "/api/repo" for repository "acme/ledger"
      And an empty list of floor rules is posted to "/api/repo" for repository "acme/ledger"
      Then the repository list row "acme/ledger" has floor rules ""

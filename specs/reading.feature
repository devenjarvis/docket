Feature: How a pull request is read, and what Docket learns from it
  Prefix: READ
  Docket reads each pull request with one session of the user's agent, on the agent's own model, which writes the brief.
  The user's standing instructions and rulebook shape what that reader is given, and run-code decides whether it can run the pull request's code.

  Terms:
    rulebook: the reviewer's rules, one Markdown file each under rules/, with counts in stats.json

  Rule: R10 Standing instructions go to the reading session, under "## Standing instructions"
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

    @READ-016 @unit
    Example: No instructions, no section
      Given no standing instructions
      When the "reader" prompt is written
      Then it does not contain "Standing instructions"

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

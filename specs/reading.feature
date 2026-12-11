Feature: How a pull request is read, and what Docket learns from it
  Prefix: READ
  Docket reads each pull request with one session of the user's agent, on the agent's own model, which writes the brief.
  The user's standing instructions shape what that reader is given, and run-code decides whether it can run the pull request's code.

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

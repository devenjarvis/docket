Feature: Pattern flags: does the change do things the way the repo does
  Prefix: PATTERN
  Under the map, the review lists the agent's pattern flags: where the change does something the way the repo already does it, where it does it differently, and where the repo has no way yet. Each flag names its evidence, the files it was compared against or the places the agent looked, so "new" can be told apart from "didn't search". Docket rejects a flag without its evidence, like a claim without its proof.

  Terms:
    verdict: "follows", "diverges" or "new"
    where: the changed files the flag is about
    precedent: the files in the repository the change was compared against
    looked: the places the agent searched for a precedent and found none
    the retry repo: a base checkout holding "src/lib/retry.ts" and "src/delivery/deliver.ts", and a diff that changes "src/delivery/deliver.ts" and adds "src/delivery/backoff.ts"
    good flags: a "diverges" flag titled "Backoff written by hand" on "src/delivery/backoff.ts" with precedent "src/lib/retry.ts" and decision "d1"; a "new" flag titled "Retry state in the database" on "src/delivery/deliver.ts" that looked in "src/" and "db/migrations/"; a "follows" flag titled "Same delivery entry point" on "src/delivery/deliver.ts" with precedent "src/lib/retry.ts"; in a brief whose one decision is "d1"

  Rule: R1 Each flag has a verdict, a title, and the changed files it is about
    Always: problems start with "patterns" and come in the order of the flags
    Always: a flag is numbered from 0 in a problem until its title is known, then named by its title

    @PATTERN-001 @unit
    Example: Good flags pass
      Given the retry repo and the good flags
      When the flags are checked
      Then the number of problems is 0

    @PATTERN-002 @unit
    Scenario Outline: Flag problems
      Given the retry repo and the good flags, with <change>
      When the flags are checked
      Then the problems include <problem>
      Examples:
        | row | change                                       | problem                                                                                      |
        | a   | "the first flag's verdict set to 'maybe'"    | "patterns: 'Backoff written by hand': verdict must be follows, diverges or new, not 'maybe'" |
        | b   | "the first flag's title set to empty"        | "patterns[0] has no title"                                                                   |
        | c   | "the first flag's where emptied"             | "patterns: 'Backoff written by hand' names no changed file"                                  |
        | d   | "the first flag's where set to 'src/zzz.ts'" | "patterns: 'Backoff written by hand': 'src/zzz.ts' is not in the diff"                       |

  Rule: R2 A "follows" or "diverges" flag names at least one precedent, and every precedent is a file at base
    Not: a precedent that only exists at head counts, since the change cannot be its own precedent

    @PATTERN-003 @unit
    Scenario Outline: Precedent problems
      Given the retry repo and the good flags, with <change>
      When the flags are checked
      Then the problems include <problem>
      Examples:
        | row | change                                                        | problem                                                                                             |
        | a   | "the first flag's precedent emptied"                          | "patterns: 'Backoff written by hand' diverges from nothing: name the files it was compared against" |
        | b   | "the third flag's precedent emptied"                          | "patterns: 'Same delivery entry point' follows nothing: name the file that does the same thing"     |
        | c   | "the first flag's precedent set to 'src/payouts/retry.ts'"    | "patterns: 'Backoff written by hand': precedent 'src/payouts/retry.ts' is not a file at base"       |
        | d   | "the first flag's precedent set to 'src/delivery/backoff.ts'" | "patterns: 'Backoff written by hand': precedent 'src/delivery/backoff.ts' is not a file at base"    |

  Rule: R3 A "new" flag says where the agent looked, so "new" can be told apart from "didn't search"
    Not: a "new" flag needs a precedent

    @PATTERN-004 @unit
    Example: A new flag that looked nowhere
      Given the retry repo and the good flags, with the second flag's looked emptied
      When the flags are checked
      Then the problems include "patterns: 'Retry state in the database' is new but says nowhere it looked"

  Rule: R4 A flag can link the call it became, and the link names a decision in the brief
    Always: a flag that diverges where it touches the risk becomes one of the reviewer's calls, and links it

    @PATTERN-005 @unit
    Example: A link to a call that is not there
      Given the retry repo and the good flags, with the first flag's decision set to "d9"
      When the flags are checked
      Then the problems include "patterns: 'Backoff written by hand' links decision 'd9', which is not in the brief"

  Rule: R5 The review page carries the flags in the brief, in the order the agent gave
    @PATTERN-006 @api
    Example: The demo's webhook retry change has flags
      Given the demo pull request acme/payments-api#4127 has been read
      When the reviewer opens its review
      Then its flags are "diverges: Backoff written by hand; new: Retry state kept on the event row; follows: Replay goes through deliver(), like the CLI"
      And the flag "Backoff written by hand" links the decision "d3"

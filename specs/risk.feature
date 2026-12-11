Feature: Rating the risk of a pull request
  Prefix: RISK
  The agent rates every pull request it reads as low, medium or high risk, with one sentence on what that rests on: how far the change reaches, how bad it is if it is wrong, how hard it is to undo, and whether a mistake would fail silently.
  A high risk is named on the review's row, and a review with a high risk never offers Approve from the inbox.

  Terms:
    level: "low", "medium" or "high"; high means riskier
    risk: a level and a why sentence, or "not scored" when the brief gives none
    the risk is checked: Docket checks the brief's risk and returns every problem
    single quotes: as in the brief spec, a name a problem puts in double quotes is written here in single quotes

  Rule: R1 A brief that gives no risk is accepted and its risk is "not scored"
    Not: a brief without a risk is sent back to the agent

    @RISK-001 @unit
    Example: No risk at all
      Given a brief with no risk
      When the risk is checked
      Then the number of problems is 0
      And the risk is "not scored"

  Rule: R2 A risk has a level of low, medium or high and a why
    Always: every problem with the risk starts with "risk: "

    @RISK-003 @unit
    Scenario Outline: Rating problems
      Given a risk of level <level> with why <why>
      When the risk is checked
      Then the problems are <problems>
      And the risk is <risk>
      Examples:
        | row | level     | why                    | problems                                                    | risk         |
        | a   | "extreme" | "It drops a column."   | "risk: level must be low, medium or high, not 'extreme'"    | "not scored" |
        | b   | "high"    | "   "                  | "risk: give a why: one sentence on what the level rests on" | "high"       |
        | c   | "medium"  | "Every merchant pays." | ""                                                          | "medium"     |
        | d   | "low"     | "A copy change."       | ""                                                          | "low"        |

  Rule: R9 Risk problems go back to the agent with the brief's other problems, and count toward the same three tries
    @RISK-014 @unit
    Example: A brief sent back for its risk
      Given an agent that writes a brief whose risk has level "extreme", then a brief with risk "low", why "A copy change."
      When the pull request is read
      Then the agent is prompted 2 times
      And the second prompt contains "- risk: level must be low, medium or high, not 'extreme'"
      And the review's status is "ready"
      And its risk is "low"

    @RISK-015 @unit
    Example: A brief with no risk is not sent back
      Given an agent that writes a brief with no risk
      When the pull request is read
      Then the agent is prompted 1 times
      And the review's status is "ready"
      And its risk is "not scored"

  Rule: R11 A review with a high risk says so at the end of its why line, and never offers Approve from the inbox
    Always: the why line is followed by " The risk is high. " and the risk's why
    Not: a review with a medium or low risk, or one whose risk is not scored, changes its why line or its button

    @RISK-018 @unit
    Scenario Outline: Nothing to decide, but high risk
      Given a review by "ben" in lane <lane> with no questions, an estimate of 4 minutes, the call "approve", the call why "Small and well tested." and risk "high", why "It drops last_status, and a rollback won't bring it back."
      When the inbox is built
      Then its row is in "needs-you"
      And its button is "Read"
      And its why line is "Small and well tested. The risk is high. It drops last_status, and a rollback won't bring it back."
      And its row shows risk "high"
      Examples:
        | row | lane    |
        | a   | "skim"  |
        | b   | "clear" |

    @RISK-019 @unit
    Example: Contradicted claims still lead
      Given a review by "ben" in lane "clear" with no questions, an estimate of 4 minutes, the call why "Small and well tested." and risk "high", why "Rounding changes what merchants are paid."
      And 1 contradicted claims
      When the inbox is built
      Then its why line is "One claim in the description didn't hold up. Small and well tested. The risk is high. Rounding changes what merchants are paid."

    @RISK-020 @unit
    Scenario Outline: High risk on a review with questions
      Given a review by "ana" in lane "judgment" with 2 questions, <answered> of them answered, the call why "Two questions for you." and risk "high", why "Rounding changes what merchants are paid."
      When the inbox is built
      Then its row is in "needs-you"
      And its why line is <why>
      Examples:
        | row | answered | why                                                                                                                  |
        | a   | 0        | "Two questions for you. The risk is high. Rounding changes what merchants are paid."                                 |
        | b   | 2        | "You've answered every question. It only needs posting. The risk is high. Rounding changes what merchants are paid." |

    @RISK-021 @unit
    Scenario Outline: Medium, low or not scored stays put
      Given a review by "ben" in lane "clear" with no questions, an estimate of 4 minutes, the call "approve", the call why "Small and well tested." and risk <risk>
      When the inbox is built
      Then its row is in "needs-you"
      And its button is "Approve"
      And its why line is "Small and well tested."
      And its row shows risk <risk>
      Examples:
        | row | risk         |
        | a   | "medium"     |
        | b   | "low"        |
        | c   | "not scored" |

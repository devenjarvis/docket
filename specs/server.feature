Feature: Docket's local HTTP server and settings
  Prefix: API
  Docket's UI talks to a JSON API served on this computer: the browser tab of `docket serve` and the desktop window both use it.
  The server refuses requests that do not come from Docket's own page, keeps the user's settings and checks every change to them, and offers the endpoints the inbox relies on: pasting a reference, snoozing and waking a row, and posting a review.
  Errors come back as JSON with an "error" field, except the guard's refusals, which are plain text.

  Terms:
    the guard: the wrapper `docket serve` puts around the API, refusing requests from anything but Docket's own page
    the server: Docket's HTTP handler over the demo pull requests, with no agent running, reading per-repository settings as the app does
    a change: any request whose method is not GET or HEAD
    the state: the JSON answer to GET /api/state, whose "config" object holds the settings in effect
    the repository list: the "repos" array of GET /api/repos, one row per repository Docket knows or the user set something for
    the inbox: the "inbox" array of the state, one row per pull request with its "key", "band", "why", "status" and "snoozed"

  Rule: R1 The guard answers only requests addressed to this computer's own name or a loopback address
    Always: a refused request gets status 403 and the text "Docket answers only on this computer's own address."
    Not: a name that merely starts with a loopback address counts as this computer

    @API-001 @api
    Scenario Outline: Requests by Host
      Given the guard in front of the server
      When a GET request arrives for host <host>
      Then the status is <status>
      Examples:
        | row | host                     | status |
        | a   | "127.0.0.1:4127"         | 200    |
        | b   | "localhost:4127"         | 200    |
        | c   | "localhost"              | 200    |
        | d   | "[::1]:4127"             | 200    |
        | e   | "127.0.0.2:4127"         | 200    |
        | f   | "evil.example:4127"      | 403    |
        | g   | "192.168.1.5:4127"       | 403    |
        | h   | "127.0.0.1.evil.example" | 403    |

    @API-002 @api
    Example: The text of a refusal by Host
      Given the guard in front of the server
      When a GET request arrives for host "evil.example:4127"
      Then the status is 403
      And the body is "Docket answers only on this computer's own address."

  Rule: R2 The guard refuses a request another site started, whether it says so in Origin or in Sec-Fetch-Site
    Always: a refused request gets status 403 and the text "Docket does not answer other sites."
    Not: a request with no Origin and no Sec-Fetch-Site is taken as another site's

    @API-003 @api
    Scenario Outline: Requests by where they came from
      Given the guard in front of the server
      When a JSON POST arrives for host "127.0.0.1:4127" with header <header> set to <value>
      Then the status is <status>
      Examples:
        | row | header           | value                   | status |
        | a   | "Origin"         | "http://127.0.0.1:4127" | 200    |
        | b   | "Origin"         | "https://evil.example"  | 403    |
        | c   | "Origin"         | "http://localhost:4127" | 403    |
        | d   | "Sec-Fetch-Site" | "same-origin"           | 200    |
        | e   | "Sec-Fetch-Site" | "none"                  | 200    |
        | f   | "Sec-Fetch-Site" | "cross-site"            | 403    |
        | g   | "Sec-Fetch-Site" | "same-site"             | 403    |

    @API-004 @api
    Example: The text of a refusal of another site
      Given the guard in front of the server
      When a JSON POST arrives for host "127.0.0.1:4127" with header "Origin" set to "https://evil.example"
      Then the status is 403
      And the body is "Docket does not answer other sites."

  Rule: R3 The guard takes a change only as JSON, so a plain form on another site cannot send one
    Always: a refused change gets status 415 and the text "Docket takes changes only as JSON."
    Not: a GET or HEAD request needs a content type

    @API-005 @api
    Scenario Outline: Requests by method and content type
      Given the guard in front of the server
      When a <method> request arrives for host "127.0.0.1:4127" with content type <type>
      Then the status is <status>
      Examples:
        | row | method   | type                              | status |
        | a   | "POST"   | "application/json"                | 200    |
        | b   | "PUT"    | "application/json; charset=utf-8" | 200    |
        | c   | "POST"   | "text/plain"                      | 415    |
        | d   | "POST"   | "multipart/form-data"             | 415    |
        | e   | "DELETE" | ""                                | 415    |
        | f   | "GET"    | ""                                | 200    |
        | g   | "HEAD"   | ""                                | 200    |

  Rule: R4 A change whose body is not the JSON the endpoint expects is refused before anything is saved

    @API-006 @api
    Example: A settings change that is a JSON string, not an object
      Given the server
      When the JSON string "notjson" is posted to "/api/settings"
      Then the status is 400
      And the "error" field begins with "bad request:"

  Rule: R5 With nothing saved, the settings in effect are Docket's defaults

    @API-007 @api
    Scenario Outline: Defaults in the state
      Given the server with no saved settings
      When the state is fetched
      Then the config field <field> is <value>
      Examples:
        | row | field          | value    |
        | a   | "pollSeconds"  | "120"    |
        | b   | "concurrency"  | "2"      |
        | c   | "runCode"      | "true"   |
        | d   | "receipt"      | "true"   |
        | e   | "tend"         | "auto"   |
        | f   | "selfReview"   | "auto"   |
        | g   | "strategy"     | "single" |
        | h   | "instructions" | ""       |
        | i   | "pairLines"    | "100"    |

    @API-008 @api
    Example: The choices the Settings page offers
      Given the server with no saved settings
      When the state is fetched
      Then its "strategies" are "single, panel, swarm, critic, pair"
      And its "notifyKinds" are "read, lane, activity, tend"

  Rule: R6 Docket checks GitHub at most every 30 seconds
    Always: a shorter interval is refused with status 400 and the error "check GitHub at most every 30 seconds"

    @API-009 @api
    Scenario Outline: The poll interval
      Given the server
      When "pollSeconds" <seconds> is posted to "/api/settings"
      Then the status is <status>
      Examples:
        | row | seconds | status |
        | a   | 29      | 400    |
        | b   | 30      | 200    |
        | c   | 300     | 200    |

  Rule: R7 Docket reads between 1 and 6 pull requests at once
    Always: a number outside that is refused with status 400 and the error "read between 1 and 6 pull requests at once"

    @API-010 @api
    Scenario Outline: How many are read at once
      Given the server
      When "concurrency" <n> is posted to "/api/settings"
      Then the status is <status>
      Examples:
        | row | n | status |
        | a   | 0 | 400    |
        | b   | 1 | 200    |
        | c   | 6 | 200    |
        | d   | 7 | 400    |

    @API-011 @api
    Example: A saved number is what the state shows
      Given the server
      When "concurrency" 3 is posted to "/api/settings"
      And the state is fetched
      Then the config field "concurrency" is "3"

  Rule: R8 The agent on the user's pull requests (tend) and self-review are each set to auto, ask or off

    @API-012 @api
    Scenario Outline: Tend and self-review modes
      Given the server
      When <field> <value> is posted to "/api/settings"
      Then the status is <status>
      And the error is <error>
      Examples:
        | row | field        | value       | status | error                                 |
        | a   | "tend"       | "ask"       | 200    | ""                                    |
        | b   | "tend"       | "off"       | 200    | ""                                    |
        | c   | "tend"       | "sometimes" | 400    | "tend must be auto, ask or off"       |
        | d   | "selfReview" | "ask"       | 200    | ""                                    |
        | e   | "selfReview" | "sometimes" | 400    | "selfReview must be auto, ask or off" |

    @API-013 @api
    Example: A saved tend mode is what the state shows
      Given the server
      When "tend" "ask" is posted to "/api/settings"
      And the state is fetched
      Then the config field "tend" is "ask"

  Rule: R9 The reading strategy is one of single, panel, swarm, critic or pair
    Always: any other is refused with status 400 and the error "strategy must be one of single, panel, swarm, critic, pair"

    @API-014 @api
    Scenario Outline: Reading strategies
      Given the server
      When "strategy" <strategy> is posted to "/api/settings"
      Then the status is <status>
      Examples:
        | row | strategy | status |
        | a   | "single" | 200    |
        | b   | "panel"  | 200    |
        | c   | "swarm"  | 200    |
        | d   | "critic" | 200    |
        | e   | "pair"   | 200    |
        | f   | "mob"    | 400    |

  Rule: R10 Standing instructions are saved without surrounding space, and are kept to 4000 characters
    Always: longer instructions are refused with status 400 and the error "keep standing instructions under 4000 characters; these are " followed by their length
    Not: space around the instructions counts toward the limit

    @API-015 @api
    Example: Surrounding space is dropped
      Given the server
      When "instructions" "  Flag new SQL.  " is posted to "/api/settings"
      And the state is fetched
      Then the config field "instructions" is "Flag new SQL."

    @API-016 @api
    Scenario Outline: The length limit
      Given the server
      When "instructions" of <n> copies of "x" are posted to "/api/settings"
      Then the status is <status>
      And the error is <error>
      Examples:
        | row | n    | status | error                                                              |
        | a   | 4000 | 200    | ""                                                                 |
        | b   | 4001 | 400    | "keep standing instructions under 4000 characters; these are 4001" |

    @API-017 @api
    Example: The limit counts characters, not bytes
      Given the server
      When "instructions" of 3000 copies of "é" are posted to "/api/settings"
      Then the status is 200

  Rule: R11 Model prices are never below zero, and blank agent folders are dropped

    @API-018 @api
    Example: A negative price
      Given the server
      When the price of model "m" with input -1 is posted to "/api/settings"
      Then the status is 400
      And the error is "a price for m is below zero"

    @API-019 @api
    Example: Agent folders are trimmed and blanks dropped
      Given the server
      When "agentPath" " /opt/bin " and "" are posted to "/api/settings"
      And the state is fetched
      Then the config field "agentPath" is "/opt/bin"

  Rule: R12 A repository's settings name it as owner/name, or by its GitHub URL
    Always: any other name is refused with status 400 and the error "name a repository as owner/name"

    @API-020 @api
    Scenario Outline: Repository names
      Given the server
      When "off" true is posted to "/api/repo" for repository <repo>
      Then the status is <status>
      Examples:
        | row | repo                              | status |
        | a   | "acme/ledger"                     | 200    |
        | b   | "https://github.com/acme/ledger"  | 200    |
        | c   | "https://github.com/acme/ledger/" | 200    |
        | d   | "not a repo"                      | 400    |
        | e   | "acme/ledger/extra"               | 400    |

  Rule: R13 Each repository can override run-code, tend, self-review and the reading strategy, and "default" clears an override
    Always: the repository list shows "default" for a setting the repository does not override
    Always: a setting left out of a change is kept

    @API-021 @api
    Scenario Outline: Invalid overrides
      Given the server
      When <field> <value> is posted to "/api/repo" for repository "acme/ledger"
      Then the status is 400
      And the error is <error>
      Examples:
        | row | field      | value       | error                                                                   |
        | a   | "runCode"  | "maybe"     | "runCode must be default, on or off"                                    |
        | b   | "tend"     | "sometimes" | "tend must be default, auto, ask or off"                                |
        | c   | "self"     | "maybe"     | "self must be default, auto, ask or off"                                |
        | d   | "strategy" | "mob"       | "strategy must be default or one of single, panel, swarm, critic, pair" |

    @API-022 @api
    Example: Overrides show in the repository list
      Given the server
      When "runCode" "off", "tend" "ask", "self" "off" and "strategy" "critic" are posted to "/api/repo" for repository "acme/ledger"
      Then the status is 200
      And the repository list row "acme/ledger" has "runCode" "off"
      And it has "tend" "ask"
      And it has "self" "off"
      And it has "strategy" "critic"
      And the row "acme/web-app" has "runCode" "default"

    @API-023 @api
    Example: A setting left out is kept
      Given the server with "tend" "ask" posted to "/api/repo" for repository "acme/ledger"
      When "strategy" "panel" is posted to "/api/repo" for repository "acme/ledger"
      Then the repository list row "acme/ledger" has "tend" "ask"
      And it has "strategy" "panel"

    @API-024 @api
    Example: Back to the defaults leaves nothing behind
      Given the server with "tend" "ask" posted to "/api/repo" for repository "acme/unknown"
      When "tend" "default" is posted to "/api/repo" for repository "acme/unknown"
      Then the status is 200
      And the repository list has no row "acme/unknown"

  Rule: R14 Turning Docket off for a repository takes its pull requests out of the inbox and refuses a pasted reference to one

    @API-025 @api
    Example: A repository turned off leaves the inbox
      Given the server, whose inbox has "acme/ledger#311" and "acme/ledger#318"
      When "off" true is posted to "/api/repo" for repository "acme/ledger"
      And GitHub has been checked again
      Then the inbox has no row with key "acme/ledger#311"
      And it has no row with key "acme/ledger#318"
      And the repository list row "acme/ledger" has "off" "true"

    @API-026 @api
    Example: Pasting a pull request of a repository turned off
      Given the server with "off" true posted to "/api/repo" for repository "acme/ledger"
      When the reference "acme/ledger#311" is posted to "/api/add"
      Then the status is 400
      And the error is "Docket is turned off for acme/ledger: turn it on in Settings, under Policy"

  Rule: R15 A pasted reference is a pull request named as owner/repo#number or by its URL, and the answer is its key

    @API-027 @api
    Scenario Outline: References that are pull requests
      Given the server
      When the reference <ref> is posted to "/api/add"
      Then the status is 200
      And the "key" field is <key>
      Examples:
        | row | ref                                                 | key                 |
        | a   | "acme/ledger#311"                                   | "acme/ledger#311"   |
        | b   | "https://github.com/acme/web-app/pull/2214"         | "acme/web-app#2214" |
        | c   | " https://github.com/acme/web-app/pull/2214/files " | "acme/web-app#2214" |
        | d   | "github.com/acme/ledger/pull/311"                   | "acme/ledger#311"   |

    @API-028 @api
    Scenario Outline: References that are not
      Given the server
      When the reference <ref> is posted to "/api/add"
      Then the status is 400
      And the error is "that does not look like a pull request: use owner/repo#123 or its URL"
      Examples:
        | row | ref             |
        | a   | "hello"         |
        | b   | "acme/ledger#0" |
        | c   | "acme/ledger"   |

    @API-029 @api
    Example: Pasting one of the user's own pull requests starts its self-review
      Given the server, signed in as "devenjarvis", who wrote "acme/payments-api#4140"
      When the reference "acme/payments-api#4140" is posted to "/api/add"
      Then the status is 200
      And the "key" field is "acme/payments-api#4140"
      And the inbox row "acme/payments-api#4140" has status "Self-reviewing"

    @API-030 @api
    Example: Pasting one of the user's own where self-review is off
      Given the server with "self" "off" posted to "/api/repo" for repository "acme/payments-api"
      When the reference "acme/payments-api#4140" is posted to "/api/add"
      Then the status is 400
      And the error is "self-review is off for this repository: change it in Settings, under Policy"

  Rule: R16 Snoozing puts a row under Waiting on others until the pull request changes or until tomorrow morning, and waking brings it back
    Always: a snoozed row has band "waiting", status "Snoozed" and its snooze kind in "snoozed"
    Not: a snooze of a pull request that is not in the inbox is kept

    @API-031 @api
    Scenario Outline: Snoozing a row
      Given the server, whose inbox row "acme/ledger#318" has band "closer"
      When "acme/ledger#318" is snoozed with kind <kind>
      Then the status is 200
      And the inbox row "acme/ledger#318" has band "waiting"
      And it has status "Snoozed"
      And it has snoozed <kind>
      And it has why <why>
      Examples:
        | row | kind       | why                                             |
        | a   | "change"   | "Snoozed until it has new commits or comments." |
        | b   | "tomorrow" | "Snoozed until tomorrow morning."               |

    @API-032 @api
    Example: Waking a snoozed row
      Given the server, whose inbox row "acme/ledger#318" is snoozed with kind "change"
      When "acme/ledger#318" is snoozed with kind ""
      Then the status is 200
      And the inbox row "acme/ledger#318" has band "closer"
      And it has snoozed ""

    @API-033 @api
    Scenario Outline: Snoozes that are refused
      Given the server
      When <key> is snoozed with kind <kind>
      Then the status is 400
      And the error is <error>
      Examples:
        | row | key               | kind      | error                                       |
        | a   | "acme/ledger#318" | "forever" | "snooze until it changes or until tomorrow" |
        | b   | "acme/nope#1"     | "change"  | "no such pull request in the inbox"         |

    @API-034 @api
    Example: Waking a pull request that is not snoozed
      Given the server
      When "acme/nope#1" is snoozed with kind ""
      Then the status is 200
      And the "ok" field is "true"

  Rule: R17 A review is posted only once its brief is in
    Always: posting a review that is still being read, or that is not in the queue, is refused with status 400 and the error "this review is not ready yet"

    @API-035 @api
    Scenario Outline: Posting before the brief
      Given the server, whose review "acme/ledger#311" is still being read
      When an "APPROVE" review of <key> is posted to "/api/post"
      Then the status is 400
      And the error is "this review is not ready yet"
      Examples:
        | row | key               |
        | a   | "acme/ledger#311" |
        | b   | "acme/none#1"     |

  Rule: R18 A merge needs the page to say the user confirmed it, and only https links are opened

    @API-036 @api
    Example: A merge without confirm
      Given the server, where "acme/payments-api#4133" is ready to merge
      When a "merge" of "acme/payments-api#4133" with method "SQUASH" and no confirm is posted to "/api/act"
      Then the status is 400
      And the error is "a merge needs confirm: true"

    @API-037 @api
    Example: A confirmed merge
      Given the server, where "acme/payments-api#4133" is ready to merge
      When a "merge" of "acme/payments-api#4133" with method "SQUASH" and confirm true is posted to "/api/act"
      Then the status is 200
      And the "ok" field is "true"

    @API-038 @api
    Scenario Outline: Opening a link
      Given the server with no window to open links in
      When the link <url> is posted to "/api/open"
      Then the status is <status>
      And the body has <field> <value>
      Examples:
        | row | url                  | status | field    | value                            |
        | a   | "https://github.com" | 200    | "native" | "false"                          |
        | b   | "http://github.com"  | 400    | "error"  | "only https links can be opened" |

  Rule: R19 Asking for something Docket does not have is answered with a status and an error the UI can show

    @API-039 @api
    Scenario Outline: Unknown things
      Given the server
      When <path> is fetched
      Then the status is <status>
      And the error is <error>
      Examples:
        | row | path                                     | status | error                           |
        | a   | "/api/review?key=acme%2Fnone%231"        | 404    | "no such review"                |
        | b   | "/api/mine/pr?key=acme%2Fnone%231"       | 404    | "no such pull request of yours" |
        | c   | "/api/log?key=acme%2Fledger%23318&job=x" | 400    | "bad job id"                    |

  Rule: R20 The pair's line limit is a whole number of changed lines, 0 or more
    Always: a negative limit is refused with status 400 and the error "the pair's line limit is 0 or more"

    @API-040 @api
    Scenario Outline: The pair's line limit
      Given the server
      When "pairLines" <n> is posted to "/api/settings"
      Then the status is <status>
      And the error is <error>
      Examples:
        | row | n   | status | error                                |
        | a   | -1  | 400    | "the pair's line limit is 0 or more" |
        | b   | 0   | 200    | ""                                   |
        | c   | 250 | 200    | ""                                   |

    @API-041 @api
    Example: A saved limit of 0 is what the state shows
      Given the server
      When "pairLines" 0 is posted to "/api/settings"
      And the state is fetched
      Then the config field "pairLines" is "0"

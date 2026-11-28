Feature: Talking to GitHub, the agent's sandbox and checkouts
  Prefix: PLAT
  Docket finds pull requests and reads their state through the user's own gh, makes throwaway checkouts of each pull request's head and fork point, and starts the user's own ACP agent in them.
  While the agent works, Docket answers its file and command requests only inside the directories the job allows, keeps what commands print within a limit, and adds up the tokens and cost the agent reports.

  Terms:
    reference: what the user pastes to name a pull request, such as "acme/api#12" or its URL
    inbox search: the GitHub searches Docket runs to find pull requests waiting on the viewer
    why: the reasons a found pull request is in the inbox, such as "review requested" or "assigned"
    detail: a pull request's merge state, checks and conversation, read in one GraphQL query
    fake gh: a stand-in gh program the GitHub client is pointed at, which answers each call with canned JSON and records the calls
    review directory: the directory that holds one review's head and base checkouts, scratch and out
    policy: the directories one agent job can read, write and run commands in
    fork point: the commit the pull request branched from, its merge base with the base branch
    newline: a \n inside a quoted value stands for a newline

  Rule: R1 A pasted reference names a pull request as owner/repo#N, owner/repo/pull/N or a github.com URL, and anything after the number is ignored

    @PLAT-001 @unit
    Scenario Outline: References that name a pull request
      Given the reference <text>
      When it is parsed
      Then it names owner <owner>, repository <repo> and number <number>
      Examples:
        | row | text                                        | owner    | repo     | number |
        | a   | "acme/api#12"                               | "acme"   | "api"    | 12     |
        | b   | "github.com/acme/api/pull/12"               | "acme"   | "api"    | 12     |
        | c   | "https://github.com/acme/api/pull/12"       | "acme"   | "api"    | 12     |
        | d   | "https://github.com/acme/api/pull/12/files" | "acme"   | "api"    | 12     |
        | e   | "acme/api/pull/12"                          | "acme"   | "api"    | 12     |
        | f   | "acme/api#12 please"                        | "acme"   | "api"    | 12     |
        | g   | "my.org/api-v2#7"                           | "my.org" | "api-v2" | 7      |
        | h   | "github.com/acme/api#12"                    | "acme"   | "api"    | 12     |

  Rule: R2 A reference without a repository, without a positive pull request number, or on another host is not a pull request
    Not: an issue link, a bare number or a GitLab link is read as a pull request

    @PLAT-002 @unit
    Scenario Outline: References that are refused
      Given the reference <text>
      When it is parsed
      Then it is "not a pull request"
      Examples:
        | row | text                                      |
        | a   | "acme/api"                                |
        | b   | "#12"                                     |
        | c   | "acme/api#0"                              |
        | d   | "acme/api/issues/12"                      |
        | e   | "https://gitlab.com/acme/api/pull/12"     |
        | f   | "https://www.github.com/acme/api/pull/12" |
        | g   | "acme/api#99999999999999999999"           |
        | h   | " acme/api#12"                            |

  Rule: R3 The inbox search finds open pull requests in unarchived repositories where the viewer's review is requested, directly or through a team, or that are assigned to the viewer and written by someone else
    Always: GitHub's review-requested search covers requests to the viewer and to the viewer's teams
    Always: the viewer's own open pull requests come from a separate author search

    @PLAT-003 @unit
    Example: The searches Docket runs
      Given a fake gh whose searches find nothing
      When the GitHub client lists the pull requests waiting on the viewer and then the viewer's own
      Then the searches it ran are "is:pr is:open archived:false review-requested:@me; is:pr is:open archived:false assignee:@me -author:@me; is:pr is:open archived:false author:@me"

  Rule: R4 Each pull request the inbox search finds appears once, with every reason it was found, in the order the searches ran

    @PLAT-004 @unit
    Example: A pull request found by both searches
      Given a fake gh whose review-requested search finds "acme/api#12" and "acme/web#3"
      And whose assigned search finds "acme/web#3" and "acme/cli#40"
      When the GitHub client lists the pull requests waiting on the viewer
      Then the pull requests are "acme/api#12; acme/web#3; acme/cli#40"
      And the why of "acme/api#12" is "review requested"
      And the why of "acme/web#3" is "review requested; assigned"
      And the why of "acme/cli#40" is "assigned"

    @PLAT-005 @unit
    Example: The viewer's own pull requests are marked as theirs
      Given a fake gh whose author search finds number 77 titled "Retry webhooks" by "pat" with repository URL "https://api.github.com/repos/acme/api"
      When the GitHub client lists the viewer's own pull requests
      Then the pull requests are "acme/api#77"
      And the first one has title "Retry webhooks", author "pat" and why "yours"

  Rule: R5 When gh is missing or not signed in, every GitHub call fails with one message that says how to sign in

    @PLAT-006 @unit
    Scenario Outline: gh cannot be used
      Given <gh>
      When the GitHub client asks for the signed-in login
      Then the error is "the GitHub CLI (gh) is not installed or not signed in: run `gh auth login`"
      Examples:
        | row | gh                                                                                   |
        | a   | "a gh program name that is not on PATH"                                              |
        | b   | "a fake gh that fails and prints: To get started with GitHub CLI, run gh auth login" |
        | c   | "a fake gh that fails and prints: You are not logged in to any GitHub hosts"         |

    @PLAT-007 @unit
    Example: Another failure names the endpoint and what gh printed
      Given a fake gh that fails reading "repos/acme/api/pulls/12" and prints "gh: Not Found (HTTP 404)"
      When the GitHub client reads pull request "acme/api#12"
      Then the error is "gh api repos/acme/api/pulls/12: gh: Not Found (HTTP 404)"

  Rule: R6 A pull request read in full carries its head and base commits and branches, its size, and a state of "open", "closed" or "merged"

    @PLAT-008 @unit
    Scenario Outline: The state of a pull request
      Given a fake gh that answers pull request "acme/api#12" with state <state> and merged <merged>
      When the GitHub client reads pull request "acme/api#12"
      Then its state is <result>
      Examples:
        | row | state    | merged  | result   |
        | a   | "open"   | "false" | "open"   |
        | b   | "closed" | "false" | "closed" |
        | c   | "closed" | "true"  | "merged" |

    @PLAT-009 @unit
    Example: Commits, branches and size
      Given a fake gh that answers pull request "acme/api#12" with head "abc123" on "fix-retry", base "def456" on "main", 120 additions, 30 deletions and 4 changed files
      When the GitHub client reads pull request "acme/api#12"
      Then its head is "abc123" on "fix-retry" and its base is "def456" on "main"
      And it has 120 additions, 30 deletions and 4 files

  Rule: R7 A pull request's merge state lists the merge methods the repository allows, the reviewers asked for, the review decision, auto-merge, and the head repository

    @PLAT-010 @unit
    Example: Merge state from the detail query
      Given a fake gh whose detail answer has merge commits "off", squash "on", rebase "on" and auto-merge allowed "on"
      And the pull request has id "PR_1", mergeable "MERGEABLE", merge state "BLOCKED" and review decision "CHANGES_REQUESTED"
      And auto-merge is on with method "SQUASH", the head repository is "someone/api" and maintainers can modify it "true"
      And review is requested from user "maya" and team "platform"
      When the GitHub client reads the detail of "acme/api#88"
      Then the merge methods are "SQUASH; REBASE"
      And the node id is "PR_1", mergeable is "MERGEABLE" and the merge state is "BLOCKED"
      And the review decision is "CHANGES_REQUESTED" and auto-merge is "SQUASH"
      And the head repository is "someone/api" and maintainers can modify it is "true"
      And the requested reviewers are "maya; platform"

    @PLAT-011 @unit
    Scenario Outline: A detail answer without a pull request
      Given a fake gh whose detail answer is <answer>
      When the GitHub client reads the detail of "acme/api#88"
      Then the error is <error>
      Examples:
        | row | answer                                                                 | error                                                             |
        | a   | "a repository whose pull request is null"                              | "GitHub returned no such pull request"                            |
        | b   | "errors: Could not resolve to a Repository, and: Something went wrong" | "GitHub: Could not resolve to a Repository; Something went wrong" |

  Rule: R8 Checks on the pull request's last commit are read from both check runs and commit statuses, and a commit status still waiting reads as a pending check
    Always: a check run from GitHub Actions carries its workflow name, run id and job id, so a failed job can be re-run and its log read

    @PLAT-012 @unit
    Example: A failed Actions check run
      Given a fake gh whose detail answer has a check run "test", status "COMPLETED", conclusion "FAILURE", required "true", job id 9001, in workflow "CI" run 500
      When the GitHub client reads the detail of "acme/api#88"
      Then the check "test" has status "COMPLETED" and conclusion "FAILURE"
      And it is required "true", has run id 500, job id 9001 and workflow "CI"
      And it counts as failed "true"

    @PLAT-013 @unit
    Scenario Outline: Commit statuses as checks
      Given a fake gh whose detail answer has a commit status "deploy/preview" in state <state> with target URL "https://preview.example/88"
      When the GitHub client reads the detail of "acme/api#88"
      Then the check "deploy/preview" has status <status> and conclusion <conclusion>
      And its URL is "https://preview.example/88"
      Examples:
        | row | state      | status      | conclusion |
        | a   | "PENDING"  | "PENDING"   | ""         |
        | b   | "EXPECTED" | "PENDING"   | ""         |
        | c   | "SUCCESS"  | "COMPLETED" | "SUCCESS"  |
        | d   | "FAILURE"  | "COMPLETED" | "FAILURE"  |
        | e   | "ERROR"    | "COMPLETED" | "ERROR"    |

  Rule: R9 A pull request's conversation holds its reviews, its line threads with the code they sit on, and its comments, and a deleted account reads as "ghost"

    @PLAT-014 @unit
    Example: Reviews, a line thread and a comment
      Given a fake gh whose detail answer has a review by "maya" in state "CHANGES_REQUESTED" saying "A few things."
      And a thread "T_1" on "retry.go" line 41, resolved "false", outdated "true"
      And the thread's first comment by "maya" says "Rename this." on diff hunk "@@ -40,3 +40,4 @@"
      And the thread's second comment has no author and says "ghost reply"
      And a comment by "bot" saying "Preview ready."
      When the GitHub client reads the detail of "acme/api#88"
      Then the reviews are "maya CHANGES_REQUESTED A few things."
      And the thread "T_1" is on "retry.go" line 41, resolved "false", outdated "true", with diff hunk "@@ -40,3 +40,4 @@"
      And the thread's comment authors are "maya; ghost"
      And the comments are "bot Preview ready."

  Rule: R10 Without a policy for its session, the agent can read, write and run nothing through Docket
    Always: every refusal is an "outside this job's file policy" error, so a refusal can be told apart from an I/O error

    @PLAT-015 @unit
    Example: A read in a session with no policy
      Given an agent session "s1" with no policy
      When the agent asks to read "/work/rev/head/a.go"
      Then the request fails with code -32602
      And the message is "docket: outside this job's file policy: docket has no file policy for this session, so it may not read /work/rev/head/a.go"

  Rule: R11 The review and ask jobs read anything in the review directory, write only in scratch and out, and run commands only in the head checkout, the base checkout and scratch
    Always: a path is judged after ".." and symlinks are resolved, so a path that leaves the allowed directories is refused
    Not: a directory whose name merely starts with an allowed directory's name is allowed

    @PLAT-016 @unit
    Scenario Outline: What the review policy allows
      Given the <job> policy for review directory "/work/rev" with head "/work/rev/head", base "/work/rev/base", scratch "/work/rev/scratch" and out "/work/rev/out"
      When the agent asks to <action> <path>
      Then the request is <outcome>
      Examples:
        | row | job      | action            | path                              | outcome   |
        | a   | "review" | "read"            | "/work/rev/head/a.go"             | "allowed" |
        | b   | "review" | "read"            | "/work/rev/base/a.go"             | "allowed" |
        | c   | "review" | "read"            | "/work/rev/out/brief.json"        | "allowed" |
        | d   | "review" | "read"            | "/work/rev"                       | "allowed" |
        | e   | "review" | "read"            | "/work/rev2/a.go"                 | "refused" |
        | f   | "review" | "read"            | "/work/rev/head/../../etc/passwd" | "refused" |
        | g   | "review" | "read"            | "a.go"                            | "refused" |
        | h   | "review" | "write"           | "/work/rev/out/brief.json"        | "allowed" |
        | i   | "review" | "write"           | "/work/rev/scratch/new/probe.sh"  | "allowed" |
        | j   | "review" | "write"           | "/work/rev/head/a.go"             | "refused" |
        | k   | "review" | "run commands in" | "/work/rev/head"                  | "allowed" |
        | l   | "review" | "run commands in" | "/work/rev/base"                  | "allowed" |
        | m   | "review" | "run commands in" | "/work/rev/scratch"               | "allowed" |
        | n   | "review" | "run commands in" | "/work/rev/out"                   | "refused" |
        | o   | "ask"    | "write"           | "/work/rev/out/answer.md"         | "allowed" |
        | p   | "ask"    | "run commands in" | "/work/rev/head"                  | "allowed" |

    @PLAT-017 @unit
    Scenario Outline: A refusal says where the job can write
      Given the <job> policy for review directory "/work/rev" with head "/work/rev/head", base "/work/rev/base", scratch "/work/rev/scratch" and out "/work/rev/out"
      When the agent asks to write "/work/rev/head/a.go"
      Then the error is <error>
      Examples:
        | row | job      | error                                                                                                                           |
        | a   | "review" | "outside this job's file policy: the review job may write only under /work/rev/scratch, /work/rev/out, not /work/rev/head/a.go" |
        | b   | "ask"    | "outside this job's file policy: the ask job may write only under /work/rev/scratch, /work/rev/out, not /work/rev/head/a.go"    |

    @PLAT-018 @unit
    Example: A command with no working directory runs in the head checkout
      Given the review policy for review directory "/work/rev" with head "/work/rev/head", base "/work/rev/base", scratch "/work/rev/scratch" and out "/work/rev/out"
      When the agent asks to run a command with no working directory
      Then the working directory is "/work/rev/head"

    @PLAT-019 @unit
    Scenario Outline: Symlinks are judged by where they lead
      Given a review directory on disk whose <dir> directory has a link <link> to <target>
      When the agent asks to <action> through the link
      Then the request is "refused" with a message containing <message>
      Examples:
        | row | dir    | link         | target           | action  | message                              |
        | a   | "head" | "etc"        | "/etc"           | "read"  | "the review job may read only under" |
        | b   | "out"  | "brief.json" | "a missing file" | "write" | "is a symlink to a missing target"   |

  Rule: R12 A job with no write or command directories can write or run nothing, and the refusal names the job

    @PLAT-020 @unit
    Example: A read-only lens job asks to write
      Given a policy for job "lens" that can read "/work/rev" and nothing else
      When the agent asks to write "/work/rev/out/x.json"
      Then the error is "outside this job's file policy: the lens job may not write any files (/work/rev/out/x.json)"

    @PLAT-021 @unit
    Example: A job with no command directories asks to run a command
      Given a policy for job "gate" with no directories
      When the agent asks to run a command in "/work/rev"
      Then the error is "outside this job's file policy: the gate job may not run commands"

  Rule: R13 The agent reads at most 10485760 bytes of one file, and can ask for a range of lines

    @PLAT-022 @unit
    Scenario Outline: The size limit on one read
      Given a file "big.bin" in the head checkout of <size> bytes
      When the agent asks to read it under the review policy
      Then the read is <outcome> with message <message>
      Examples:
        | row | size     | outcome   | message                                                    |
        | a   | 10485759 | "allowed" | ""                                                         |
        | b   | 10485760 | "allowed" | ""                                                         |
        | c   | 10485761 | "refused" | "big.bin is 10485761 bytes; docket reads at most 10485760" |

    @PLAT-023 @unit
    Scenario Outline: Reading a range of lines
      Given a file in the head checkout holding "a\nb\nc\nd\n"
      When the agent asks to read it from line <line> for <limit> lines
      Then the content is <content>
      Examples:
        | row | line | limit | content  |
        | a   | 2    | 2     | "b\nc\n" |
        | b   | 1    | 1     | "a\n"    |
        | c   | 3    | 10    | "c\nd\n" |
        | d   | 9    | 1     | ""       |

  Rule: R14 A command keeps at most the last 1048576 bytes of what it prints, or the limit the agent asks for, and says when output was dropped
    Always: output is cut on a character boundary, so a multi-byte character is never split

    @PLAT-024 @unit
    Scenario Outline: The output limit the agent asks for
      Given the review policy for a review directory on disk
      When the agent runs <command> with an output limit of 10 bytes and waits for it to exit
      Then the output is <output> and truncated is <truncated>
      Examples:
        | row | command              | output       | truncated |
        | a   | "printf 012345678"   | "012345678"  | "false"   |
        | b   | "printf 0123456789"  | "0123456789" | "false"   |
        | c   | "printf 0123456789A" | "123456789A" | "true"    |
        | d   | "printf éé"          | "é"          | "true"    |

    @PLAT-025 @unit
    Scenario Outline: The default limit
      Given the review policy for a review directory on disk
      When the agent runs a command that prints <size> bytes with no output limit and waits for it to exit
      Then truncated is <truncated> and the output is <kept> bytes
      Examples:
        | row | size    | truncated | kept    |
        | a   | 1048575 | "false"   | 1048575 |
        | b   | 1048576 | "false"   | 1048576 |
        | c   | 1048577 | "true"    | 1048576 |

  Rule: R15 A command runs in its allowed working directory, through the shell when it is one command line, and reports its exit code

    @PLAT-026 @unit
    Scenario Outline: Commands and their exit codes
      Given the review policy for a review directory on disk
      When the agent runs <command> and waits for it to exit
      Then the output is <output> and the exit code is <code>
      Examples:
        | row | command               | output        | code |
        | a   | "echo hi; echo there" | "hi\nthere\n" | 0    |
        | b   | "sh -c 'exit 3'"      | ""            | 3    |

    @PLAT-027 @unit
    Example: An empty command
      Given the review policy for a review directory on disk
      When the agent runs " "
      Then the request fails with code -32602 and message "command is required"

  Rule: R16 Docket tells the user whether the agent's file and command access went through its policy: "enforced", "soft" when the agent used its own tools instead, or "unknown" before it touched anything

    @PLAT-028 @unit
    Scenario Outline: Isolation from what the agent did
      Given a new agent client
      When the agent <did>
      Then the isolation state is <state>
      And the isolation detail is <detail>
      Examples:
        | row | did                                                                | state      | detail                                                                                                                                                 |
        | a   | "has done nothing"                                                 | "unknown"  | "The agent has not touched any files yet."                                                                                                             |
        | b   | "asked Docket to read a file"                                      | "enforced" | "The agent reads, writes and runs commands through Docket, which limits each job to its own directories."                                              |
        | c   | "completed its own read tool call"                                 | "soft"     | "The agent reads and writes files with its own tools, so Docket's per-job file policy is not enforced; its own permission prompts are the boundary."   |
        | d   | "completed its own execute tool call"                              | "soft"     | "The agent runs commands with its own tools, so Docket's per-job command policy is not enforced; its own permission prompts are the boundary."         |
        | e   | "completed its own read and execute tool calls"                    | "soft"     | "The agent reads files and runs commands with its own tools, so Docket's per-job policy is not enforced; its own permission prompts are the boundary." |
        | f   | "completed its own read tool call and asked Docket to read a file" | "enforced" | "The agent reads, writes and runs commands through Docket, which limits each job to its own directories."                                              |
        | g   | "started its own read tool call that has not completed"            | "unknown"  | "The agent has not touched any files yet."                                                                                                             |

  Rule: R17 Usage is added up per model across sessions: tokens from every turn that reports them, and the latest running cost each session reported
    Always: a turn that reports no total counts its input, output and thought tokens as the total
    Not: a running cost is added to itself each time the agent repeats it

    @PLAT-029 @unit
    Example: Two models on one client
      Given an agent on model "Big" that reports 100 input, 50 output, 150 total and 40 cache-read tokens and a running cost rising by 0.25 "USD" each turn
      When session one runs 2 turns on "Big"
      And session two switches to model "Other" and runs 1 turn
      Then the usage for "Big" is 2 turns, 200 input, 100 output, 300 total and 80 cache-read tokens, costing 0.5 in "USD"
      And the usage for "Other" is 1 turn, 100 input tokens, costing 0.25 in "USD"
      And the models are listed as "Big; Other"

    @PLAT-030 @unit
    Example: A turn-ending state update with no total, and repeated running costs
      Given a new agent client
      When session "x" sends a state update whose usage is 10 input, 5 output and 3 thought tokens
      And session "x" sends usage updates with cost 0.3 and then 0.5 in "USD"
      And session "x" sends a usage update with no cost
      Then the usage is 1 turn with a total of 18 tokens
      And the cost is 0.5 in "USD"

  Rule: R18 For a quick job Docket picks the agent's smallest model: the first named haiku, then mini, flash, small or lite, matched as a whole word

    @PLAT-031 @unit
    Scenario Outline: The smallest model
      Given an agent offering the models <models>
      When the smallest model is picked
      Then the pick is <pick>
      Examples:
        | row | models                             | pick               |
        | a   | "opus-4; sonnet-4; haiku-4"        | "haiku-4"          |
        | b   | "gpt-5; gemini-flash; gpt-5-mini"  | "gpt-5-mini"       |
        | c   | "gemini-2.5-pro; gemini-2.5-flash" | "gemini-2.5-flash" |
        | d   | "big-lite; model-small"            | "model-small"      |
        | e   | "gemini-2.5-pro; opus-4"           | "none"             |

  Rule: R19 Docket knows five ACP agents, in this order, each with the command that starts its ACP server

    @PLAT-032 @unit
    Example: The known agents
      Given Docket's agent registry
      When it is listed
      Then the agent ids are "claude; codex; gemini; opencode; goose"
      And the names are "Claude Code; Codex; Gemini CLI; opencode; Goose"
      And the commands are "claude-agent-acp; codex-acp; gemini --experimental-acp; opencode acp; goose acp"

    @PLAT-033 @unit
    Scenario Outline: Naming an agent command
      Given the agent command <command>
      When it is named
      Then its display name is <name>
      Examples:
        | row | command                          | name          |
        | a   | "claude-agent-acp"               | "Claude Code" |
        | b   | "  gemini   --experimental-acp " | "Gemini CLI"  |
        | c   | "/usr/local/bin/my-agent --flag" | "my-agent"    |
        | d   | ""                               | ""            |

  Rule: R20 An agent is ready when the first word of its ACP command is on PATH, and found when its own CLI or its ACP command is

    @PLAT-034 @unit
    Scenario Outline: Detecting an agent
      Given a PATH that has <programs>
      When the agents are detected
      Then "Claude Code" is found <found> and ready <ready>
      Examples:
        | row | programs                   | found   | ready   |
        | a   | "claude; claude-agent-acp" | "true"  | "true"  |
        | b   | "claude"                   | "true"  | "false" |
        | c   | "claude-agent-acp"         | "true"  | "true"  |
        | d   | "codex"                    | "false" | "false" |

  Rule: R21 Agents are found on the user's configured agent path first, then the login shell's PATH, then the PATH Docket started with, each directory once
    Always: an empty PATH entry is dropped, since it would mean the current directory
    Not: a variable the launcher already set is replaced by the login shell's value

    @PLAT-035 @unit
    Example: Merging PATH
      Given the current PATH "/usr/bin:/bin"
      And the agent path "/opt/agents/bin"
      And the login shell PATH "/home/u/.nvm/bin::/usr/bin/"
      When the PATH is merged
      Then the PATH is "/opt/agents/bin:/home/u/.nvm/bin:/usr/bin/:/bin"
      And the added entries are "/opt/agents/bin; /home/u/.nvm/bin"

    @PLAT-036 @unit
    Example: A login shell fills in what is missing and leaves what is set
      Given a login shell whose PATH starts with "/home/u/.nvm/bin" and which sets "HTTPS_PROXY" to "http://proxy:8080" and "LANG" to "en_US.UTF-8"
      And Docket started with "LANG" set to "C" and "HTTPS_PROXY" unset
      When the environment is prepared with that shell
      Then "HTTPS_PROXY" is "http://proxy:8080" and "LANG" is "C"
      And the report's filled variables are "HTTPS_PROXY"
      And the PATH starts with "/home/u/.nvm/bin"

  Rule: R22 Each pull request head gets two throwaway checkouts under the review directory: the head, and the fork point, even when the base branch has moved on
    Always: the diff Docket returns runs from the fork point to the head

    @PLAT-037 @unit
    Example: Where a review's checkouts live
      Given Docket's home "/home/u/.docket" and pull request "acme/api#12" at head "0123456789abcdef"
      When the review layout is worked out
      Then the review directory is "/home/u/.docket/reviews/acme/api/12/0123456789"
      And the head, base, scratch and out directories are "head; base; scratch; out" inside it

    @PLAT-038 @unit
    Example: Head and fork point after the base branch moved
      Given a repository where "main" has "a.txt" as "one\ntwo\n" at the commit tagged "fork"
      And pull request 7's head changes "a.txt" to "one\nTWO\n" and adds "b.txt"
      And "main" then gains "c.txt"
      When Docket prepares the review of pull request 7 against "main"
      Then the merge base is the commit tagged "fork"
      And the head checkout's "a.txt" is "one\nTWO\n"
      And the base checkout's "a.txt" is "one\ntwo\n" and it has "c.txt" "false"
      And the diff mentions "+TWO" and "b.txt" but not "c.txt"

    @PLAT-039 @unit
    Example: A re-read reuses the checkouts and release removes them
      Given a review of pull request 7 that Docket has prepared once
      When Docket prepares it again and then releases it
      Then the second prepare's error is ""
      And after release the head checkout, base checkout and scratch exist "false"

  Rule: R23 The agent's writable checkout of the user's own pull request is only made where the user can push, and a push only ever fast-forwards the branch

    @PLAT-040 @unit
    Scenario Outline: Where Docket will make a writable checkout
      Given pull request "o/r#3" by "pat" whose branch is in <repo> with maintainers can modify <modifiable>
      When Docket prepares a writable checkout of it
      Then the result is <result>
      Examples:
        | row | repo        | modifiable | result                                                               |
        | a   | ""          | "false"    | "the pull request's branch is in a repository that no longer exists" |
        | b   | "someone/r" | "false"    | "the branch is in someone/r, which does not let you push to it"      |
        | c   | "someone/r" | "true"     | "ok"                                                                 |
        | d   | "pat/r"     | "false"    | "ok"                                                                 |
        | e   | "o/r"       | "false"    | "ok"                                                                 |

    @PLAT-041 @unit
    Scenario Outline: Pushes that are refused
      Given a writable checkout of pull request "o/r#3" on branch "feature"
      When <event>
      Then the push fails as <error>
      Examples:
        | row | event                                                                                   | error                                                   |
        | a   | "Docket pushes a commit that does not descend from the checkout's start"                | "the commit does not build on the branch's head"        |
        | b   | "someone pushes to feature on GitHub, then Docket pushes a fix on the checkout's start" | "the pull request's branch moved: someone pushed to it" |

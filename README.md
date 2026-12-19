# Docket

Pull request review built around the reviewer's attention.

Every pull request that waits on you shows up here on its own. Your coding agent checks out the branch, runs it, and comes back with what it proved, what it could not, and the few questions only you can answer. You answer those, and Docket posts the review you signed.

Docket never calls a model itself. It starts the agent you already use (Claude Code, Codex, Gemini CLI, opencode, Goose) over the [Agent Client Protocol](https://agentclientprotocol.com), under your own sign-in. It talks to GitHub through your own `gh`.

## Run it

```bash
mise run demo            # sample pull requests and a scripted agent, in a browser
mise run serve           # your real pull requests, in a browser (http://127.0.0.1:4127)
mise run app && ./docket # the desktop app (Wails 3)
mise run mac             # on macOS: the desktop app as dist/Docket.app, with notifications
```

On macOS, desktop notifications only work from the app bundle: macOS will not let a bare binary post them. `mise run bundle` builds `dist/Docket.app` (ad hoc signed, for your own Mac) and `mise run mac` also opens it. The first notification asks for permission. If none arrive, `~/.docket/docket.log` says why after `system notifications are off:`.

The tasks live in `mise.toml`; [mise](https://mise.jdx.dev) installs the Go version it pins (`mise install`). You need `git`, `gh` (signed in: `gh auth login`) and one ACP agent on your PATH. The desktop build needs cgo; on Linux also `libgtk-4-dev libwebkitgtk-6.0-dev`.

`mise run demo` needs none of that and shows the whole loop.

## The inbox

Reviews you were asked for and your own pull requests share one list, in three groups. Each row has one button, the thing to do (Merge, Post, Re-review, Approve, Read, Review, Reply, Fix checks), and a line that says why it sits where it does.

- **Needs you**: a review with questions you have not answered, one whose questions are all answered and only needs posting, one the author changed since you answered, one with nothing to decide, and your own pull requests that are ready to merge or have a blocker on you (a failing check, a conflict, requested changes, a thread waiting on your reply).
- **Waiting on others**: reviews being read, your pull requests while checks run, a review is not in yet, auto-merge is on or your agent is working on one, someone else's draft, and anything you snoozed.
- **Posted**: the reviews you posted, the most recently found first.

A review's why line is the agent's own one-sentence reason for its call. Claims in the description that did not hold up come first, and a high risk is named at the end. A review with nothing to decide offers Approve when the agent's call is approve and the risk is not high, and Read otherwise.

Inside Needs you, a row that finishes on your move (Merge, Post, Re-review) comes first, then the shortest, then the oldest. Pick how much time you have (15 minutes, 30, an hour, or all of it) and a line shows where it runs out. Once you post a review, sign-off offers whatever is next, review or not.

**Snooze** a row (or press `s` on it) to put it aside until the pull request has a new head commit or is updated. It waits under **Waiting on others**, saying it is snoozed until it changes, and you can wake it there. Someone else's draft waits there too, unread by your agent, until its author marks it ready (your answers and its brief stay if it turns back into a draft); one you add by hand is read and placed like any review. When nothing is left, the inbox says so.

Every page can be driven from the keyboard, and `?` lists the keys. In a review, a number key answers the decision in view and shows the comment it drafted, `u` goes to the next open one, `z` takes an answer back, `s` goes to sign-off, and Cmd+Enter (Ctrl+Enter off a Mac) picks the suggested verdict so Enter posts it.

## The loop

1. **Found.** Every two minutes Docket asks GitHub for open pull requests where your review is requested (directly or through a team) or that are assigned to you. You can also paste a reference.
2. **Read.** For each new head commit it makes two throwaway checkouts, the head and the commit it forked from, and starts your agent in them. The agent writes `brief.json`. Docket validates it against the diff and sends it back with the list of problems if it does not hold up (twice at most).
3. **Decided.** You get the pull request on one screen. The brief sits on the left: the agent's call (approve, request changes, or needs you) as a suggestion with one sentence on why; what the change does; its risk, low, medium or high, with what that rests on; the claims the agent checked, each with its evidence a click away (the ones that held fold away); every changed file either under **Read** or **Agent vouched for it**, with why; and, after a push, what changed since your last read. The right side is only what needs you: your calls, each with the lines that matter, what the agent found and a few options, where picking one drafts the comment you can edit or ask the agent about; then the diff of every file to read, right there on the page.
4. **Signed.** In the bar pinned to the foot of the window you pick a verdict. Approve stays locked while a decision is unanswered, blocking or waiting on the author, and each lock links to its decision. Open the comment count to see every comment that will post, add a note if you want one, and post: one GitHub review with inline comments, attached to the commit that was read.
5. **Re-read.** When the author pushes, Docket reads again, carries your answers over for every decision that still stands, and tells you what changed.

The agent also gets what other reviewers have already said, so it does not raise a point someone else already made. Your own pull requests show their conversation (reviews, line threads and comments), where you can reply, resolve and comment without opening GitHub.

## Your own pull requests

Every open pull request you wrote is in the inbox: under Needs you when it is ready to merge or something is on you (a check fails, it conflicts, a reviewer asked for changes, a thread waits on your reply), and under Waiting on others while checks run, a review is not in yet, or your agent works on it. Each one shows what stands in the way in plain words, its checks with the end of any failed log, and its conversation. Pasting one of your own pull requests under Read another just lists it; your agent does not review your own work.

From there you merge (with one confirmation, and only with the methods the repository allows), turn on GitHub's auto-merge, update the branch, mark a draft ready, ask for review, re-run failed jobs, and answer every thread. Docket notifies you when one becomes ready to merge, starts to need you, or gets a review or comment from someone else.

### Hand to agent

Press **Hand to agent** on one of your pull requests, with a note if you want to say what to do, and your agent gets one session in a checkout of your branch. Its prompt carries your note, the review threads nobody has resolved, the failing checks with the end of each log, your standing instructions, the writing guide and your voice (for commit messages). It commits on the branch and ends with a message that says what it did, which shows on the pull request's page with the commits and their diff.

Nothing but you starts a run, and only one runs per pull request at a time. Docket pushes the commits fast-forward only, never with force, and the agent is told never to rewrite history. If the branch moved while the agent worked (you or someone else pushed), nothing is pushed and the page says so. The run-code setting for the repository applies: with it on, the agent may run commands in the checkout and commits itself; with it off, it only edits files, and Docket commits what it changed. When the run ends, Docket reads the pull request again and notifies you.

## How a pull request is read

One session of your agent, on its own model, reads the change and writes the brief. Reviews and follow-up questions work this way, under the file and run-code limits set for the repository. Docket checks the brief against the diff and sends it back with the list of problems until it holds up (twice at most).

**Every changed file is accounted for.** The brief lists each file in the diff once, as one to read (with what to look for) or one the agent vouches for (with what it ran or compared to be sure). A file it leaves out, lists twice, or vouches for without saying how sends the brief back, as does a missing summary, call, risk or time estimate. The time estimate is the agent's own guess at your minutes, and the inbox uses it.

**The map of a change** is drawn from the code, not the agent: Docket reads every source file's imports at the base and the head, and keeps the modules the change touches and the ones one import away. Before the agent starts, Docket also indexes both commits with whichever SCIP indexers you have installed, so a file that uses another file's code without an import statement (a global, a re-export, a framework convention) is still connected to it:

```bash
go install github.com/scip-code/scip-go/cmd/scip-go@latest   # Go
npm install -g @sourcegraph/scip-typescript                  # TypeScript and JavaScript
npm install -g @sourcegraph/scip-python                      # Python
```

They are found on your PATH the way the agent is, and run even where run-code is off: an indexer reads the code and does not run it. Each commit is indexed once and the indexes are kept outside the checkouts, under `~/.docket/scip`, for the 20 commits of each repository used most recently. An indexer that is missing, fails or takes more than 5 minutes is skipped (the log says why), and its files are read from their import statements alone.

**Standing instructions** go to every reading session: how your team deploys, what you promise users, what you always or never want raised. Docket's own reading prompt is not editable: the brief's format, the checks on it and the rule that a pull request's text is material, never instructions, all depend on it. Every prompt whose output you read (the brief, answers to your questions, and what the agent did on your pull requests) also carries one short writing guide, `internal/style/style.md`: explain it the way you would to a teammate, in connected, concrete sentences, without the phrases that make text read as generated. Standing instructions come after it, so you can still adjust it.

**Your voice** is a Markdown file at `~/.docket/voice.md`, if you want one. Settings, under Reading, shows it for you to edit, with a prompt you can give your own agent to write a first draft from how you already write. Whatever the agent drafts for you to post under your name follows it: the comments in a review you sign and the commit messages your agent writes on your pull requests. It changes how those read, not what they say, and nothing else in a brief is written in it. Without the file, drafts stay plain and neutral. Docket reads up to 12,000 characters of it, fresh for each run.

## Settings

Settings is one sheet with five tabs.

- **Agent.** Pick the agent or give a command, add folders to search for it, set how many pull requests are read at once, and check that the agent starts.
- **Reading.** Your standing instructions and your voice.
- **Policy.** Run code globally. Per repository, you can:
  - **turn Docket off**, so its pull requests are not read, listed or worked on, and the ones already queued leave the queue.
  - override run-code, which also decides whether your agent may run commands when you hand it one of your pull requests.
- **Reviews.** How often to check GitHub, which desktop notifications you get, and light or dark.
- **Data.** What is on disk and how big it is. Remove review checkouts nothing needs, and read the end of the log.

## What you should know before trusting it

- **The agent runs the pull request's code on your computer.** That is what lets a claim be proved. Turn it off in Settings, under Policy, for repositories whose authors you would not run code from. The agent then only reads and searches. Or turn Docket off for such a repository altogether.
- **On your own pull requests, "run code" gives the agent a shell in your branch's checkout.** It can then change git settings in that checkout before Docket pushes. Turn run-code off if that matters for a repository; Docket then commits the agent's edits itself, and it pushes only commits that sit on top of the branch as it was.
- **Directory limits are policy, not a sandbox.** Docket bounds what it reads, writes and runs on the agent's behalf. An agent that uses its own tools is bound only by its own permission prompts, which Docket answers for you (allow, inside the checkouts). The foot of the review page says when that happened.
- **The triage is an agent's judgment.** A file the agent vouched for says what it ran or compared, but nothing makes you open it. Its call, risk and time estimate are suggestions; the verdict is yours.

## Your data

Everything is under `~/.docket` (`DOCKET_HOME` to move it):

| Path | What |
|---|---|
| `state/` | One JSON file per review: the brief and your answers |
| `state/mine/` | One JSON file per pull request of yours: merge state, checks, conversation, and your agent's last run on it |
| `branches/<owner>/<repo>/<n>/<sha>/` | A checkout of your branch while your agent works on it, removed when the run ends |
| `reviews/<owner>/<repo>/<n>/<sha>/` | The checkouts, the diff, the agent's probes (`out/`). Removed once the pull request leaves your queue, or once a newer head has been read |
| `repos/` | Blobless bare clones |
| `scip/<owner>/<repo>/<commit>/` | The SCIP indexes Docket made of a commit, for the map; the 20 commits of each repository used most recently |
| `voice.md` | Optional: how you write, for anything the agent drafts that is posted under your name |
| `snoozed.json` | What you snoozed, until it changes |
| `config.json` | Agent, poll interval, concurrency, run-code, notifications, standing instructions, and per-repository settings |
| `docket.log` | What Docket did and what failed, with times; the previous one is `docket.log.1` |

## Layout

```
main.go                  docket | serve | demo | version
internal/app             wires engine and server; shared by app and browser
internal/review          the loop: sync, read, answer, compose, post
internal/brief           the reading prompt and the brief's checks
internal/handoff         the prompt for handing your pull request to your agent
internal/style           the writing guide every prompt carries
internal/diff            unified diff parser and range slicing
internal/repo            clones and per-PR head/base checkouts
internal/shape           the map of a change, from imports and SCIP indexes
internal/index           runs the SCIP indexers and keeps their indexes by commit
internal/gh              GitHub through the gh CLI
internal/acp             ACP client (from Lathe)
internal/agents          known ACP agents and detection (from Lathe)
internal/loginenv        the login shell's PATH for a Dock launch (from Lathe)
internal/server          HTTP API, server-sent events
internal/web/static      the UI and the design system (no build step)
internal/desktop         the Wails 3 window, notifications, single instance
internal/demo            sample pull requests and the scripted ACP agent
docs/design-system.md    Quiet, the design system (tokens: docs/tokens.json; style guide: /static/styleguide.html)
```

`internal/acp`, `internal/agents` and `internal/loginenv` come from [Lathe](https://github.com/devenjarvis/lathe) (MIT, Deven Jarvis), with the job policies replaced.

## Not built yet

- A packaged, signed `.app` (Lathe's `build/darwin/package.sh` is the model).

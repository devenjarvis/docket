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

Reviews you were asked for and your own pull requests share one list, sorted by what to do first. Each row has one button, the thing to do (Merge, Review, Reply, Fix checks), and a line that says why it sits where it does.

- **Quick**: a minute or two each, and something merges or someone stops waiting. Merge a pull request that is ready, check a fix the agent held for you, post a review whose questions you have answered, look over what an author changed since you answered, reply to a thread, or nudge a review that has sat for two days.
- **Needs a closer look**: reviews with questions for you, and failing checks, conflicts or requested changes on yours.
- **Skim and approve**: reviews with nothing to decide.

Inside each group, a row that merges on your action comes first, then a review by someone who is reviewing one of yours, then anyone who has waited more than a day, then the shortest, then the oldest. Pick how much time you have (15 minutes, 30, an hour, or all of it) and a line shows where it runs out. Once you post a review, the sign-off sheet takes you to whatever is next, review or not.

**Snooze** a row (or press `s` on it) to put it aside until the pull request has new commits or comments, or until 8 the next morning. It waits under **Waiting on others** with what the agent, CI or other reviewers have, and you can wake it there. Someone else's draft waits there too, unread by your agent, until its author marks it ready (your answers and its brief stay if it turns back into a draft); one you add by hand is read and placed like any review. The reviews you posted are under **Back issues**. When nothing is left, the inbox is stamped closed and says what the last day came to.

Every page can be driven from the keyboard, and `?` lists the keys. In a review, a number key answers a decision and shows what it drafted, `z` takes that answer back, and on Sign-off Cmd+Enter (Ctrl+Enter off a Mac) picks the suggested verdict and Enter posts it.

## The loop

1. **Found.** Every two minutes Docket asks GitHub for open pull requests where your review is requested (directly or through a team) or that are assigned to you. You can also paste a reference.
2. **Read.** For each new head commit it makes two throwaway checkouts, the head and the commit it forked from, and starts your agent in them with your rulebook and what Docket knows of your familiarity with the repository. The agent writes `brief.json`. Docket validates it against the diff and sends it back with the list of problems if it does not hold up (twice at most).
3. **Decided.** You get the pull request as an issue of a zine you flip through, two pages at a time: a cover with one line per decision and how long it takes, the contents and the fact check (claims checked, where the changed lines go), Previously when the code is new to you, a feature spread per decision with a before/after, the evidence and Your call as a coupon whose ticked box drafts the comment, the full text, and the letters page. If the brief's parts leave any changed line out, the full text ends with one more part, In no part of the brief, so nothing in the change appears nowhere.
4. **Signed.** Approve stays locked while a decision is unanswered, blocking or waiting on the author. The review posts as one GitHub review with inline comments, attached to the commit that was read, with a receipt of what you read and what you took on the agent's proof.
5. **Re-read.** When the author pushes, Docket reads again, carries your answers over for every decision that still stands, and tells you what changed.

The agent also gets what other reviewers have already said, so it does not raise a point someone else already made. Every pull request has a Conversation sheet: reviews, line threads and comments, where you can reply, resolve and comment without opening GitHub.

## Your own pull requests

Every open pull request you wrote is in the inbox: in Quick or Needs a closer look when it needs you (it is ready to merge, a check fails, it conflicts, a reviewer asked for changes, a thread waits on your reply), and under Waiting on others while checks run or a review is not in yet. Each one shows what stands in the way in plain words, its checks with the end of any failed log, and its conversation.

From there you merge (with one confirmation, and only with the methods the repository allows), turn on GitHub's auto-merge, update the branch, mark a draft ready, ask for review, re-run failed jobs, and answer every thread. Docket notifies you when one becomes ready to merge, starts to need you, or gets a review or comment from someone else.

### Self-review

Your agent reviews each of your pull requests the way it reviews other people's, before anyone else looks. It reads every new head, so the top of the pull request's page says what the change does in plain words, how many changed lines need a reviewer's eye, and whether the description holds up against the code. Below that are its findings: what a reviewer would stop on, such as a bug, a claim the code does not keep, behaviour the description leaves out, a breach of your own rulebook or the repository's conventions, or a debug line left in.

Settle each finding on the same spreads you use for reviews, with the evidence, the before and after, and the lines that matter. There are three answers:

- **Fix first.** The fix goes to your agent, or you make it yourself.
- **Note for reviewers.** It stays as it is, and you explain why.
- **Fine as is.**

When the change's overall risk is medium or high, each way the agent gives to lower it becomes a finding of its own, headed by the axis it lowers: **Fix first** hands that change to your agent, and **Note for reviewers** tells them the risk you chose to keep.

Then **Wrap up**. Fixes you hand to your agent become a run on your branch that names the findings. Each commit goes through the same gate as any other step: small, clearly asked fixes go ahead on their own, and anything bigger waits for your OK, with Undo either way. Notes post together as one comment review on your pull request, in your words. Nothing is ever approved. When the fix is pushed, Docket reads the branch again, carries your answers over for findings that still stand, and says which ones the push resolved.

In the inbox, a self-review with open findings puts the pull request under Needs a closer look (**Self-review**), unless a failing check, a conflict or a reviewer's request comes first. A settled one that is not wrapped up yet goes under Quick (**Wrap up**). While a draft is being self-reviewed, it waits rather than offering Mark ready. Pasting one of your own pull requests under Read another starts its self-review.

Settings, under Policy, sets it to read every push (the default), only when you press **Self-review it**, or off. Each repository can override this. It uses the same agent and the same run-code setting as reviews, and its cost counts under your pull requests in The numbers.

### The agent works on them

Press **Let the agent work on it** on one of your pull requests, and your agent checks out the branch, reads the threads and the failed logs, and plans steps: a commit for what a reviewer asked or what broke a check, a reply, a resolve, a branch update, a re-run, or a merge of the base branch. After that first run, Docket starts it on its own when a reviewer comments or a check fails, and stops after three such runs in a row until you approve, send back or undo a step, or start a run yourself.

Each step goes through a gate before it runs. Fixed rules hold a step for you when it touches dependency manifests or lockfiles, toolchain versions, CI configuration, deletes or skips tests, changes more than 60 lines, resolves conflicts, or replies with anything but agreement or plain information. Every other step goes to a second session of the same agent, on its smallest model, which decides whether it is safe to do alone. A rename a reviewer asked for goes ahead; a change to how something starts up waits.

Steps that go ahead push to your branch as new commits on top, never with force. If you pushed in the meantime, the push fails and nothing is lost. Steps that wait show as cards with the diff or the reply text and the gate's reason: push or post it (you can edit a reply first), or send it back with a note the agent plans again with. Everything the agent did has an Undo: a revert commit on top, a deleted reply, or a reopened thread.

Settings has three choices: act on its own when it is safe (the default), always ask first, or off. Each can be set per repository.

## How a pull request is read

Settings, under Reading, picks one of five strategies. Each repository can override it under Policy. Every one ends in the same brief, checked by the same validator, under the same file and run-code limits.

- **One reader** (the default). One session of your agent, on its own model, reads the change and writes the brief.
- **Lens panel, then one reader.** Each lens is a quick, read-only session on your agent's smallest model (the one named haiku, mini, flash, small or lite), looking for one kind of problem: correctness, the description against the code, tests, security, rules and conventions, compatibility, and performance (off by default). Up to four run at once on one agent process. Then one session on the agent's own model gets their findings as leads, checks each one, runs what it needs to, drops what does not hold up (the brief's work log says which and why) and writes the brief. Each decision says which lens raised it.
- **Lens swarm, all small.** The same panel, with the brief written on the smallest model too.
- **One reader, then a critic.** One read, then a fresh session of the same model tries to knock down each decision and each proved claim, and rewrites the brief without what falls. The first brief is kept beside it as `out/first-brief.json`. If the critic cannot produce a brief that validates, the first one stands.
- **Two small readers, then a merge** ("pair"). Two sessions on the smallest model read the change at once, each in its own head and base checkouts, with run-code as set for the repository. The blind reader's `pr.json` has no description, so it judges the change from the code alone; the sighted reader has it. Then one session on the agent's own model merges their briefs: it drops duplicates, reruns the probes they cite, checks the claims and writes the brief, with each decision naming the readers that raised it. Their briefs are kept beside it as `out/blind-brief.json` and `out/sighted-brief.json`. A change with fewer changed lines (added plus removed) than the pair's line limit, 100 unless you change it in Settings, gets one sighted reader on the smallest model and no merge; a limit of 0 pairs every change. When one reader fails the merge works from the other's brief; when the merge fails, the sighted reader's brief stands, or the blind reader's when it alone finished; when both readers fail, the read fails.

**Lenses are yours to change.** They are Markdown files in `~/.docket/lenses/`, one per lens, with a name and an on/off switch in front matter and the focus in the body. Settings lets you turn them on and off, edit them, reset a built-in one, delete them and add your own. Docket wraps each lens in a prompt that keeps it read-only and fixes the shape of its findings, so a lens can change what is looked for but not what comes back.

**Standing instructions** go to every reading session, in every strategy: how your team deploys, what you promise users, what you always or never want raised. Docket's own reading prompt is not editable: the brief's format, the validator and the rule that a pull request's text is material, never instructions, all depend on it. Every prompt whose output you read (the brief, the critic, the pair's merge, answers to your questions, and the agent's plans on your pull requests) also carries one short writing guide, `internal/style/style.md`: Orwell's six rules, sentence rules from Simplified Technical English (ASD-STE100), and the phrases that make text read as generated. Standing instructions come after it, so you can still adjust it.

**Your voice** is a Markdown file at `~/.docket/voice.md`, if you want one. Settings, under Reading, shows it for you to edit, with a prompt you can give your own agent to write a first draft from how you already write. Whatever the agent drafts for you to post under your name follows it: the comments in a review you sign, the summary and reviewer notes on your own self-reviews, and the agent's replies on your pull requests. It changes how those read, not what they say, and nothing else in a brief is written in it. Without the file, drafts stay plain and neutral. Docket reads up to 12,000 characters of it, fresh for each run.

The numbers compares the strategies side by side (reads, failures, median time, cost per read, decisions per read, and how many decisions in the reviews you signed you made blocking; for the pair, also its one-reader reads and how many merged decisions only the blind reader, only the sighted reader or both found) and each lens (leads, how many were kept, how many became blocking).

## The numbers and Settings

**The numbers** is a page of its own, off the masthead.

- **Metrics.** What Docket did over the last 7, 30 or 90 days, or all time:
  - reviews signed per week, by verdict, and your time on each one, median and total, split across decisions, diff, brief and context.
  - your time against the lines that needed you.
  - how the agent's reads went: sent back by the validator, failed, read again after a push, claims proved and contradicted.
  - your decisions: answered, edited, blocking, follow-up questions.
  - how often each rule was kept or waved off.
  - what the agent did on your own pull requests.
  - the areas of each repository you know.
- **What the agent cost.** Tokens and dollars per job (reading, questions, your pull requests) and per model. Docket reads what the agent reports over ACP: the session's cost in `usage_update`, and each turn's tokens in the draft end-turn `usage` field. When an agent reports tokens but no cost, Docket estimates the cost from the per-model prices you enter under Agent. The table says which figures are reported and which are estimated. Tokens from a model with no price and no reported cost are counted, but not in dollars.
Settings is one sheet with five tabs.

- **Agent.** Pick the agent or give a command, add folders to search for it, set how many pull requests are read at once, check that the agent starts, and set model prices.
- **Reading.** The reading strategy, the lenses, your standing instructions and your voice.
- **Policy.** Run code globally. Per repository, you can:
  - **turn Docket off**, so its pull requests are not read, listed or worked on, and the ones already queued leave the queue.
  - override run-code.
  - override how the agent works on your pull requests.
  - override self-review.
  - override the reading strategy.
- **Reviews.** How often to check GitHub, the attention receipt, which desktop notifications you get, light or dark, and the colourway: the two riso inks Docket is printed in.
- **Data.** What is on disk and how big it is. Remove review checkouts nothing needs, copy or download the metrics ledger, read the end of the log, or clear the ledger.

The numbers come from `ledger.jsonl`, an append-only record Docket adds one line to for each finished read, question, posted review, run on your pull requests, and step outcome. Reviews leave `state/` once they leave the queue, so the ledger is the only history. It starts empty, on the day you first run a version that has it.

## What you should know before trusting it

- **The agent runs the pull request's code on your computer.** That is what lets a claim be proved. Turn it off in Settings, under Policy, for repositories whose authors you would not run code from. The agent then only reads and searches. Or turn Docket off for such a repository altogether.
- **On your own pull requests, "run code" gives the agent a shell in your branch's checkout.** It can then change git settings that Docket's own git reads when it undoes a fix. Turn run-code off if that matters for a repository; the gate still judges every change by its real diff.
- **Directory limits are policy, not a sandbox.** Docket bounds what it reads, writes and runs on the agent's behalf. An agent that uses its own tools is bound only by its own permission prompts, which Docket answers for you (allow, inside the checkouts). The contents page says when that happened.
- **The triage is an agent's judgment.** A section marked mechanical or verified is closed by default. Its proof is on the lid, and the spot-check picks a random hunk so the proof gets tested.
- **A tool that learns from you also learns your silences.** The contents page lists what nothing looked at.

## Your data

Everything is under `~/.docket` (`DOCKET_HOME` to move it):

| Path | What |
|---|---|
| `lenses/` | The panel's lenses: one Markdown file per lens |
| `rules/` | Your rulebook: one Markdown file per rule, `stats.json`, and a git history of every change |
| `state/` | One JSON file per review or self-review: the brief, your answers, your time |
| `state/mine/` | One JSON file per pull request of yours: merge state, checks, conversation, and the agent's last run |
| `tend/<owner>/<repo>/<n>/<sha>/` | The agent's checkouts of your branches |
| `reviews/<owner>/<repo>/<n>/<sha>/` | The checkouts, the diff, the agent's probes (`out/`). Removed once the pull request leaves your queue, or once a newer head has been read |
| `repos/` | Blobless bare clones |
| `voice.md` | Optional: how you write, for anything the agent drafts that is posted under your name |
| `map.json` | Which parts of which repositories you have reviewed, and when |
| `snoozed.json` | What you snoozed, and until when |
| `config.json` | Agent, poll interval, concurrency, run-code, receipt, notifications, model prices, agent-on-your-pull-requests, self-review, and per-repository settings |
| `ledger.jsonl` | One line per read, question, posted review, run and step, with the tokens and cost the agent reported: what The numbers is drawn from |
| `docket.log` | What Docket did and what failed, with times; the previous one is `docket.log.1` |

## Layout

```
main.go                  docket | serve | demo | version
internal/app             wires engine and server; shared by app and browser
internal/review          the loop: sync, read, answer, compose, post
internal/brief           the reading, lens, critic and merge prompts, and the brief validator
internal/diff            unified diff parser and range slicing
internal/repo            clones and per-PR head/base checkouts
internal/gh              GitHub through the gh CLI
internal/rules           the rulebook store
internal/lens            the lenses: focused reviewers the panel strategies run
internal/ledger          the history The numbers is drawn from, and its report
internal/owners          CODEOWNERS: which files are yours
internal/acp             ACP client (from Lathe)
internal/agents          known ACP agents and detection (from Lathe)
internal/loginenv        the login shell's PATH for a Dock launch (from Lathe)
internal/server          HTTP API, server-sent events
internal/web/static      the UI and the design system (no build step)
internal/desktop         the Wails 3 window, notifications, single instance
internal/demo            sample pull requests and the scripted ACP agent
docs/design-system.md    Overprint, the design system (tokens: docs/tokens.json; style guide: /static/styleguide.html)
```

`internal/acp`, `internal/agents` and `internal/loginenv` come from [Lathe](https://github.com/devenjarvis/lathe) (MIT, Deven Jarvis), with the job policies replaced.

## Not built yet

- Proposing rules from your past review comments across repositories.
- A packaged, signed `.app` (Lathe's `build/darwin/package.sh` is the model).
- Team membership for CODEOWNERS: only `@you` entries narrow your slice today.
- Handing blocking comments to the author's agent as tasks.

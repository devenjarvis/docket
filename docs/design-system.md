# Docket design system: Quiet

Docket is built around the reviewer's attention, so the page stays calm and gets out of the way: warm off-white paper, one ink for every word and line, and one red that only ever marks what waits on you. A pull request is read top to bottom on one page, in six parts, and the verdict is a bar pinned to the foot of the window.

## Where it lives

| File | What |
|---|---|
| `internal/web/static/docket.css` | The implementation: tokens, components and utilities. Components reference tokens only. |
| `docs/tokens.json` | The record of every token in both modes, with a usage note each, the type styles, and the contrast pairs. |
| `internal/web/tokens_test.go` | `TestTokensMatchStylesheet` fails when `docket.css` and `tokens.json` disagree, or when a colour is added to the stylesheet without being recorded. `TestContrast` fails when any pair in `tokens.json` drops under its minimum in either mode. |
| `internal/web/static/styleguide.html` | The living style guide: every token and the main components, rendered by `docket.css` itself. Open `/static/styleguide.html` while `mise run demo` runs. |

To change a colour: change it in its mode block in `docket.css` and in `tokens.json`, then `mise run test`.

## One ink, one red

| Token | Means | Used for |
|---|---|---|
| `--ink`, `--text`, `--text-2`, `--text-3` | what is in the pull request, and what the agent found | every word and line, at three strengths; the primary button; a chosen segment; solid badges |
| `--spot`, `--spot-ink`, `--spot-wash`, `--spot-edge` | **only ever yours** | the dot on a row that needs your judgment, the edge of a call that waits on you, a chosen option, "1 call for you", high risk, the cut line where your time runs out, and Post (`--spot-btn`) |

Once you answer a call it stops waiting on you, so its edge drops back to a hairline. The red never carries meaning alone: a broken claim is also marked ✕, a call's kicker also says why, a locked Approve also says "locked".

Diffs never use the red, and never red and green: an added line is a tint of the ink (`--add`), a removed one is faint and struck through (`--del`), and a changed word on an added line is marked (`--mark`). The one exception is the thin bar beside the lines a call is about (`.diff .hot`).

## Surfaces

| Token | Job |
|---|---|
| `--film` | the page, warm off-white |
| `--sheet` | a card: the facts, a call, the files, a list of rows |
| `--sunk` | a quiet panel inside a card: a diff's header, a piece of evidence, a hovered row, rows past the time you have |
| `--well` | the ground of a segmented control, a tab strip, a chip |
| `--hair`, `--hair-2`, `--edge` | a card's edge, a divider inside it, a control's edge |

Corners are soft (`--radius` 10 px for cards, `--radius-s` 6 px for controls). Nothing is rotated. Shadows are kept for what floats over the page: menus, the keys card, the toast.

## Type

Inter for words, JetBrains Mono for code, paths, counts and minutes. Titles are 600 weight with a little negative tracking (28 px for the inbox, 26 px for a pull request); section heads are 15 px 600 with a count after them in `--text-3` ("Files · 4"); labels are 12 px 600 in `--text-3`. Nothing is set in capitals.

## The inbox

A sidebar holds the ways round (Needs you, Waiting on others, Posted, Settings, each with its count), the time you have (15m, 30m, 1h, All) and what fits in it, and a field to review another pull request. The page leads with the count and the minutes ("6 need you, about 30 min"), one line on what is in it, and "Start with the first".

Needs you comes in two cards: **One move left** (Merge, Post, Approve, Mark ready, Update branch: an ink dot and an ink button) and **Needs your judgment** (a red dot and an outlined button). Each row is one line of title, one line of `repo#n · who · why`, what it is like (calls for you in red, the risk or where your own pull request stands), its minutes and its move. Where the time you have runs out, a red cut line says so and the rows after it go quiet.

## A review

Six parts, each shown once. If the agent has nothing for a part, it says so in a line instead of drawing an empty box.

1. **The change.** Title, author, size, about how long, and the branches. The commit it was read at sits in the top strip.
2. **The read.** One card of three facts: what it does, the risk as one word and one reason (high is red), and the agent's read with its why.
3. **Your calls.** Each call: why it is a question (in red while it waits on you), the finding, its lines, what the agent ran (✕ Fails, ✓ Passes, folded), one question, options as radio rows with their effect on the verdict, and the exact comment it will post.
4. **The evidence.** Beside the calls: claims from the description (✓ held, ✕ broke, ? untested), what the agent ran and how it came out, and what changed that the description never mentions.
5. **The files.** Every file once: **Read** with its diff (folded when a call already shows its lines), or **Vouched** with what the agent ran. With no calls, the file worth reading opens above as "Worth a look".
6. **The verdict.** A bar pinned to the foot: Request changes, Comment, Approve (locked while a call is open, and saying so), why, your note, the comments that will post, and Post in red.

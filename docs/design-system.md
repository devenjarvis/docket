# Docket design system: Overprint

Docket is printed like a risograph print: two drums of ink on plain paper, a little off register. One dark ink carries everything, one bright ink is saved for a single job, and the second print never quite lands on the first. The screens themselves stay calm: a review is a plain document you read top to bottom, and the inks do the work of saying what is yours.

## Where it lives

| File | What |
|---|---|
| `internal/web/static/docket.css` | The implementation: tokens, components and utilities. Components reference tokens only. |
| `docs/tokens.json` | The record of every token (each colourway in both modes, type, spacing, lines) with a usage note each, and the contrast pairs. The Design System artifact is built from it. |
| `internal/web/tokens_test.go` | `TestTokensMatchStylesheet` fails when `docket.css` and `tokens.json` disagree, or when a colour is added to the stylesheet without being recorded. `TestContrast` fails when any pair in `tokens.json` drops under its minimum in any colourway or mode. |
| `internal/web/static/styleguide.html` | The living style guide: every token and component, rendered by `docket.css` itself, in every colourway and both modes. Open `/static/styleguide.html` while `mise run demo` runs. |

To change a colour: change it in both mode blocks of its colourway in `docket.css` and in `tokens.json`, then `mise run test`. To add a colourway: add its two blocks and its record, then its id to `INKS` in `settings.js`, the list in `index.html`'s first script, and the style guide's picker; the test checks all three.

## Two drums

| Drum | Token | Means | Used for |
|---|---|---|---|
| **Key** | `--ink`, `--text` | what is in the pull request, and what the agent found | every word and line, frames, headings, code, the primary button, a chosen verdict, an answered ticket |
| **Spot** | `--spot` | **only ever yours** | your actions, a call that waits on you (the pass under it), a chosen option, what locks Approve, a step held for you, the time you have |

The agent prints in the key drum too, but in its own voice: **dashed** rules (`--pencil`) and **italic** text. A finding is told apart from a fact by line and type, not hue. Claims are marked **Proved**, **Contradicted**, **Unproven** or **Unstated**.

The spot drum is a fill, never text: under your action button as an offset print, the pass under a call that waits on you, the offset under the option you chose, the bar beside what locks Approve. Once you answer a call it stops waiting on you, so it drops back to the sheet. Where the spot must carry text or a control's edge (a "Needs you" stamp, `.text-red`) it is `--spot-ink`: the spot overprinted with the key drum until it reads at 4.5:1. The wordmark and the inbox's art are its only decorative prints.

Diffs never use the spot drum, and never red and green: an added line is a tint of the key drum, a removed one is faint and struck through.

Class names that say `red` (`.btn.red`, `.stamp.red`, `.text-red`, `.bar.red`) mean the spot drum. The name is older than colourways.

## Misregistration

Nothing is blurred and nothing has a shadow. What looks like one is the second drum landing off register, by `--off` (4 px): the spot drum under your action, your panel, a chosen option, a red banner and the toast. A title gets a faint second pass of the key drum. Pressing your action button moves it onto its spot print, as if the drums lined up.

## Colourways

Each is two real riso inks, chosen in Settings › Reviews and kept with the mode in the webview's storage (`docket-ink`, `docket-theme`). Both are set on `<html>` as `data-ink` and `data-theme` before first paint.

| Colourway | Drums | Key / spot (light) |
|---|---|---|
| Black and Tomato (default) | Black · Bright Red | `#1e1d1b` / `#ff5a36` |
| Federal and Pink | Federal Blue · Fluorescent Pink | `#2b4b9b` / `#ff5cb8` |
| Hunter and Orange | Hunter Green · Fluorescent Orange | `#2e5b4b` / `#ff7a45` |
| Plum and Sunflower | Plum · Sunflower | `#6e2a4e` / `#ffb511` |
| Teal and Yellow | Teal · Yellow | `#00626a` / `#ffd60a` |
| Blue and Orange | Medium Blue · Orange | `#2546a0` / `#ff6c2f` |

Dark mode is the same two drums on black stock: the key drum turns pale, the spot stays bright.

Every colourway declares the same tokens:

| Token | Job |
|---|---|
| `--film` | the table the pages lie on, with a faint speckle of both drums |
| `--sheet` | a page |
| `--sunk` | wells: code, inputs, a tab strip, a hovered row, rows past the time you have, the agent's call on a review |
| `--ink` | the key drum: linework, headings, frames |
| `--text` / `-2` / `-3` | body, secondary, meta |
| `--hair` | hairlines; never text, never a control's only edge |
| `--pencil` / `--pencil-wash` | the agent's dashed rules and labels, and the fill inside them |
| `--spot` / `--spot-wash` | the spot drum, and a lighter pass of it as a ground |
| `--spot-ink` | the spot drum where it must carry text or an edge |
| `--on-spot`, `--on-ink` | text on a spot fill, on a key-drum fill |
| `--add` / `--add-ink`, `--del` / `--del-ink` | diff fills and their text |

On a spot-wash ground (a call that waits on you, a held step, a red banner, the locks) `--text-3` and `--pencil` fall back to `--text-2`, which reads there in every colourway. `tokens.json` lists every pair that is checked, all at 4.5:1.

## Type

| Face | Job |
|---|---|
| **Big Shoulders Display** (900) | titles, section heads, big numbers, the wordmark. Condensed poster type, always uppercase. |
| **Work Sans** | running text and buttons. Italic is the agent's voice. |
| **Martian Mono** | labels, tabs, stamps, code, paths and numbers. Labels are 11 px uppercase. |

All three are the Latin subsets from Fontsource under the SIL Open Font License, bundled in `internal/web/static/fonts`; the app makes no network request for anything it shows.

## Shape

- Corners are square.
- Lines are printed, so a little heavy: hairline `1px`, `--line` `2px` for controls and frames, `--heavy` `3px` for a sheet, a band's rule and a chosen option.
- Stamps are set a degree or two off straight, alternating, like a rubber stamp.
- A ticket's notches are cut with masks, not drawn: the paper is the shape.
- Spacing sits on an 8 px unit (`--u`).

## Components

Each has a class in `docket.css` and a rendered example in the style guide.

**Frame**
- **Sheet** (`.sheet`): the page.
- **Masthead** (`header.mast`): heads the app's own pages (Inbox, Waiting on others, Posted, Settings). The wordmark, printed over the spot drum; a dateline (today, the reviewer, the agent, when GitHub was last checked, and what the agent is reading now); and the ways round, each with its count. The current one is filled with the key drum.
- **Strip** (`header.pr-top`): heads a review and your own pull request's page, and stays at the top of the window. The wordmark, back to the inbox, the pull request, how many calls are answered, and the ways out (Sign-off, Open on GitHub, Remove from the queue, Your pull request or The self-review).
- **Tabs** (`nav.sheets`): the ways round Settings and your own pull request, on a sunk strip. The current one is filled with the key drum. A review has no tabs: it is one page.

**A review: one page, read top to bottom** (`review.js`)

A pull request someone asked you to review, or your own self-review, is one scrolling document (`article.doc`) on the sheet, in a single column, its sections (`.doc-sec`, headed by `.sec-h`) divided by hairlines. In order: the header (`.doc-head`: the title, `.doc-meta` with the author, the reference, the size, CI when Docket knows it, and Open on GitHub); any banners (`.doc-banners`); the agent's call; what it does (`.doc-summary`); the risk; what the agent checked; your calls; where to look; since your last read, after a push; sign-off (wrap-up on a self-review); and the foot (`.doc-foot`, `.keys-line`). `#/r/<owner>/<repo>/<n>/signoff` and `/d/<id>` open the same page scrolled to sign-off or to one call.
- **The agent's call** (`.doc-sec.call`, `.call-word`, `.call-why`): Approve, Request changes or Needs you, on a sunk ground with a heavy key-drum edge, with one sentence on why. It is a suggestion: the verdict buttons at the foot are where you decide.
- **Risk** (`.risk-line`, `.risk-lv`): the level in poster type (`.h` prints it in `--spot-ink` when high), its stamp, and the sentence it rests on; "Not scored" when the brief gives none. In the inbox it is a stamp beside the pull request.
- **Claims** (`ul.claims`, `details.claim`, `.claim-ev`): one line a claim with its stamp; open one for its evidence and the call it leads to.
- **A call** (`article.dec`): a pass of the spot drum while it waits on you, the sheet once answered. Its number (`.dec-n`), why it is a question at all (`.dec-kick`), the headline (`.dec-hl`), the finding and detail (`.dec-title`, `.dec-detail`), the lines that matter as diffs with a spot bar in the margin, what the agent found (`.evs`, `details.ev`), the question (`.dec-q`) and its options (`.opts`, `button.opt` with its number key `.opt-k` and consequence stamp). The chosen option gets a heavy edge and the spot drum under it; the comment it drafted opens below for editing (`.dec-comment`), and Ask the agent folds away under it (`.dec-ask`).
- **Where to look** (`.fl-group`, `ul.fls`, `li.fl`, `.fl-path`, `.fl-why`): Read this, then Agent vouched for it, each file with its counts and why, linking to its place in GitHub's diff.
- **Sign-off** (`.verdicts`, `button.verdict`): Request changes, Comment and Approve; the suggested one says so, the chosen one is filled with the key drum, and a locked Approve is dashed. What locks it (`.locks`) sits on a spot bar, each line linking to its call. Below, every comment that will post (`ul.outgoing`, `li.out`, with a failing probe as an attachment, `.attach`, that you can leave off), the summary box and Post.
- **Keys** (`.keys-help`, `.keys-card`): every key, by where it works, on a card over the page. `?` opens and closes it.

**Marks**
- **Ticket** (`.tix`, built by `ticket()` in `dom.js`): numbers your decisions in the inbox and on your own pull request's page. A raffle ticket in the spot drum, "No" on a stub, the number past a perforation, a notch in each end. Once the decision is answered its stub is torn off and what is left prints in the key drum (`.done`).
- **Stamp** (`.stamp`): status in a box. Solid: established. Dashed: open. Spot fill (`.contra`): contradicted. Dashed pencil (`.faint`): the agent's label. Spot ink (`.red`): needs you. Key fill (`.solid`): settled.
- **Pencil box** (`.pencil`): anything the agent says or did, dashed.

**Yours** (the spot drum: the next move is yours)
- **A call that waits on you** and **its options**: see a review, above.
- **Your panel** (`.yours`): a pass of the spot drum under a key-drum frame, off register: what comes after a review posts (the way on to the next pull request), or after a self-review is wrapped up.
- **Held step** (`.held`): a step the agent planned on your own pull request and the gate held for you.

**Controls**
- **Button** (`.btn`, `.primary`, `.red`, `.quiet`, `.small`): square, uppercase, outlined. `.primary` fills with the key drum. `.red` is your move: filled with the key drum, the spot drum printed under it off register; pressing it lands it on its print.  A disabled button is dashed and says why next to it.
- **Field** (`.field`, `label.check`): a sunk well with a key-drum line along the bottom.
- **Segmented** (`.seg`): one of a few choices; the pressed one is filled.
- **Colourway choice** (`.inks`, `.ink-choice`): a printed swatch of a colourway's two drums, overprinted where they meet. The swatch carries its own `data-ink` and `data-theme`, so it shows its colours whatever the page's.

**Data**
- **Register** (`table.reg`): every table. `tr.go` is a whole-row link.
- **Inbox** (`.sheet.issue`): a summary beside a list. The summary (`.cover`) says how much there is in words: the count in poster type (`.cover-n`), "things waiting on you tonight" (`.cover-head`), one sentence on the bands (`.cover-dek`), the counts that matter, the time you have, Start, and Read another; behind the count, a halftone disc and a block of the spot drum (`.cover-art`), the cover's one decorative print. The list (`.contents`) holds everything in bands (`.band`), numbered straight through (`.item-no`), each entry (`.item`) led by its title as a link, then why it is here in the agent's voice (`.why`), and on the right your move (`.btn.red`) and Snooze. A confirm opens under an entry (`.item-expand`). Under 980 px the summary sits above the list.
- **Cut line** (`.dim`): the time you said you have, a dashed line to cut along with a spot label. Entries past it (`.item.past`) fade to the secondary inks, and their move loses its spot print.
- **Diff** (`.diff`): the key drum only. A decision's lines carry a spot bar in the margin (`.hot`).
- **Code** (`.diff.code`, built by `diffBlock()` in `code.js`): every diff in the app. Syntax by weight and tone only: keywords at 600, strings and numbers in `--text-2`, comments in `--text-3` (`--text-2` on an added line). A changed word inside an edited line gets a second pass of the key drum (`.wd`); on a removed line only the changed words are struck. Folds (`.gap`) open the lines around a change from the file's text at the commit that was read. The file head (`.file`) folds the file, copies its path and links to it on GitHub; a line number copies `path:line`. **Diff tools** (`.diff-tools`) choose unified or side by side (`.split`, always wrapped, unified under 900 px and on a review's page) and whether long lines wrap (`.wrap`), kept in `docket-diff-layout` and `docket-diff-wrap`.
- **Named numbers** (`.kv`): a two-column list of named counts.

**Feedback**
- **Banner** (`.banner`, `.banner.red`): one sentence about the whole sheet. Dashed for information; a spot pass when you must know before acting.
- **Conversation entry** (`.entry`, `.entry.on-you`): a review, comment or thread; a spot bar when the next move is yours.
- **Keys** (`.kbd`, `.live`): keyboard hints, and the square that blinks while the agent works.
- **Toast** (`.toast`): key-drum fill, spot print under it.

## Utilities

Components draw; utilities only arrange. They sit at the end of `docket.css`, all on the 8 px unit, so screens do not need inline styles: `.row` and `.block` with `.gap-s` (4) `.gap-u` (8) `.gap-m` (12) `.gap-l` (32) `.gap-xl` (40) `.gap-2d`; alignment `.mid` `.base` `.top` `.spread` `.end` `.one-line`; spacing `.mt-s` `.mt` `.mt-l` `.mb` `.mb-l` `.py` `.my`; text `.strong` `.item-title` `.question` `.text-red` `.text-2` `.prewrap` `.nowrap` `.measure`; tables `.fit`; `.list`, `.stack`, `.sticky`, `.plain`, `.well`. Inline `style` is kept for values computed from data (a bar's width, a segment's flex).

## Voice

Docket reads like a careful colleague's notes: the inbox is the inbox, posted reviews are Posted, and a review is one page. A call leads with a headline the agent writes (`headline` in the brief: two to six words, nothing in it the title does not back up).

Plain words, short sentences, no praise. State the finding as a fact, then ask the question. Buttons say what happens ("Request changes", "Spot-check a hunk"). The agent is never given a verdict to deliver, and the interface never implies it has one.

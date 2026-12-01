# Docket design system: Overprint

Docket is printed like a risograph zine: two drums of ink on cheap paper, a little off register. It looks made by hand because it is made the way a zine is: one dark ink that carries everything, one bright ink saved for a single job, and the second print never quite landing on the first.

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
| **Key** | `--ink`, `--text` | what is in the pull request, and what the agent found | every word and line, frames, headings, code, the primary button, the current spread, an answered ticket |
| **Spot** | `--spot` | **only ever yours** | your actions, a decision that waits on you (its ticket, the pass under its headline), Your call, a step held for you, a count of what waits on you, the time you have |

The agent prints in the key drum too, but in its own voice: **dashed** rules (`--pencil`) and **italic** text. A finding is told apart from a fact by line and type, not hue. Claims are checked the way a fact-checker would mark them: **True**, **False**, **Can't tell**, **Not said**.

The spot drum is a fill, never text: under your action button as an offset print, under Your call's coupon, an open decision's ticket, a ticked box, the pass under a headline that waits on you. Once you answer a decision it stops waiting on you, so its ticket and headline drop back to the key drum. Where the spot must carry text or a control's edge (a "Needs you" stamp, `.text-red`, the stamped verdict) it is `--spot-ink`: the spot overprinted with the key drum until it reads at 4.5:1. The wordmark and the art on the inbox's and a review's covers are its only decorative prints.

Diffs never use the spot drum, and never red and green: an added line is a tint of the key drum, a removed one is faint and struck through.

Class names that say `red` (`.btn.red`, `.stamp.red`, `.text-red`, `.bar.red`) mean the spot drum. The name is older than colourways.

## Misregistration

Nothing is blurred and nothing has a shadow. What looks like one is the second drum landing off register, by `--off` (4 px): the spot drum under your action, your panel, Your call's coupon, a red banner, the toast and the headline that waits on you. A title gets a faint second pass of the key drum. Pressing your action button moves it onto its spot print, as if the drums lined up.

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
| `--sunk` | wells: code, inputs, a tab strip, a hovered row, rows past the time you have, the attention receipt |
| `--ink` | the key drum: linework, headings, frames |
| `--text` / `-2` / `-3` | body, secondary, meta |
| `--hair` | hairlines; never text, never a control's only edge |
| `--pencil` / `--pencil-wash` | the agent's dashed rules and labels, and the fill inside them |
| `--spot` / `--spot-wash` | the spot drum, and a lighter pass of it as a ground |
| `--spot-ink` | the spot drum where it must carry text or an edge |
| `--on-spot`, `--on-ink` | text on a spot fill, on a key-drum fill |
| `--add` / `--add-ink`, `--del` / `--del-ink` | diff fills and their text |

On a spot-wash ground (Your call, a held step, a red banner) `--text-3` and `--pencil` fall back to `--text-2`, which reads there in every colourway. `tokens.json` lists every pair that is checked, all at 4.5:1.

## Type

| Face | Job |
|---|---|
| **Big Shoulders Display** (900) | titles, section heads, big numbers, the wordmark. Condensed poster type, always uppercase. |
| **Work Sans** | running text and buttons. Italic is the agent's voice. |
| **Martian Mono** | labels, tabs, stamps, code, paths and numbers. Labels are 11 px uppercase. |

All three are the Latin subsets from Fontsource under the SIL Open Font License, bundled in `internal/web/static/fonts`; the app makes no network request for anything it shows.

## Shape

- Corners are square.
- Lines are printed, so a little heavy: hairline `1px`, `--line` `2px` for controls and frames, `--heavy` `3px` for a sheet, Your call, a band's rule and a chosen option.
- Stamps are set a degree or two off straight, alternating, like a rubber stamp. So are clippings, the receipt and the stamped verdict.
- A ticket's notches, a clipping's tape and the receipt's torn ends are cut with masks, not drawn: the paper is the shape.
- Textures are screens of the key drum: halftone dots for "verified, worth a skim" and a second series, fine ruling for "mechanical".
- Spacing sits on an 8 px unit (`--u`).

## Components

Each has a class in `docket.css` and a rendered example in the style guide.

**Frame**
- **Sheet** (`.sheet`): the page.
- **Masthead** (`header.mast`): heads the app's own pages (the inbox, Waiting on others, Back issues, the rulebook, The numbers, settings). The wordmark, printed over the spot drum; a dateline (today, the reviewer, the agent, when GitHub was last checked, and what the agent is reading now); and the ways round, each with its count. The current one is filled with the key drum. Each way round keeps the zine's name on the page and carries the plain one ("Your inbox", "Reviews you posted") as its tooltip.
- **Byline** (`header.byline`): heads the style guide. The wordmark, then one line of facts. Your own pull request's page used to have one; it now has the issue strip, like a review.
- **Tabs** (`nav.sheets`): the ways round Settings, on a sunk strip. The current one is filled with the key drum. A review has no tabs: it has the flatplan.

**A review: an issue you flip through** (`review.js`)

A pull request someone asked you to review, or your own self-review, is an issue of a zine. It opens on the table two facing pages at a time, in reading order: the cover, Contents, Previously (when the code is new to you), a feature spread per decision, The full text, Letters, and Sign-off (Wrap up on a self-review). The cover is page 1 and every spread after it is two pages, so a decision is always "p. 6". Under 1000 px each spread unfolds into single pages that scroll.
- **Issue strip** (`header.issue-top`): above the booklet, and above your own pull request's sheet (`.sheet.own`). The wordmark, back to today's issue, and the ways out (On GitHub, Remove from the queue, Your pull request or The self-review).
- **Booklet** (`.booklet`): the open issue, framed heavy, with the fold a dashed rule down the middle. A spread is two pages (`.pg.l`, `.pg.r`), or one page across both (`.pg.full`, `.centrefold`) for The full text and Letters. Each has running heads (`.runheads`), a folio on each page (`.folio`) and a dog-ear on each outer corner (`.ear.prev`, `.ear.next`) that turns the page. Moving to another spread turns a blank leaf (`.leaf`) over the fold; the turn after an answer is a short one (`.leaf.quick`), and with reduced motion there is none.
- **Spread head** (`.spread-head`, `.booklet.headed`): a decision's kicker and headline run across the fold, over both pages.
- **Flatplan** (`nav.flatplan`, `.fp`): the sheet index, as the printer's plan of the issue: every spread as a thumbnail, with its name and pages. A decision's spread carries its ticket. The current one is framed heavy, its spot printed under it. On a review it sits small in the **dock** (`.dock`), which stays at the foot of the window on every spread with the keys beside it (`.keys-line`), so where you are and how to move are always in view. `--dock-h` is its height; the toast clears it.
- **Cover** (`.wrap-cover`): the first spread wraps round. The back (`.back-cover`) has the agent's blurb (`.blurb`), the fact-check tally on a pass of the spot drum (`.tally-block`), where the lines go, what else is inside (`.also`) and a colophon with the commit that was read as a barcode (`.barcode`). The spine (`.spine`) runs down the fold. The front (`.front-cover`) has the masthead (`.cv-mast`), the title (`.cv-title`), one cover line per decision (`.cv-line`), Open the issue, and the time it takes as a price burst in the spot drum (`.burst`). Behind it, the cover's art (`.cv-art`).
- **Contents** (`ol.toc`): every spread with dotted leaders to its page number, a decision led by its ticket.
- **Corrections** (`section.corrections`, `.corr`): the fact check. Every claim the pull request makes, in quotes, marked True, False, Can't tell or Not said, the agent's evidence under it in italic. On a decision's spread its own claim leads, on a pass of the spot drum (`.corr.here`).
- **Classifieds** (`.classifieds`, `.ad`): your rules on this change, as small boxed ads.
- **Route** (`ol.route`): Previously's path a change sits on, as a route down the page; a step the change touches is printed heavier (`.changed`), and a step that points at code folds its lines away underneath (`.excerpt`). Its facts are numbered **footnotes** (`ol.footnotes`), each with the lines it rests on.
- **Decision spread**: the kicker (`.kicker`: the ticket, "Decision n of m" and why it is a question at all) and the `headline` in poster type (`.headline`) across the fold, with a pass of the spot drum under it while it waits on you (`.hl`). The left page is the whole case: the finding as a fact (`.statement`), the detail (`.lede-body`), the fact check on this point, the before and after, the lines that matter (always wrapped, so no line runs off the page) and what the agent found, pasted in as **clippings** (`.clip`). The right page is Your call alone, on a rail (`.call-rail`) that stays in view while the case scrolls beside it. On one column the spread stacks in reading order, with a link under the finding that jumps to the call (`.to-call`).
- **Letters** (`.letters`, `.lt`): on Sign-off, the comments you are sending, each on ruled lines (`textarea.field.ruled`), headed by what it is about. The Letters spread is the pull request's conversation.
- **Postcard** (`.postcard`): Sign-off's review as a card. Your summary on ruled lines on the left (`.pc-msg`); the address and a postage stamp on the right (`.pc-addr`, `.pstamp`), dashed while Approve is locked and printed in the spot drum once the card can go (`.paid`). Once posted, the verdict is stamped across it (`.vstamp`), in `--spot-ink`; it thumps down once, when it has just posted. A comment's failing probe is an attachment under its words (`.attach`), not markup in the box: it goes with the comment unless you untick it.
- **Receipt** (`.receipt`): the attention receipt, as a till slip with torn ends.
- **Back cover** (`.back-page`, `.closed-stamp`): the inbox with nothing in it. The issue is stamped closed, with what the last day came to.
- **Keys** (`.keys-help`, `.keys-card`): every key, by where it works, on a card over the page. `?` opens and closes it.

**Marks**
- **Ticket** (`.tix`, built by `ticket()` in `dom.js`): numbers your decisions everywhere: the inbox, the cover, the contents, the flatplan, the fact check, letters and sign-off. A raffle ticket in the spot drum, "No" on a stub, the number past a perforation, a notch in each end. Once the decision is answered its stub is torn off and what is left prints in the key drum (`.done`). `.big` heads a decision's spread. `.tix-link` leads a link with one.
- **Stamp** (`.stamp`): status in a box. Solid: established. Dashed: open. Spot fill (`.contra`): contradicted. Dashed pencil (`.faint`): the agent's label. Spot ink (`.red`): needs you. Key fill (`.solid`): settled.
- **Pencil box** (`.pencil`): anything the agent says or did, dashed.

**Yours** (the spot drum: the next move is yours)
- **Your call** (`.coupon`, `.coupon-in`): a decision's question, as a clip-out coupon: a dashed cut line with scissors around a pass of the spot drum under a key-drum frame, the spot printed again off register below it. "Clip and return to" the author. Only your controls go in it: the options, the comment your choice drafted, Ask before you decide, and what your rule raised.
- **Tick box** (`.tick`): an option. A box with its number key, the label and detail, and its consequence stamped on it. Ticked, the box fills with the spot drum and a tick of the key drum; the comment it drafted opens under the options on ruled lines (`.letter`), and the coupon's last button goes on to the next open decision, or to Sign-off.
- **Your panel** (`.yours`): a pass of the spot drum under a key-drum frame, off register: what comes after a review posts (the way on to the next pull request), or after a self-review is wrapped up.
- **Held step** (`.held`): a step the agent planned on your own pull request and the gate held for you.

**Controls**
- **Button** (`.btn`, `.primary`, `.red`, `.quiet`, `.small`): square, uppercase, outlined. `.primary` fills with the key drum. `.red` is your move: filled with the key drum, the spot drum printed under it off register; pressing it lands it on its print. On Sign-off the verdict Docket suggests is the `.red` one. A disabled button is dashed and says why next to it.
- **Field** (`.field`, `label.check`): a sunk well with a key-drum line along the bottom.
- **Segmented** (`.seg`): one of a few choices; the pressed one is filled.
- **Colourway choice** (`.inks`, `.ink-choice`): a printed swatch of a colourway's two drums, overprinted where they meet. The swatch carries its own `data-ink` and `data-theme`, so it shows its colours whatever the page's.

**Data**
- **Attention bar** (`.attn`): where the changed lines go. Spot drum: needs you. Halftone: verified, worth a skim. Fine ruling: mechanical.
- **Register** (`table.reg`): every table. `tr.go` is a whole-row link.
- **Inbox** (`.sheet.issue`): an issue of a zine. The **cover** (`.cover`) says how much there is in words: the count in poster type (`.cover-n`), "things waiting on you tonight" (`.cover-head`), one sentence on the bands (`.cover-dek`), the counts that matter, the time you have, Start, and Read another; behind the count, a halftone disc and a block of the spot drum (`.cover-art`), the cover's one decorative print. The **contents page** (`.contents`) lists everything in bands (`.band`), numbered straight through (`.item-no`), each entry (`.item`) led by its title as a link, then why it is here in the agent's voice (`.why`), and on the right your move (`.btn.red`) and Snooze. A confirm opens under an entry (`.item-expand`). Under 980 px the cover sits above the contents.
- **Cut line** (`.dim`): the time you said you have, a dashed line to cut along with a spot label. Entries past it (`.item.past`) fade to the secondary inks, and their move loses its spot print.
- **Tally** (`.tally`): counts at the head of an inbox, in poster type; `.big.red` prints the spot drum under a count that is yours.
- **Before and after** (`.ba`), **Diff** (`.diff`): the key drum only. A decision's lines carry a spot bar in the margin (`.hot`).
- **Code** (`.diff.code`, built by `diffBlock()` in `code.js`): every diff in the app. Syntax by weight and tone only: keywords at 600, strings and numbers in `--text-2`, comments in `--text-3` (`--text-2` on an added line). A changed word inside an edited line gets a second pass of the key drum (`.wd`); on a removed line only the changed words are struck. Folds (`.gap`) open the lines around a change from the file's text at the commit that was read. The file head (`.file`) folds the file, copies its path and links to it on GitHub; a line number copies `path:line`. **Diff tools** (`.diff-tools`) choose unified or side by side (`.split`, always wrapped, unified under 900 px and on a decision's page) and whether long lines wrap (`.wrap`), kept in `docket-diff-layout` and `docket-diff-wrap`. When the brief's parts leave changed lines out, The full text ends with one more part, **In no part of the brief** (`looseDiffs`): those lines with a little context, open and stamped Unread, each with a dotted pencil bar in the margin (`.loose`). The agent left them out, so they are marked in the agent's line, not the spot drum.
- **Chart** (`.chart`, `.colchart`), **Bars** (`.hbars`), **Named numbers** (`.kv`), **Area map** (`.areas`, `.hm0`–`.hm4`): series differ by screen (solid, halftone, open), never by hue alone; the spot drum only for what was yours.

**Feedback**
- **Banner** (`.banner`, `.banner.red`): one sentence about the whole sheet. Dashed for information; a spot pass when you must know before acting.
- **Conversation entry** (`.entry`, `.entry.on-you`): a review, comment or thread; a spot bar when the next move is yours.
- **Keys** (`.kbd`, `.live`): keyboard hints, and the square that blinks while the agent works.
- **Toast** (`.toast`): key-drum fill, spot print under it.

## Before and after

The base is drawn faint and open, the head solid; both share one scale. Under each side a dimension line gives its total extent, so "5 s became 40 s" is seen before it is read. A stamp says whether the comparison was **measured** or **reasoned, not run**.

## Utilities

Components draw; utilities only arrange. They sit at the end of `docket.css`, all on the 8 px unit, so screens do not need inline styles: `.row` and `.block` with `.gap-s` (4) `.gap-u` (8) `.gap-m` (12) `.gap-l` (32) `.gap-xl` (40) `.gap-2d`; alignment `.mid` `.base` `.top` `.spread` `.end` `.one-line`; spacing `.mt-s` `.mt` `.mt-l` `.mb` `.mb-l` `.py` `.my`; text `.strong` `.item-title` `.question` `.text-red` `.text-2` `.prewrap` `.nowrap` `.measure`; tables `.fit`; `.list`, `.stack`, `.sticky`, `.plain`, `.well`. Inline `style` is kept for values computed from data (a bar's width, a segment's flex).

## Voice

Docket reads like a zine put together for one reader: the inbox is today's issue, posted reviews are back issues, a pull request is an issue of its own you flip through, and a decision leads with a headline the agent writes (`headline` in the brief: two to six words, nothing in it the title does not back up). The parts keep their zine names in the interface: the cover, Contents, Previously, The full text, Letters, a coupon to clip and return, a postcard to send.


Plain words, short sentences, no praise. State the finding as a fact, then ask the question. Buttons say what happens ("Request changes", "Spot-check a hunk"). The agent is never given a verdict to deliver, and the interface never implies it has one.

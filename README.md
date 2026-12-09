# gh-review

[![ci](https://github.com/tristanmatthias/gh-review/actions/workflows/ci.yml/badge.svg)](https://github.com/tristanmatthias/gh-review/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/tristanmatthias/gh-review.svg)](https://pkg.go.dev/github.com/tristanmatthias/gh-review)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/tristanMatthias/gh-review/badge)](https://scorecard.dev/viewer/?uri=github.com/tristanMatthias/gh-review)
[![Go Report Card](https://goreportcard.com/badge/github.com/tristanmatthias/gh-review)](https://goreportcard.com/report/github.com/tristanmatthias/gh-review)

A keyboard- and mouse-driven TUI for GitHub pull request reviews. It uses the
`gh` CLI's login, so there's nothing to configure.

## Install

As a [gh extension](https://cli.github.com/manual/gh_extension):

```sh
gh extension install tristanMatthias/gh-review
gh review
```

Or with Go:

```sh
go install github.com/tristanmatthias/gh-review@latest
```

Or from source:

```sh
go build -o gh-review . && ./gh-review
```

Press `?` on any screen to see its keys.

## Updating

On launch, gh-review checks for a newer release and shows its notes, with
`u` to upgrade in place, `s` to skip that version, or `esc` for later. You can
also run `gh review update`. Downloads are checked against the release's
`checksums.txt` before they replace the running binary. Set `GH_REVIEW_NO_UPDATE_CHECK=1` to turn the
check off.

## Screens

There are two top-level pages, shown as tabs in the header: **📥 Inbox** (`I`)
and **💬 Activity** (`A`). Click a tab or press its key from anywhere.

**Inbox:** every open PR you authored, were asked to review, or are involved in.
It shows state/draft, CI, review decision, unresolved threads, size and age.
Tabs: Mine · Review requested · Involved · Needs attention · All.
Stacked PRs (each one based on the previous one's branch) are grouped under a
foldable stack row. The stack row summarises the whole stack: worst CI,
approvals, total threads and total size. Its name comes from the words all the
branch names share.

**Activity:** a feed of comments, reviews and thread replies across every PR
you're involved in, newest first. Each row shows why it's in front of you:
🙋 you wrote it · 🔔 mentions you · 📨 replies in a thread you're in ·
❌ requested changes on your PR · ✅ approved your PR · 📥 is on your PR.
Something **needs you** when it wants a response, you haven't replied in that
thread (or on that PR) since, and it isn't resolved. Bots never need you. The
Activity tab shows how many items need you. A blue ● marks items that are new
since your last visit (stored in `~/Library/Application Support/gh-review/state.json`,
or your OS's config dir). Filter chips: Needs you · Mentions · Your PRs · Your
threads · By you · All. `⏎` opens the PR scrolled to that comment. The feed
refreshes every 2 minutes.

**Conversation:** a list of the description, comments, reviews and review
threads. Each entry has two columns: emoji (kind 📄 💬 🔍 🧵, then status 🟡
unresolved · ✅ resolved/approved · ❌ changes requested · 💤 outdated) and
content (author · file:line · replies · age, then a two-line preview).
The list is a tree, up to three levels: a review, the line-comment threads
started in that review, and the replies in each thread (author, age, one-line
preview). When a filter hides the review (e.g. Unresolved), its threads stand
on their own. Each reply can be selected; `⏎` on one opens the thread scrolled to
it. Newest activity first, with the description pinned on top. Settled
entries (resolved threads, approved/dismissed reviews, and "commented" reviews
whose threads are all resolved) start collapsed to one line; anything with an
open issue stays expanded. `space` flips one, `z` folds or unfolds
all.
Filter chips: All · Unresolved · Threads · Comments · Reviews. `⏎` opens an
entry in a reader that scrolls line by line and shows the code hunk for
threads.

**Files changed:** a file tree plus a syntax-highlighted diff. Comment on a line
or a range, either right away or queued into a review. Threads show inline under
their line. Mark files **viewed** with `m` or by clicking a file's icon. This is
GitHub's own "Viewed" checkbox, so it syncs with the web. Viewed files get a ✓
and are greyed out. `n/p` skip them, and marking a file moves you on to the next
unviewed one. The diff opens on the first unviewed file. `` ` `` switches the
sidebar between grouped (one header per directory) and a full folder tree,
with single-folder chains merged like `a/b/c/`.

## Keys

Press `?` anywhere for every key on the current screen, grouped by section.
Keys that don't apply right now (e.g. resolve when you're not on a thread) are
dimmed. The footer shows the most useful ones.

| Where | Keys |
|---|---|
| everywhere | `?` all keys for this screen · `j/k` move · `ctrl+d/u` half page · `g/G` top/bottom · `ctrl+c` quit |
| pages | `I` inbox · `A` activity |
| activity | `⏎` open at comment · `r` reply · `x` resolve · `f/F` filter · `b` hide bots · `m` mark all read · `o` browser · `R` refresh |
| inbox | `⏎` open · `space` fold stack · `z` fold/unfold all · `1-5`/`tab` tabs · `/` filter · `o` browser · `r` refresh |
| PR | `tab`/`1`/`2` switch tab · `S` submit review · `o` browser · `R` refresh · `esc` back |
| conversation list | `⏎` read · `space` fold (any level) · `h` fold / go to parent · `l` unfold / go to first child · `z` fold all · `f/F` filter · `r` reply · `x` resolve/reopen · `d` show in diff · `c` comment |
| conversation reader | `j/k` line · `space`/`ctrl+d/u` page · `g/G` · `n/p` next/prev entry · `esc` back to list · `r` `x` `d` `c` as above |
| diff | `c` comment · `v` select range · `r` reply · `x` resolve · `space` fold · `d` discard draft · `m` viewed · `n/p` next unviewed file · `J/K` any file · `{/}` hunk · `h/l` scroll · `t` tree · `` ` `` tree/grouped |
| composer | `ctrl+s` primary action · other actions listed in its footer · `esc` cancel |

Mouse: click tabs, rows, files and diff lines. Double-click opens a PR, comments
on a line, or folds a thread. The scroll wheel works on every pane. Click
`‹ back` to go back.

## Layout (screaming architecture)

```
internal/
  github/                 gateway: gh auth, GraphQL documents derived from structs, domain types
  activity/               the cross-PR feed: rules.go is the reason/attention table, seen.go the read marker
  inbox/                  the PR dashboard: columns (PR cell + stack summary) and tabs are tables; stacks.go groups chains
  pullrequest/            the PR screen shell: header, tab table, review submission
    session/              shared per-PR state + every action as a tea.Cmd
    conversation/         timeline tab
    diff/                 files-changed tab (chroma highlighting, go-gitdiff parsing); tree.go has the sidebar layouts
  ui/                     design system: palette, badge tables, segments, keymaps, zones, composer
  app/                    root: pages, screen stack, chrome, overlay, mouse hit-testing
```

Most behaviour is derived from data:

- **GraphQL queries are Go structs.** `shurcooL-graphql` reflects the selection
  set from field names and tags. **Mutations come from the input type alone.**
  `mutate(AddCommentInput{…})` uses `reflect.StructOf` to build
  `addComment(input: $input)`.
- **Keymaps are tables** (`ui.Keymap[T]`). The same table handles dispatch,
  enablement (`When`), the footer bar and the `?` overlay. Each screen
  registers its keys as `ui.HelpSection`s (`keys.Section(m, "Inbox")`); the PR
  screen adds its tab's sections to its own, and the app adds "Everywhere" and
  "Mouse". A binding with no `Do` only documents keys handled elsewhere.
- **Status enums map to `ui.Badge` tables** (glyph, label, colour). Diff ops,
  file kinds, timeline kinds, inbox columns and tabs are tables too.
- **Mouse uses lipgloss's compositor.** Screens return layer trees with zone
  IDs, and the root hit-tests clicks and wheel events and sends them to the
  active screen in zone-local coordinates.

## Stack

Bubble Tea v2 · Bubbles · Lip Gloss v2 (layers/compositor) · Glamour (markdown) ·
Chroma (syntax) · go-gitdiff (diff parsing) · go-gh (auth + API).

## License

MIT

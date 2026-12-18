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

## Updating

On launch, gh-review checks for a newer release and shows its notes, with
`u` to upgrade in place, `s` to skip that version, or `esc` for later. You can
also run `gh review update`. Downloads are checked against the release's
`checksums.txt` before they replace the running binary. Set `GH_REVIEW_NO_UPDATE_CHECK=1` to turn the
check off.

## Documentation

**[tristanmatthias.github.io/gh-review](https://tristanmatthias.github.io/gh-review/)**:
every screen and feature, with screenshots and animations. Try it without touching real
pull requests: `gh review --demo` runs against a simulated GitHub project.

Press `?` on any screen to see its keys. New to it? `gh review tutorial`, or
`ctrl+t` from anywhere, teaches it in eight short stories, pressing the real
keys on a pretend project.

![Updates](internal/updates/screenshots/updates.svg)

The docs are generated from the code: see [CONTRIBUTING](CONTRIBUTING.md#documentation).

## Layout (screaming architecture)

```
internal/
  github/                 gateway: gh auth, GraphQL documents derived from structs, domain types
  store/                  everything from GitHub, once: pages read it, Write changes it here and there
  inbox/               the todo list across PRs: rules.go is the reason table
  reviews/                  the PR dashboard: columns (PR cell + stack summary) and tabs are tables; stacks.go groups chains
  pullrequest/            the PR screen shell: header, tab table, review submission
    session/              shared per-PR state + every action as a tea.Cmd
    conversation/         timeline tab
    diff/                 files-changed tab (chroma highlighting, go-gitdiff parsing); tree.go has the sidebar layouts
  feedback/               ! from anywhere: kinds and what's sent with them are tables; nothing of yours unless ticked
  ui/                     design system: palette, badge tables, segments, keymaps, zones, composer
    backdrop/             moving backgrounds: a table of scenes, one painter each (see its package doc to add one)
  app/                    root: pages, screen stack, chrome, overlay, mouse hit-testing
```

Most behaviour is derived from data:

- **GraphQL queries are Go structs.** `shurcooL-graphql` reflects the selection
  set from field names and tags. **Mutations come from the input type alone.**
  `mutate(AddCommentInput{…})` uses `reflect.StructOf` to build
  `addComment(input: $input)`.
- **Keymaps are tables** (`ui.Keymap[T]`). The same table handles dispatch,
  enablement (`When`), the footer bar and the `?` overlay. Each screen
  registers its keys as `ui.HelpSection`s (`keys.Section(m, "Reviews")`); the PR
  screen adds its tab's sections to its own, and the app adds "Everywhere" and
  "Mouse". A binding with no `Do` only documents keys handled elsewhere.
- **Status enums map to `ui.Badge` tables** (glyph, label, colour). Diff ops,
  file kinds, timeline kinds, reviews columns and tabs are tables too.
- **Mouse uses lipgloss's compositor.** Screens return layer trees with zone
  IDs, and the root hit-tests clicks and wheel events and sends them to the
  active screen in zone-local coordinates.

## Stack

Bubble Tea v2 · Bubbles · Lip Gloss v2 (layers/compositor) · Goldmark (markdown) ·
Chroma (syntax) · go-gitdiff (diff parsing) · go-gh (auth + API).

## License

MIT

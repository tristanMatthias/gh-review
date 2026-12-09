---
title: Install
order: 1
---
# Install

gh-review needs the [GitHub CLI](https://cli.github.com), logged in with
`gh auth login`.

As a gh extension (recommended):

```sh
gh extension install tristanMatthias/gh-review
gh review
```

With Go:

```sh
go install github.com/tristanmatthias/gh-review@latest
gh-review
```

Prebuilt binaries for Linux, macOS, Windows and FreeBSD are on the
[releases page](https://github.com/tristanMatthias/gh-review/releases), with
a `checksums.txt` to verify them.

## Updating

<!-- shot:update-available -->
![Updates](../internal/app/screenshots/update-available.svg)

<sub>From launch: <kbd>I</kbd></sub>
<!-- /shot -->

On launch, gh-review checks for a newer release and shows its notes: `u`
upgrades in place, `s` skips that version, `esc` asks again next time. From
the shell, run `gh review update`. Downloads are checked against the
release's `checksums.txt` before they replace the running binary.

## Settings

| Environment variable | Effect |
|---|---|
| `GH_REVIEW_NO_UPDATE_CHECK=1` | don't check for updates on launch |
| `GH_REVIEW_STATE_DIR` | where read markers and skipped versions are kept (default: your OS's config directory) |
| `GH_HOST`, `GH_TOKEN` | the GitHub host and token, as for `gh` |

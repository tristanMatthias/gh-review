# Contributing

1. Fork and branch from `main`.
2. Make your change. Add or update tests next to the code (`*_test.go`).
3. Run `make check` (needs [golangci-lint](https://golangci-lint.run/welcome/install/)). This is what CI runs.
4. Open a pull request describing what changed and why.

## Commit messages

Commits and PR titles follow [Conventional Commits](https://www.conventionalcommits.org),
checked by commitlint in CI. Release notes are generated from them, so write
them for users:

- `feat: show CI logs inline` → **Features**
- `fix(diff): keep scroll position on refresh` → **Fixes**
- `perf:`, `refactor:`, `docs:` get their own sections
- `chore:`, `ci:`, `test:`, `build:`, `style:` are left out of the notes
- `feat!:` or a `BREAKING CHANGE:` footer marks a breaking change

### Writing tests

- `internal/github/githubtest` is a fake GitHub: `c, srv := githubtest.New(t)`
  gives a real client answered from fixtures in its `testdata/`, and records
  mutations (`srv.Mutations()`) and can fail searches (`srv.Fail`).
- `internal/ui/uitest` drives a screen: `d := uitest.New(t, screen, w, h)`,
  then `d.Press("j", "enter")`, `d.Type("text")`, `d.Compose("approve", "")`,
  and assert on `d.Contains(...)`, `d.Pushed()`, `d.Toasts()`.

### End-to-end tests

`internal/github/sim` is a simulated GitHub: an `acme` project with PRs in
every state (stacks, failing CI, review requests, threads, bots, mentions)
that responds to comments, reviews, resolves and viewed-marks. It backs
`gh review --demo`, the tests in `internal/e2e`, and the docs.

### Documentation

The docs live in the code. Each feature package has a `README.md`: its
intro is written by hand, and everything below the generated marker comes
from the code, with a screenshot per feature in `screenshots/`. The
[website](https://tristanmatthias.github.io/gh-review/) is built from the
same files, with a page and an animation per feature.

- **The package:** the README's first lines, e.g. in `internal/pullrequest/diff`:

  ```markdown
  <!-- docs: order=2 hero=pr-files -->
  # 📄 Files changed

  The changed files, with a file list on the left…
  ```

- **Every feature** is a key binding with `Help` (or a tab, or a filter),
  and is documented where it's declared. `Doc` explains it and `Icon` is its
  emoji in the menu. `ShotSetup` keys are pressed first to reach a state
  where the key applies; `ShotThen` keys and `ShotType` text show it in use.
  The animation plays every one of those steps.

  ```go
  {Keys: []string{"v"}, Help: "select range", Icon: "📏", Do: …,
  	ShotThen: []string{"j", "j", "c"}, ShotType: "These could be one call.",
  	Doc: "Starts a line range at the cursor…"},
  ```

- **Guides** (`docs/*.md`) are written by hand. `<!-- shot:NAME --><!-- /shot -->`
  embeds a screenshot, and `(@pullrequest/diff)` or
  `(@pullrequest/diff#pr-file-viewed)` links to a package or a feature.

- **What's new:** the first time people are somewhere with a feature they
  haven't seen, a box shows it to them, with a clip of it working. To announce
  one, add it to `Features` in `internal/whatsnew/features.go`:

  ```go
  {
  	ID: "reviewers", In: "v0.13.2", PR: 48, At: "pullrequest", Icon: "👀",
  	Title: "See who has reviewed",
  	Text:  "Everyone's answer is at the top of the pull request.",
  	Clip: Clip{On: "acme/api#412", Show: "pr-header", Steps: []Step{
  		{Key: ui.K.List.Refresh, Say: "refresh"},
  	}},
  },
  ```

  `In` is the release it comes out in and `PR` its pull request: after an
  update, and in the list of releases (`v` on Updates), a release's features
  are shown together, and the rest of its notes on the last page.

  Who it comes up for is worked out. Someone who's been using gh-review sees
  what's newer than they had; someone new sees everything, one thing at a
  time, the oldest first. Without an `At`, it's only shown with its release.

  `At` is the route it comes up on: `updates`, `reviews`, `inbox`,
  `pullrequest`, or one tab of it, like `pullrequest/diff`. `Show` is the ID of
  the layer to film, or `Screen` for all of it. The clip is recorded from the app itself when it's
  needed, so there's no file to keep up to date. `gh review --demo` shows
  every one of them, every time.

`make docs` crawls the app against the simulated GitHub, performs every
feature, and regenerates the READMEs and screenshots. A feature without a
`Doc` or `Icon` fails it, `TestEveryShot` fails if one can't be reached, and
CI fails if the generated files are stale, so commit them with your change.
`make site` builds the website into `_site/`.

Tests that hit the real GitHub API are skipped by default. Run them with
`GH_LIVE=1 go test ./internal/github/` while logged in with `gh auth login`.

## Releasing

Push a `v*` tag (e.g. `git tag v0.2.0 && git push origin v0.2.0`). The release
workflow writes the notes with [git-cliff](https://git-cliff.org) from the commits
since the last tag, builds every platform, and attaches the binaries. Running
copies see the new release on their next launch and offer to update.

The notes start with a GIF of each feature that's `In` the release, recorded from
the app like the clips it shows. Each pull request's `gifs` check has them
attached, to look at beforehand. A feature that says it's in a later release than
the tag stops the release.

Preview the notes locally: `git cliff --unreleased`.

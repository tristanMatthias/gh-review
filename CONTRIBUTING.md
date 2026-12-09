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

Tests that hit the real GitHub API are skipped by default. Run them with
`GH_LIVE=1 go test ./internal/github/` while logged in with `gh auth login`.

## Releasing

Push a `v*` tag (e.g. `git tag v0.2.0 && git push origin v0.2.0`). The release
workflow writes the notes with [git-cliff](https://git-cliff.org) from the commits
since the last tag, builds every platform, and attaches the binaries. Running
copies see the new release on their next launch and offer to update.

Preview the notes locally: `git cliff --unreleased`.

# Contributing

1. Fork and branch from `main`.
2. Make your change. Add or update tests next to the code (`*_test.go`).
3. Run `make check` (needs [golangci-lint](https://golangci-lint.run/welcome/install/)). This is what CI runs.
4. Open a pull request describing what changed and why.

Tests that hit the real GitHub API are skipped by default. Run them with
`GH_LIVE=1 go test ./internal/github/` while logged in with `gh auth login`.

## Releasing

Push a `v*` tag (e.g. `git tag v0.2.0 && git push origin v0.2.0`). The release
workflow builds every platform and attaches the binaries for `gh extension install`.

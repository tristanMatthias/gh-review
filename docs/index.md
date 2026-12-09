---
title: gh-review
order: 0
nav: Overview
---
# gh-review

A keyboard- and mouse-driven terminal UI for reviewing GitHub pull requests.
It uses the `gh` CLI's login, so there's nothing to configure.

<!-- shot:inbox -->
![Mine](../internal/inbox/screenshots/inbox.svg)

<sub>From launch: <kbd>I</kbd> <kbd>1</kbd></sub>
<!-- /shot -->

- **One inbox** for every open PR you wrote, were asked to review, or are
  involved in, with CI, review state, unresolved threads and stacks at a
  glance: [Inbox](../internal/inbox/README.md).
- **One feed** of everything said across those PRs, filtered down to what
  needs a reply from you: [Activity](../internal/activity/README.md).
- **Full reviews** without a browser: threads, replies, resolving,
  line comments, ranges, viewed files and submitting a verdict:
  [Pull requests](../internal/pullrequest/README.md).

## Try it

```sh
gh extension install tristanMatthias/gh-review
gh review --demo
```

`--demo` runs against a simulated GitHub project, so you can try every
feature without touching real pull requests. Drop the flag to use your own.
Then press `?` on any screen to see its keys.

Every screenshot in these docs is taken from that demo by the test suite, so
they always match the current release.

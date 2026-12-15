<!-- docs: order=4 hero=stack -->
# 🧱 Stacks

A stack is pull requests built on each other: each one is based on the
branch of the one below it, down to the trunk. `a` shows the whole stack of
the pull request you're on, or the one selected in a list, and opens any of
it in a key.

It's GitHub's own [stack](https://docs.github.com/pull-requests/get-started/about-stacked-prs)
when the pull request is in one, merged and closed ones too. Otherwise it's
the chain of open pull requests through it, each based on the one before's
branch: the same stacks the [Reviews](@reviews) list folds together. Both
come from one question to GitHub, kept like everything else, and every pull
request in the stack has it from then: moving through a stack asks for
nothing more.

The stack reads top to bottom, as branches stack up and as `git log` reads,
with the trunk under the last one. Each row is the pull request as the
lists show it: its state, CI, review and size, ⚠ if it conflicts, and who
wrote it. Merged and closed ones are faded, and the one you're on is marked
`▸`.

| Key | Does |
|---|---|
| `j` / `k` | move |
| `enter` | open the one selected |
| `1`-`9` | open the one at that place, from the bottom |
| `esc` | close |
| `ctrl+j` / `ctrl+k` | on a pull request, open the one below or above it, on the same tab |

Opening one from a pull request opens it in its place, so `esc` still goes
back to the list you came from.


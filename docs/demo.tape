# The README's demo video: `make demo` (needs https://github.com/charmbracelet/vhs).
# It runs `gh review --demo`, the app against a simulated GitHub, so it looks
# the same every time and needs no account.

Output docs/demo.gif


Set Shell "bash"
Set FontSize 15
Set Width 1500
Set Height 860
Set Padding 16
Set Theme "TokyoNight"
Set TypingSpeed 60ms

# `make demo` builds bin/gh-review first, so nothing is compiled on camera.
Type "gh review --demo" Sleep 400ms
Hide
Ctrl+U
Type "GH_REVIEW_NO_NEWS=1 bin/gh-review --demo" Enter
Wait+Screen /things need you/
Show

# Updates: a card for each thing that needs you, over the sea
Sleep 3s
Right Sleep 500ms Right Sleep 500ms Down Sleep 800ms

# Reviews: your PRs, a stack, then what you're asked to review
Type "P"
Wait+Screen /Needs attention/
Sleep 1.5s
Down Sleep 500ms Down Sleep 500ms
Type "2" Sleep 1.5s
Type "1" Sleep 800ms

# Open the rate-limiting PR: conversation and threads
Up Up Sleep 300ms
Enter Sleep 2s
Type "f" Sleep 1.2s
Down Sleep 400ms

# Reply to the review thread
Type "r"
Wait+Screen /Reply/
Sleep 400ms
Type "Done: falls back to X-Forwarded-For from trusted proxies, with a test." Sleep 800ms
Ctrl+S Sleep 1.5s

# Files changed: tree, syntax-highlighted diff, mark viewed
Type "2" Sleep 1.5s
Type "J" Sleep 1.2s
Down Down Down Down Sleep 400ms
Type "m" Sleep 1s

# Back out, to the inbox: comments and what came of them
Escape Sleep 600ms
Type "I" Sleep 2s
Down Sleep 500ms Down Sleep 800ms

Type "?" Sleep 2s
Escape Sleep 500ms
Ctrl+C

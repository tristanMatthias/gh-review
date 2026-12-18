package whatsnew

import (
	"time"

	"github.com/tristanmatthias/gh-review/internal/github/sim"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Features is everything there is to tell people about, newest first. To
// announce one, add it here: that's all. Who hears of it is worked out: if
// you've been using gh-review, what's newer than you had; if you've just
// started, all of it, the oldest first, as a tour.
var Features = []Feature{
	{
		ID: "tutorial", In: "v0.14.0", PR: 62, At: "updates", Icon: "🎓",
		Title: "Learn it, a few keys at a time",
		Text:  "`ctrl+t` opens eight short stories, one for each thing gh-review is for. A card says what to press, the screen dims around what it's about, and it moves on once you've done it, for real, on a pretend project: nothing goes to GitHub. Stories you finish turn green.",
		Clip: Clip{Show: Screen, Height: 21, Trim: Trim{Top: 1, Bottom: 2},
			Before: []Step{{Key: ui.K.App.Tour}, {Key: ui.K.Nav.Enter}},
			Steps: []Step{
				{Say: "a card says what to press", Hold: look},
				{Key: ui.K.App.Help, Say: "you press it, for real", Hold: look},
				{Key: ui.K.Nav.Cancel, Say: "and it moves on", Hold: look},
				{Key: ui.K.App.Reviews, Say: "a step at a time", Hold: last},
			}},
	},
	{
		ID: "make-stacks", In: "v0.14.0", PR: 61, At: "pullrequest", Icon: "🧩",
		Title: "Make it a GitHub stack",
		Text:  "Open a pull request in a chain of branches GitHub doesn't know is a stack, and gh-review offers to make it one, so everyone sees the stack on github.com. `ctrl+s` makes it, `esc` doesn't, and `n` never asks about those again. `ctrl+s` in the stack (`a`) makes one any time.",
		Clip: Clip{Show: Screen, Height: 21, Trim: Trim{Top: 1, Bottom: 2},
			Before: []Step{
				{World: func(w *sim.World) { w.Stacks = nil }}, // alex's auth pull requests, only chained
				{Key: ui.K.App.GoTo}, {Type: "acme/api#419"},
			},
			Steps: []Step{
				{Key: ui.K.Nav.Enter, Say: "a chain of branches GitHub doesn't know is a stack", Hold: 3200 * time.Millisecond},
				{Key: ui.K.Stack.Make, Say: "make it one", Busy: 900 * time.Millisecond, Hold: look},
				{Key: ui.K.Stack.Show, Say: "a GitHub stack, for everyone", Hold: last},
			}},
	},
	{
		ID: "stacks", In: "v0.14.0", PR: 59, At: "pullrequest", Icon: "🧱",
		Title: "Move through a stack",
		Text:  "`a` shows the whole stack a pull request is in, from the pull request or a list: each one's state, CI and review, merged ones too. `enter` or `1`-`9` opens one, and on a pull request `ctrl+j` and `ctrl+k` go to the one below or above, on the same tab.",
		Clip: screen("acme/api#419", Trim{Top: 1, Bottom: 2}, []Step{{Key: ui.Key{"2"}}}, // its files
			[]Step{
				{Say: "3 of 4 in its stack", Hold: look},
				{Key: ui.K.Stack.Show, Say: "the whole stack", Hold: look},
				{Key: ui.K.Nav.Up, Say: "the one above"},
				{Key: ui.K.Nav.Enter, Say: "open it, on the same tab"},
				{Key: ui.K.Stack.Down, Say: "the one below"},
				{Key: ui.K.Stack.Down, Say: "and below that", Hold: last},
			}),
	},
	{
		ID: "conflicts", In: "v0.14.0", PR: 58, At: "pullrequest/diff", Icon: "⚠️",
		Title: "See the conflicts",
		Text:  "When a pull request conflicts with its branch, `C` on its files shows where: each conflict, the branch's side against yours, worked out from GitHub with no clone. `M` lists them too, and Reviews and your cards mark pull requests that conflict.",
		Clip: screen("acme/infra#88", Trim{Top: 3, Bottom: 2}, []Step{{Key: ui.Key{"2"}}, {Key: ui.K.Diff.NextFile}, {Key: ui.K.Diff.NextFile}}, // to main.tf
			[]Step{
				{Say: "it conflicts with main", Hold: look},
				{Key: ui.K.Diff.Conflicts, Say: "where", Hold: look},
				{Key: ui.K.Diff.NextHunk, Say: "the next conflict"},
				{Key: ui.K.Diff.ConflictBase, Say: "what main did"},
				{Key: ui.K.Diff.ConflictBase, Say: "what this did"},
				{Key: ui.K.Diff.NextFile, Say: "the next file", Hold: last},
			}),
	},
	{
		ID: "feedback", In: "v0.13.3", PR: 56, At: "updates", Icon: "📣",
		Title: "Tell us what you think",
		Text:  "`!` from anywhere files a bug, an idea or a question on gh-review. If someone's asked already, 👍 theirs instead. You see exactly what's sent, nothing of yours goes unless you tick it, and replies show in your updates.",
		Clip: Clip{Show: "feedback", Height: 20, Trim: Trim{Top: 2, Right: 2, Bottom: 2, Left: 2},
			Before: []Step{{Key: ui.K.App.Feedback}},
			Steps: []Step{
				{Say: "a bug, an idea or a question"},
				{Key: ui.K.Nav.Enter, Say: "a bug"},
				{Type: "The diff jumps to the top", Say: "say what's wrong"},
				{Key: ui.K.Nav.Enter, Say: "someone's asked already"},
				{Key: ui.K.Feedback.Upvote, Say: "👍 theirs instead", Busy: 800 * time.Millisecond, Hold: 2200 * time.Millisecond},
			}},
	},
	{
		ID: "more-backdrops", In: "v0.13.3", PR: 55, At: "updates", Icon: "🌾",
		Title: "Five new views",
		Text:  "`w` has a meadow whose fireflies follow your mouse, the Sahara, the Amazon, the rice terraces of Sa Pa, and the Earth as it is right now. Every view moves more smoothly, too.",
		Clip: Clip{Show: "backdrop", Height: 17, Every: 120 * time.Millisecond,
			Before: []Step{
				// from 2am to 5pm, in the light, then down to the campfire
				{World: func(w *sim.World) { w.Now = w.Now.Add(15 * time.Hour) }},
				{Key: ui.K.Updates.Backdrop}, {Key: ui.K.Nav.Down}, {Key: ui.K.Nav.Down}, {Key: ui.K.Nav.Down}, {Key: ui.K.Nav.Down}, {Key: ui.K.Nav.Down}, {Key: ui.K.Nav.Down},
			},
			Steps: []Step{
				{Key: ui.K.Nav.Down, Say: "a meadow", Hold: 1800 * time.Millisecond},
				{Key: ui.K.Nav.Down, Say: "the Sahara", Hold: 1800 * time.Millisecond},
				{Key: ui.K.Nav.Down, Say: "the Amazon", Hold: 1800 * time.Millisecond},
				{Key: ui.K.Nav.Down, Say: "Sa Pa", Hold: 1800 * time.Millisecond},
			}},
	},
	{
		ID: "store", In: "v0.13.3", PR: 54, At: "pullrequest/diff", Icon: "⚡",
		Title: "No more waiting",
		Text:  "A pull request you've had open opens at once, even offline, with the comments you hadn't sent. What you change shows everywhere straight away, and if GitHub says no, only that goes back, and you're told why.",
		Clip: Clip{On: "acme/api#412", Show: "pr-header", Before: []Step{{Key: ui.K.Filter.Next}}, // to the open threads
			Steps: []Step{
				{Say: "two threads open", Hold: 1200 * time.Millisecond},
				{Key: ui.K.Mark.Done, Say: "resolve one: it's done before GitHub answers", Busy: 1500 * time.Millisecond, Hold: 1500 * time.Millisecond},
				{Key: ui.K.Mark.Done, Say: "the other, and GitHub says no: it goes back", Busy: 1500 * time.Millisecond, Hold: 2200 * time.Millisecond,
					World: func(w *sim.World) { w.Refuse = "Resource not accessible by integration" }},
			}},
	},
	{
		ID: "reviewers", In: "v0.13.2", PR: 48, At: "pullrequest", Icon: "👀",
		Title: "See who has reviewed",
		Text:  "Everyone's answer is at the top of the pull request: `✗` wants changes, `✓` approved, `↻` approved before your last push, `◌` still to come.",
		Clip: Clip{On: "acme/api#412", Show: "pr-header", Steps: []Step{
			{Hold: 1600 * time.Millisecond},
			{Say: "Priya approves", World: func(w *sim.World) { w.Review("acme/api#412", "priya", "APPROVED") }},
			{Say: "Devon has a comment", World: func(w *sim.World) { w.Review("acme/api#412", "devon", "COMMENTED") }},
			{Say: "Mira's happy now", World: func(w *sim.World) { w.Review("acme/api#412", "mira", "APPROVED") }, Hold: 2600 * time.Millisecond},
		}},
	},
	{
		ID: "merge-box", In: "v0.13.2", PR: 46, At: "pullrequest", Icon: "🌊",
		Title: "Watch it merge",
		Text:  "`M` merges without leaving the box. If GitHub says no, you get everything it said, and can try again.",
		Clip: Clip{On: "acme/api#418", Show: "composer", Trim: Trim{Top: 5, Right: 2, Bottom: 3, Left: 2},
			Before: []Step{{Key: ui.K.PR.Merge}},
			Steps:  []Step{{Key: ui.K.Write.Send, Say: "merge", Busy: 4 * time.Second, Hold: 1800 * time.Millisecond}}},
	},
	{
		ID: "space-folds", In: "v0.13.2", PR: 47, At: "pullrequest", Icon: "☑️",
		Title: "Space ticks and folds",
		Text:  "`space` ticks a task and opens or closes a section, everywhere. `enter` only ever opens things.",
		Clip: Clip{On: "acme/api#412", Show: "description", Height: 24, Trim: Trim{Top: 5, Right: 2, Bottom: 4, Left: 2},
			Before: []Step{{Key: ui.K.App.Describe}, {Key: ui.K.Nav.NextGroup}, {Key: ui.K.Nav.NextGroup}},
			Steps: []Step{
				{Key: ui.K.Nav.NextGroup, Say: "the next task"},
				{Key: ui.K.List.Fold, Say: "tick it"},
				{Key: ui.K.Nav.NextGroup, Say: "the next section"},
				{Key: ui.K.List.Fold, Say: "open it", Hold: 2200 * time.Millisecond},
			}},
	},
	{
		ID: "backdrops", In: "v0.13.2", PR: 42, At: "updates", Icon: "🏞️",
		Title: "Pick your view",
		Text:  "`w` changes what moves behind your updates: rain, the aurora, a coral reef, a campfire and more. Auto follows the time of day.",
		Clip: Clip{Show: "backdrop", Height: 17, Every: 120 * time.Millisecond,
			Before: []Step{{Key: ui.K.Updates.Backdrop}, {Key: ui.K.Nav.Down}},
			Steps: []Step{
				{Key: ui.K.Nav.Down, Say: "rain", Hold: 1800 * time.Millisecond},
				{Key: ui.K.Nav.Down, Say: "the aurora", Hold: 1800 * time.Millisecond},
				{Key: ui.K.Nav.Down, Say: "a coral reef", Hold: 1800 * time.Millisecond},
			}},
	},
	{
		ID: "by-time", In: "v0.13.1", PR: 37, At: "inbox", Icon: "🕒",
		Title: "Every comment, newest first",
		Text:  "`T` in the inbox switches from a list by pull request to one by time.",
		Clip: on("", []Step{{Key: ui.K.App.Inbox}},
			Step{Say: "by pull request", Hold: look}, Step{Key: ui.K.Inbox.ByTime, Say: "newest first", Hold: last}),
	},
	{
		ID: "whole-file", In: "v0.13.1", PR: 38, At: "pullrequest/diff", Icon: "📄",
		Title: "The whole file",
		Text:  "`f` in a diff shows everything around the changes, not only the lines next to them.",
		Clip: files(0, []Step{{Key: ui.K.Diff.NextFile}, {Key: ui.K.Diff.NextFile}},
			Step{Say: "only the changes", Hold: look}, Step{Key: ui.K.Diff.WholeFile, Say: "the whole file", Hold: look},
			Step{Key: ui.K.Nav.HalfDown, Say: "read on"}, Step{Key: ui.K.Nav.HalfDown, Say: "read on", Hold: last}),
	},
	{
		ID: "all-prs", In: "v0.13.1", PR: 39, At: "reviews", Icon: "🗂️",
		Title: "Merged and closed ones too",
		Text:  "All, the last tab in Reviews, lists your pull requests that are done as well as the open ones.",
		Clip: on("", []Step{{Key: ui.K.App.Reviews}},
			Step{Say: "yours", Hold: look}, Step{Key: ui.Key{"5"}, Say: "all of them", Hold: look},
			Step{Key: ui.K.Nav.Bottom, Say: "to the end", Hold: last}),
	},
	{
		ID: "describe", In: "v0.13.1", PR: 40, At: "pullrequest", Icon: "📰",
		Title: "The description, from anywhere",
		Text:  "`i` opens a pull request's description in front of whatever you're doing, and `i` again puts you back.",
		Clip: whole("acme/api#412", []Step{{Key: ui.Key{"2"}}},
			Step{Say: "in the middle of a diff", Hold: look}, Step{Key: ui.K.App.Describe, Say: "what was this for?", Hold: last},
			Step{Key: ui.K.App.Describe, Say: "and back"}),
	},
	{
		ID: "open-pr", In: "v0.13.1", PR: 41, At: "updates", Icon: "🎫",
		Title: "Open a pull request by its link",
		Text:  "Paste one anywhere and it opens. `O` gives you a field to type in, and takes `owner/repo#12` too.",
		Clip: on("", nil,
			Step{Key: ui.K.App.GoTo, Say: "open something"}, Step{Key: ui.Key{}, Type: "acme/api#415", Say: "type or paste"},
			Step{Key: ui.K.Nav.Enter, Say: "there it is", Hold: last}),
	},
	{
		ID: "open-line", In: "v0.13.1", PR: 43, At: "pullrequest", Icon: "🎯",
		Title: "Land on the exact line",
		Text:  "Links to a comment, a line, a job or a line of its log open right there. Whatever `y` copies, this opens.",
		Clip: whole("", []Step{{Key: ui.K.App.Reviews}},
			Step{Say: "anywhere"},
			Step{Paste: "https://github.com/acme/api/blob/" + sim.SHA("acme/api", 412) + "/internal/server/routes.go#L66", Say: "paste a link to a line", Hold: last},
			Step{Key: ui.K.App.Reviews, Say: "somewhere else"},
			Step{Paste: "https://github.com/acme/api/pull/412/checks", Say: "or to the checks", Hold: last}),
	},
	{
		ID: "zen", In: "v0.13.0", PR: 34, At: "pullrequest/diff", Icon: "🧘",
		Title: "Zen mode",
		Text:  "`Z` on a diff makes reviewing a full-screen game: one file at a time, with your progress in lines.",
		Clip: whole("acme/api#412", []Step{{Key: ui.Key{"2"}}},
			Step{Say: "a diff"}, Step{Key: ui.K.PR.Zen, Say: "zen", Hold: look},
			Step{Key: ui.K.Diff.FileViewed, Say: "file done", Busy: 600 * time.Millisecond, Hold: look}, Step{Key: ui.K.Diff.FileViewed, Say: "and the next", Busy: 600 * time.Millisecond, Hold: last}),
	},
	{
		ID: "markdown", In: "v0.12.0", PR: 33, At: "pullrequest/conversation", Icon: "📝",
		Title: "Markdown you can use",
		Text:  "Tasks tick, sections fold, and suggested changes show as diffs.",
		Clip: below("acme/api#412", []Step{{Key: ui.K.Nav.Down}, {Key: ui.K.Nav.Down}, {Key: ui.K.Nav.Down}},
			Step{Say: "the conversation", Hold: look}, Step{Key: ui.K.Conversation.Read, Say: "a suggested change", Hold: last}),
	},
	{
		ID: "copy-branch", In: "v0.11.0", PR: 32, At: "reviews", Icon: "🌿",
		Title: "Copy the branch name",
		Text:  "`B` on any pull request copies its branch, ready for `git switch`.",
		Clip: whole("", []Step{{Key: ui.K.App.Reviews}},
			Step{Say: "on any pull request"}, Step{Key: ui.K.App.CopyBranch, Say: "copy its branch", Hold: last}),
	},
	{
		ID: "edit", In: "v0.10.0", PR: 31, At: "pullrequest/conversation", Icon: "✏️",
		Title: "Edit what you wrote",
		Text:  "`e` edits your comment, review or description, and `E` the pull request's title.",
		Clip: on("acme/api#412", nil,
			Step{Key: ui.K.PR.Title, Say: "edit the title"}, Step{Type: " 🚦", Say: "say more"},
			Step{Key: ui.K.Write.Send, Say: "save", Hold: last}),
	},
	{
		ID: "rendered", In: "v0.9.0", PR: 30, Icon: "🎨",
		Title: "Descriptions as they're meant to look",
		Text:  "Headings, code, tables and notes are drawn the way GitHub draws them.",
		Clip: Clip{On: "acme/api#412", Show: "description", Height: 24, Trim: Trim{Top: 3, Bottom: 4, Left: 2, Right: 2}, Before: []Step{{Key: ui.K.App.Describe}},
			Steps: []Step{{Say: "tasks and code", Hold: look}, {Key: ui.K.Nav.HalfDown, Say: "notes and sections", Hold: last}}},
	},
	{
		ID: "updates", In: "v0.8.0", PR: 28, At: "updates", Icon: "✨",
		Title: "Start with what needs you",
		Text:  "The first screen is a card for each thing waiting on you: a failed check, a review request, an approval.",
		Clip: Clip{Show: Screen, Height: 23, Trim: Trim{Top: 2, Bottom: 3}, Every: 120 * time.Millisecond,
			Steps: []Step{{Say: "what needs you", Hold: look}, {Key: ui.K.Nav.Down, Say: "the next"},
				{Key: ui.K.Mark.Done, Say: "dismiss it"}, {Key: ui.K.Updates.Undo, Say: "or not", Hold: last}}},
	},
	{
		ID: "checks", In: "v0.7.0", PR: 25, At: "pullrequest/checks", Icon: "🚦",
		Title: "The checks, with their logs",
		Text:  "Every job on a pull request, what failed, and its log, without opening a browser. `ctrl+r` runs it again.",
		Clip: below("acme/api#412", nil,
			Step{Key: ui.Key{"3"}, Say: "the checks", Hold: look}, Step{Key: ui.K.Nav.Enter, Say: "why it failed", Hold: look},
			Step{Key: ui.K.Nav.Down, Say: "line by line"}, Step{Key: ui.K.Nav.Down, Say: "line by line", Hold: last}),
	},
	{
		ID: "scrollbar", In: "v0.7.0", PR: 27, Icon: "📜",
		Title: "Know where you are",
		Text:  "Everything that scrolls has a scrollbar beside it.",
		Clip: files(0, []Step{{Key: ui.K.Diff.NextFile}},
			Step{Say: "the top"}, Step{Key: ui.K.Nav.HalfDown, Say: "down"}, Step{Key: ui.K.Nav.HalfDown, Say: "down"},
			Step{Key: ui.K.Nav.Bottom, Say: "the end", Hold: last}),
	},
	{
		ID: "search", In: "v0.6.0", PR: 23, At: "reviews", Icon: "🔎",
		Title: "Search everywhere",
		Text:  "`/` finds as you type on every screen, and `n` goes to the next match.",
		Clip: on("", []Step{{Key: ui.K.App.Reviews}},
			Step{Say: "your pull requests"}, Step{Key: ui.K.List.Search, Say: "search"}, Step{Type: "auth", Say: "as you type", Hold: last}),
	},
	{
		ID: "todo", In: "v0.5.0", PR: 20, At: "inbox", Icon: "📥",
		Title: "Your inbox is a todo list",
		Text:  "Comments by pull request. `v` marks one 👀 and `x` done, as reactions on GitHub, so it's the same on every machine.",
		Clip: on("", []Step{{Key: ui.K.App.Inbox}},
			Step{Say: "what's been said", Hold: look}, Step{Key: ui.K.Mark.Viewed, Say: "seen it", Hold: look},
			Step{Key: ui.K.Nav.NextGroup, Say: "the next pull request"}, Step{Key: ui.K.Mark.Done, Say: "done", Hold: last}),
	},
	{
		ID: "pick", In: "v0.5.0", PR: 21, At: "inbox", Icon: "🧹",
		Title: "Clear several at once",
		Text:  "`J` and `K` pick more than one comment, and `x` is done with all of them.",
		Clip: on("", []Step{{Key: ui.K.App.Inbox}, {Key: ui.K.Nav.Down}, {Key: ui.K.Nav.Down}, {Key: ui.K.Nav.Down}, {Key: ui.K.Nav.Down}},
			Step{Say: "these are done"}, Step{Key: ui.K.Mark.PickDown, Say: "pick two"}, Step{Key: ui.K.Mark.PickDown, Say: "and a third"},
			Step{Key: ui.K.Mark.Done, Say: "done with all three", Hold: last}),
	},
	{
		ID: "side-by-side", In: "v0.4.0", PR: 17, At: "pullrequest/diff", Icon: "↔️",
		Title: "Diffs side by side",
		Text:  "`s` puts old beside new. Your terminal's colours, and vim's motions: `] c` is the next change.",
		Clip: files(100, []Step{{Key: ui.K.Diff.Tree}, {Key: ui.K.Diff.NextFile}, {Key: ui.K.Diff.NextFile}},
			Step{Say: "one after the other", Hold: look}, Step{Key: ui.K.Diff.Split, Say: "side by side", Hold: look},
			Step{Key: ui.K.Diff.NextChange, Say: "the next change"}, Step{Key: ui.K.Diff.NextChange, Say: "and the next", Hold: last}),
	},
	{
		ID: "draft", In: "v0.4.0", PR: 18, At: "pullrequest", Icon: "🚧",
		Title: "Merge, draft and copy links",
		Text:  "`D` turns a pull request into a draft and back, `M` merges it, and `y` copies a link to whatever you're on.",
		Clip: whole("acme/api#418", nil,
			Step{Say: "ready for review"}, Step{Key: ui.K.PR.Draft, Say: "back to a draft", Hold: look},
			Step{Key: ui.K.PR.Draft, Say: "ready again", Hold: look}, Step{Key: ui.K.App.CopyLink, Say: "copy its link", Hold: last}),
	},
	{
		ID: "hide-viewed", In: "v0.3.0", PR: 13, At: "pullrequest/diff", Icon: "🙈",
		Title: "Hide the files you've seen",
		Text:  "`m` marks a file viewed and `H` hides the ones that are. Your settings are remembered from now on.",
		Clip: files(100, nil,
			Step{Say: "the files"}, Step{Key: ui.K.Diff.FileViewed, Say: "seen", Hold: look},
			Step{Key: ui.K.Diff.HideViewed, Say: "hide it", Hold: last}),
	},
	{
		ID: "dashboard", In: "v0.1.0", At: "reviews", Icon: "👀",
		Title: "Every pull request in one place",
		Text:  "Yours, the ones waiting for your review, and the rest. Stacked ones fold into a row.",
		Clip: on("", []Step{{Key: ui.K.App.Reviews}},
			Step{Say: "yours", Hold: look}, Step{Key: ui.K.Nav.Down, Say: "a stack"}, Step{Key: ui.K.List.Fold, Say: "folds into a row"},
			Step{Key: ui.K.Tabs.Next, Say: "waiting for you", Hold: last}),
	},
	{
		ID: "line-comment", In: "v0.1.0", At: "pullrequest/diff", Icon: "💬",
		Title: "Review without leaving the terminal",
		Text:  "Read the diff, and press `c` on a line to comment on it.",
		Clip: whole("acme/api#415", []Step{{Key: ui.Key{"2"}}},
			Step{Say: "the diff"}, Step{Key: ui.K.Nav.Down, Say: "a line"}, Step{Key: ui.K.Write.Comment, Say: "comment"},
			Step{Type: "Nice!", Say: "say it"}, Step{Key: ui.K.Write.Send, Say: "add it to your review", Hold: last}),
	},
}

const (
	look = 1800 * time.Millisecond // at something with a lot in it
	last = 2600 * time.Millisecond // at how it ends
)

// screen is a clip of the screen at pull request pr, or the first page if
// it's empty: 18 lines of it, once t is off.
func screen(pr string, t Trim, before, steps []Step) Clip {
	return Clip{On: pr, Show: Screen, Height: 18 + t.Top + t.Bottom, Trim: t, Before: before, Steps: steps}
}

// whole is all of a small screen.
func whole(pr string, before []Step, steps ...Step) Clip { return screen(pr, Trim{}, before, steps) }

// on leaves out the tabs over the page and the keys under it.
func on(pr string, before []Step, steps ...Step) Clip {
	return screen(pr, Trim{Top: 1, Bottom: 2}, before, steps)
}

// below is what's under a pull request's header.
func below(pr string, before []Step, steps ...Step) Clip {
	return screen(pr, Trim{Top: 8, Bottom: 2}, before, steps)
}

// files is the files changed, on a terminal w wide if that's not 0, with
// what doesn't fit off the right.
func files(w int, before []Step, steps ...Step) Clip {
	c := below("acme/api#412", append([]Step{{Key: ui.Key{"2"}}}, before...), steps...)
	c.Width = w
	return c
}

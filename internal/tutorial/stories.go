package tutorial

import (
	"strings"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// What a step can wait for.
func on(page string) func(Probe) bool {
	return func(p Probe) bool { return p.Page() == page && p.Depth() == 1 }
}
func at(route string) func(Probe) bool {
	return func(p Probe) bool { r := p.Route(); return r == route || strings.HasPrefix(r, route+"/") }
}
func open(overlay string) func(Probe) bool {
	return func(p Probe) bool { return p.Overlay() == overlay }
}
func closed(p Probe) bool { return p.Overlay() == "" }
func back(p Probe) bool   { return p.Depth() == 1 && p.Overlay() == "" }
func shows(texts ...string) func(Probe) bool {
	return func(p Probe) bool {
		for _, t := range texts {
			if !p.Shows(t) {
				return false
			}
		}
		return true
	}
}
func both(fs ...func(Probe) bool) func(Probe) bool {
	return func(p Probe) bool {
		for _, f := range fs {
			if !f(p) {
				return false
			}
		}
		return true
	}
}

// goTo is the steps to open a pull request by name.
func goTo(ref, title, why string) []Step {
	return []Step{
		{Say: why + " Press `O` to open any pull request by name.", Keys: []ui.Key{ui.K.App.GoTo}, Done: open("ask"), Try: []string{"O"}},
		{Say: "Type `" + ref + "` and press `enter`. You can paste a link from GitHub instead, on any screen.", Keys: []ui.Key{ui.K.Nav.Enter},
			Done: both(at("pullrequest"), shows(title)), Try: append(strings.Split(ref, ""), "enter")},
	}
}

func steps(parts ...[]Step) (out []Step) {
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// Stories is the tour, in the order it's best taken.
var Stories = []Story{
	{
		ID: "around", Icon: "🧭", Title: "Find your way around", Hue: ui.Blue,
		Pitch: "The keys that work everywhere, and how to get anywhere.",
		Then:  "`?` shows the keys wherever you are, `U` `P` `I` go to each page, and `O` or a pasted link opens anything.",
		Steps: steps(
			[]Step{
				{Say: "Every screen has its own keys. Press `?` to see all of them.", Keys: []ui.Key{ui.K.App.Help}, Done: open("help"), Try: []string{"?"}},
				{Say: "Keys you can't use right now are dimmed. Press `esc` to close it.", Keys: []ui.Key{ui.K.Nav.Cancel}, Done: closed, Try: []string{"esc"}},
				{Say: "Each page has a key, shown in the header. Press `P` for Reviews.", Keys: []ui.Key{ui.K.App.Reviews}, Spot: "page", Done: on("Reviews"), Try: []string{"P"}},
			},
			goTo("acme/api#415", "Paginate /v2/orders", "Pull requests open over the page you're on."),
			[]Step{
				{Say: "Press `esc` to go back to where you were.", Keys: []ui.Key{ui.K.App.Back}, Done: back, Try: []string{"esc"}},
			},
		),
	},
	{
		ID: "updates", Icon: "✨", Title: "Catch up on what changed", Hue: ui.Teal,
		Pitch: "A card for each pull request that changed since you last looked.",
		Then:  "Updates is the place to start your day: `enter` opens one, `x` puts it away, and `u` brings it back.",
		Steps: []Step{
			{Say: "Press `U` for Updates: a card for each of your pull requests that changed, with what happened.", Keys: []ui.Key{ui.K.App.Updates}, Spot: "card", Done: on("Updates"), Try: []string{"U"}},
			{Say: "Press `j` and `k` to move between the cards.", Keys: []ui.Key{ui.K.Nav.Down, ui.K.Nav.Up}, Spot: "card", Try: []string{"j"}},
			{Say: "Seen enough of one? Press `x` to dismiss it until something else happens.", Keys: []ui.Key{ui.K.Mark.Done}, Spot: "card", Try: []string{"x"}},
			{Say: "Too quick? Press `u` to bring it back.", Keys: []ui.Key{ui.K.Updates.Undo}, Spot: "card", Try: []string{"u"}},
			{Say: "Press `enter` to open the pull request behind a card.", Keys: []ui.Key{ui.K.Nav.Enter}, Spot: "card", Done: at("pullrequest"), Try: []string{"enter"}},
			{Say: "Press `esc` to go back to your updates.", Keys: []ui.Key{ui.K.App.Back}, Done: on("Updates"), Try: []string{"esc"}},
		},
	},
	{
		ID: "reviews", Icon: "👀", Title: "Pick what to review next", Hue: ui.Magenta,
		Pitch: "Everything waiting on you, in one list, with its CI and reviews.",
		Then:  "Reviews has a tab for each kind of pull request, `/` finds one, and stacks fold together with `space`.",
		Steps: []Step{
			{Say: "Press `P` for Reviews: every pull request you're part of, with its CI and reviews.", Keys: []ui.Key{ui.K.App.Reviews}, Spot: "rows", Done: on("Reviews"), Try: []string{"P"}},
			{Say: "The tabs split them up. Press `2` for the ones you've been asked to review.", Keys: []ui.Key{ui.K.Tabs.Jump}, Spot: "rows", Done: shows("Migrate checkout forms"), Try: []string{"2"}},
			{Say: "Press `/` and type `vite` to find one.", Keys: []ui.Key{ui.K.List.Search}, Spot: "rows", Done: both(shows("update dependency vite"), func(p Probe) bool { return !p.Shows("Migrate checkout forms") }), Try: []string{"/", "v", "i", "t", "e"}},
			{Say: "Press `esc` to see them all again.", Keys: []ui.Key{ui.K.Nav.Cancel}, Spot: "rows", Done: shows("Migrate checkout forms"), Try: []string{"esc"}},
			{Say: "Press `1` for your own. A stack of pull requests is one row: press `j` down to it and `space` to fold it.", Keys: []ui.Key{ui.K.Reviews.FoldStack}, Spot: "rows", Try: []string{"1", "j", "space"}},
			{Say: "Press `j` to move on to a pull request, and `enter` to open it.", Keys: []ui.Key{ui.K.Nav.Open}, Spot: "rows", Done: at("pullrequest"), Try: []string{"j", "enter"}},
			{Say: "Press `esc` to go back.", Keys: []ui.Key{ui.K.App.Back}, Done: back, Try: []string{"esc"}},
		},
	},
	{
		ID: "review", Icon: "📄", Title: "Review a pull request", Hue: ui.Yellow,
		Pitch: "Read the changes, comment on a line, and approve.",
		Then:  "On the files, `J` and `K` go from file to file, `c` comments, `m` marks one viewed, and `S` sends your review.",
		Steps: steps(
			goTo("acme/web#240", "Migrate checkout forms", "Sam has asked you to review a pull request."),
			[]Step{
				{Say: "Press `2` for the files it changes.", Keys: []ui.Key{ui.K.Tabs.Jump}, Done: at("pullrequest/diff"), Try: []string{"2"}},
				{Say: "Press `J` for the next file, and `K` for the one before.", Keys: []ui.Key{ui.K.Diff.NextFile, ui.K.Diff.PrevFile}, Spot: "tree", Try: []string{"J"}},
				{Say: "`j` and `k` move down the lines. Press `c` to comment on the one you're on.", Keys: []ui.Key{ui.K.Write.Comment}, Spot: "diff", Done: open("composer"), Try: []string{"c"}},
				{Say: "Say something, then press `ctrl+s`. It's kept for your review, not sent on its own.", Keys: []ui.Key{ui.K.Write.Send}, Done: closed, Try: []string{"N", "i", "c", "e", "ctrl+s"}},
				{Say: "Press `m` when you're done with a file: it's marked viewed, and you go to the next.", Keys: []ui.Key{ui.K.Diff.FileViewed}, Spot: "tree", Try: []string{"m"}},
				{Say: "Press `S` to send your review, with your comment.", Keys: []ui.Key{ui.K.PR.Submit}, Done: open("composer"), Try: []string{"S"}},
				{Say: "Press `ctrl+y` to approve it.", Keys: []ui.Key{ui.K.PR.Approve}, Done: closed, Try: []string{"ctrl+y"}},
			},
		),
	},
	{
		ID: "inbox", Icon: "📥", Title: "Answer the conversation", Hue: ui.Orange,
		Pitch: "Every comment that wants you, and a reply without leaving.",
		Then:  "The inbox has every comment for you: `r` replies, `x` marks it done, and `enter` opens it where it was said.",
		Steps: []Step{
			{Say: "Press `I` for your inbox: every comment that mentions you, asks you, or is on your pull requests.", Keys: []ui.Key{ui.K.App.Inbox}, Done: on("Inbox"), Try: []string{"I"}},
			{Say: "Press `j` and `k` to move, then `r` to reply to the comment you're on.", Keys: []ui.Key{ui.K.Write.Reply}, Done: open("composer"), Try: []string{"j", "r"}},
			{Say: "Write your reply, then press `ctrl+s` to send it.", Keys: []ui.Key{ui.K.Write.Send}, Done: closed, Try: []string{"O", "n", " ", "i", "t", "ctrl+s"}},
			{Say: "Press `x` to mark a comment done: it goes, until someone says more.", Keys: []ui.Key{ui.K.Mark.Done}, Try: []string{"x"}},
			{Say: "Press `enter` to open a comment in its pull request.", Keys: []ui.Key{ui.K.Nav.Open}, Done: at("pullrequest"), Try: []string{"enter"}},
			{Say: "It opens on the comment. Press `esc` to leave it, and `esc` again to go back to your inbox.", Keys: []ui.Key{ui.K.App.Back}, Done: on("Inbox"), Try: []string{"esc", "esc"}},
		},
	},
	{
		ID: "checks", Icon: "🚦", Title: "Fix failing CI", Hue: ui.Red,
		Pitch: "Find what failed, read its log, and run it again.",
		Then:  "On the checks, `]` goes to what failed, `enter` reads its log, and `ctrl+r` runs it again.",
		Steps: steps(
			goTo("acme/api#412", "Add rate limiting", "Your rate limiting pull request is failing."),
			[]Step{
				{Say: "Press `3` for its checks.", Keys: []ui.Key{ui.K.Tabs.Jump}, Done: at("pullrequest/checks"), Try: []string{"3"}},
				{Say: "It opens on the first thing that failed: `]` and `[` go to the next and the one before. Press `enter` to read its log.", Keys: []ui.Key{ui.K.Nav.Open}, Spot: "check", Done: shows("FAIL"), Try: []string{"enter"}},
				{Say: "Press `ctrl+r` to run what failed again.", Keys: []ui.Key{ui.K.Checks.Rerun}, Spot: "check", Try: []string{"ctrl+r"}},
				{Say: "Press `esc` until you're back where you started: each one steps out of something.", Keys: []ui.Key{ui.K.App.Back}, Done: back, Try: []string{"esc", "esc", "esc"}},
			},
		),
	},
	{
		ID: "stacks", Icon: "🧱", Title: "Work with a stack", Hue: ui.Blue,
		Pitch: "Pull requests built on each other: see them all, and move through them.",
		Then:  "`a` shows a pull request's stack, `ctrl+j` and `ctrl+k` go down and up it, and `M` merges.",
		Steps: steps(
			goTo("acme/api#419", "rotate refresh tokens", "Your auth work is three pull requests, each built on the last."),
			[]Step{
				{Say: "The header says where it is in its stack. Press `a` to see the whole stack.", Keys: []ui.Key{ui.K.Stack.Show}, Done: open("stack"), Try: []string{"a"}},
				{Say: "Press `esc` to close it, then `ctrl+j` for the one below.", Keys: []ui.Key{ui.K.Stack.Down}, Spot: "pr-header", Done: shows("2 of 4 in stack"), Try: []string{"esc", "ctrl+j"}},
				{Say: "Press `ctrl+k` to go back up.", Keys: []ui.Key{ui.K.Stack.Up}, Spot: "pr-header", Done: shows("3 of 4 in stack"), Try: []string{"ctrl+k"}},
				{Say: "Press `M` to merge it: the ones below it would merge too, so they're listed first.", Keys: []ui.Key{ui.K.PR.Merge}, Done: open("composer"), Try: []string{"M"}},
				{Say: "Not today: press `esc`.", Keys: []ui.Key{ui.K.Nav.Cancel}, Done: closed, Try: []string{"esc"}},
			},
		),
	},
	{
		ID: "feedback", Icon: "📣", Title: "Tell us what you think", Hue: ui.Magenta,
		Pitch: "A bug, an idea or a question, from anywhere.",
		Then:  "`!` files a bug, an idea or a question from any screen. We read every one.",
		Steps: []Step{
			{Say: "Found a bug, or had an idea? Press `!` on any screen.", Keys: []ui.Key{ui.K.App.Feedback}, Done: open("feedback"), Try: []string{"!"}},
			{Say: "Pick one and write it, and you see exactly what's sent first. For now, press `esc`: it keeps what you wrote for later.", Keys: []ui.Key{ui.K.Nav.Cancel}, Done: closed, Try: []string{"esc"}},
		},
	},
}

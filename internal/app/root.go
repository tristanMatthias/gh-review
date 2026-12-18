package app

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/gh-review/internal/feedback"
	"github.com/tristanmatthias/gh-review/internal/stack"
	"github.com/tristanmatthias/gh-review/internal/tutorial"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/update"
)

// Root adapts the whole program to ui.Screen, so tests and the screenshot
// tool can drive it with the same harness as a single screen.
type Root struct{ *Model }

func (r Root) Update(msg tea.Msg) tea.Cmd { _, c := r.Model.Update(msg); return c }
func (r Root) SetSize(w, h int)           { r.Model.Update(tea.WindowSizeMsg{Width: w, Height: h}) }
func (r Root) View() *lipgloss.Layer      { return lipgloss.NewLayer(r.Model.View().Content) }
func (r Root) Help() []ui.HelpSection     { return r.helpSections() }
func (r Root) Crumb() string              { return r.top().Crumb() }
func (r Root) Typing() bool {
	return r.top().Typing() || r.composer.Open || r.ask != nil || r.box.Open()
}

// Top is the screen currently shown.
func (r Root) Top() ui.Screen { return r.top() }

// Box is the feedback box.
func (r Root) Box() *feedback.Box { return r.box }

// Depth is how many screens are stacked on the current page.
func (r Root) Depth() int { return len(r.stack) }

// Overlay names the modal open over the screen, if any.
func (r Root) Overlay() string { return r.overlay() }

// Layer is the part of the last frame with an ID: "composer", "pr-header".
func (r Root) Layer(id string) *lipgloss.Layer { return r.comp.GetLayer(id) }

// Pages are the top-level pages, for code that walks the whole app.
func (r Root) Pages() []Page { return r.pages }

// Shots: the app's own overlays, then the current screen's.
func (r Root) Shots() []ui.Shot {
	out := []ui.Shot{
		{Name: "help", Title: "Keyboard shortcuts", Icon: "⌨️", KeyLabel: ui.K.App.Help.Label(), Pkg: "app", Keys: ui.K.App.Help.Press(),
			Doc: "Every key the current screen understands, plus the ones that work everywhere. Keys that don't apply right now (say, *resolve* when no thread is selected) are dimmed. The footer always shows the most useful few."},
		{Name: "help-filter", Title: "Filter shortcuts", Icon: "🔎", KeyLabel: ui.K.List.Search.Label(), Pkg: "app", Keys: append(ui.K.App.Help.Press(), ui.K.List.Search.Press()...), Type: "fold",
			Doc: "In the shortcuts overlay, `/` filters it as you type, by key, description or section. `esc` clears the filter; `esc` again closes the overlay."},
		{Name: "open-in-browser", Title: "Open in browser", Icon: "🌐", KeyLabel: ui.K.App.Open.Label(), Pkg: "app", Keys: ui.K.App.Open.Press(),
			Doc: "Opens whatever is selected on GitHub, on any screen: the same place `y` copies a link to. A pull request, a comment or reply, a thread, a line of the diff, a job, a step or a line of its log."},
		{Name: "copy-link", Title: "Copy link", Icon: "🔗", KeyLabel: ui.K.App.CopyLink.Label(), Pkg: "app", Keys: ui.K.App.CopyLink.Press(),
			Doc: "Copies the link to whatever is selected, on any screen: the pull request in the reviews, the comment in the inbox feed, the comment or thread in a conversation, the thread or line in a diff. Paste it into chat or an issue. It works over ssh too, through the terminal."},
		{Name: "copy-branch", Title: "Copy branch name", Icon: "🌿", KeyLabel: ui.K.App.CopyBranch.Label(), Pkg: "app", Keys: ui.K.App.CopyBranch.Press(),
			Doc: "Copies the branch name of the pull request you're on, ready for `git switch`: the one that's open, on any of its tabs, or the one selected in Updates, Reviews or the inbox, a comment's included."},
		{Name: "description", Title: "Read the description", Icon: "📰", KeyLabel: ui.K.App.Describe.Label(), Pkg: "app", Keys: ui.K.App.Describe.Press(),
			Featured: "Read any pull request's description from wherever you are, without losing your place.",
			Doc:      "Opens the description of the pull request you're on, in front of whatever you're doing: the one that's open, on any of its tabs and in zen mode, or the one selected in Updates, Reviews or the inbox. It's the description as you'd read it in the [conversation](@pullrequest/conversation): `/` finds, `]` and `space` tick tasks and fold sections. `i` again, or `esc`, puts you back where you were."},
		{Name: "stack", Title: "See its stack", Icon: "🧱", KeyLabel: ui.K.Stack.Show.Label(), Pkg: "stack", Keys: ui.K.Stack.Show.Press(), Ready: r.onStacked,
			Featured: "See the whole stack a pull request is in, and jump to any of it.",
			Doc:      "Shows the whole stack of the pull request you're on, or the one selected in Updates, Reviews or the inbox, top to bottom over the trunk. Each row has its state, CI, review, ⚠ conflicts, size and author, with merged and closed ones faded. `j`/`k` and `enter`, or `1`-`9` for the one at that place, open one in place of the pull request on screen; `esc` closes it."},
		{Name: "stack-offer", Title: "Make it a GitHub stack", Icon: "🧩", KeyLabel: ui.K.Stack.Make.Label(), Pkg: "stack", Ready: r.onStacked, Msg: stack.AskMsg{},
			Featured: "Stacked your branches without telling GitHub? Make them a stack everyone sees, in a key.",
			Doc:      "When a pull request you open is in a chain of branches GitHub doesn't know is a [stack](https://docs.github.com/pull-requests/get-started/about-stacked-prs), gh-review offers to make it one, once you have it open: on github.com, people otherwise see those pull requests one by one. It comes up once a run, and only for chains you wrote all of. `ctrl+s` makes the stack, `esc` leaves it for now, and `n` never asks about those pull requests again, unless the chain grows. `ctrl+s` in the stack (`a`) asks any time, for anyone's chain. If the bottom of the chain is a stack already, the rest go on top of it."},
		{Name: "tutorial", Title: "Learn gh-review", Icon: "🎓", KeyLabel: ui.K.App.Tour.Label(), Pkg: "tutorial", Keys: ui.K.App.Tour.Press(),
			Featured: "Learn gh-review in eight short stories, pressing the real keys, on a pretend project.",
			Doc:      "Opens the tutorial: eight short stories, one for each thing gh-review is for, with a card for each step saying what to press. The screen dims around what the step is about, and the card moves on once you've done it. Stories you've finished turn green. It runs on a pretend project, so nothing goes to GitHub: from your own pull requests, `ctrl+t` goes to it, and `q` brings you back. `gh review tutorial` starts it from the shell."},
		{Name: "open-link", Title: "Open a link", Icon: "🎫", KeyLabel: ui.K.App.GoTo.Label(), Pkg: "app", Keys: ui.K.App.GoTo.Press(), Type: "acme/api#412",
			Featured: "Paste any link, anywhere: a pull request, a comment, a line of code or of a failing log. It opens right there.",
			Doc:      "Opens what a link goes to, at the exact spot: a pull request, a comment, thread or review, a file or line of the diff, or a workflow run, job, step or line of its log. Whatever `y` copies, this opens, and so do links copied from GitHub. You don't need the key: paste the link on any screen. `O` gives you a field to type in. It finds the link in the middle of a pasted message, and also takes Graphite's links and `owner/repo#12`. `gh review <link>` starts there."},
		{Name: "feedback", Title: "Feedback", Icon: "📣", KeyLabel: ui.K.App.Feedback.Label(), Pkg: "feedback", Keys: append(ui.K.App.Feedback.Press(), ui.K.Nav.Enter.Press()...), Type: "The diff jumps to the top",
			Featured: "Found a bug, or had an idea? Press ! and tell us, from wherever you are.",
			Doc:      "Files a bug, an idea or a question on gh-review, from any screen: pick which from the cards it opens on, and its form opens. As you write the title it finds issues like yours, to 👍 instead. `ctrl+s` shows exactly what will be posted, and what goes with it: never anything that could name your work, unless you tick it. `esc` keeps it for later. With an error on screen, `!` reports it."},
		{Name: "update-available", Title: "Updates", Icon: "⬆️", Pkg: "app", Msg: updateFoundMsg{demoRelease},
			Doc: "When a new version is released, its notes open on launch: `u` upgrades in place, `s` skips that version, `esc` asks again next time. `gh review update` does the same from the shell."},
	}
	if s, ok := r.top().(ui.Shooter); ok {
		out = append(out, s.Shots()...)
	}
	return out
}

// onStacked is whether the pull request on screen, or selected, is in one of
// the stacks among the loaded ones.
func (r Root) onStacked() bool {
	p, ok := r.top().(ui.OnPR)
	if !ok {
		return false
	}
	pr, ok := p.PR()
	for _, g := range stack.Chains(r.store.PRs.Data) {
		if ok && g.Stack != nil && g.Stack.Index(pr.ID) >= 0 {
			return true
		}
	}
	return false
}

// demoRelease is what the update prompt shows in screenshots.
var demoRelease = update.Release{Tag: "v1.4.0", Notes: `### 🚀 Features

- **inbox:** Snooze a thread until it changes
- **diff:** Word-level highlighting inside changed lines
- Open the PR's checks with ` + "`C`" + `

### 🐛 Fixes

- **reviews:** Stacks with a merged base no longer disappear
- Keep the scroll position when a refresh lands`}

// Tour is the tutorial, if it's running.
func (r Root) Tour() *tutorial.Tour { return r.tour }

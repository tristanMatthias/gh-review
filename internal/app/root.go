package app

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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
func (r Root) Typing() bool               { return r.top().Typing() || r.composer.Open }

// Top is the screen currently shown.
func (r Root) Top() ui.Screen { return r.top() }

// Depth is how many screens are stacked on the current page.
func (r Root) Depth() int { return len(r.stack) }

// Overlay names the modal open over the screen, if any.
func (r Root) Overlay() string {
	switch {
	case r.composer.Open:
		return "composer"
	case r.update.open:
		return "update"
	case r.help:
		return "help"
	}
	return ""
}

// Pages are the top-level pages, for code that walks the whole app.
func (r Root) Pages() []Page { return r.pages }

// Shots: the app's own overlays, then the current screen's.
func (r Root) Shots() []ui.Shot {
	out := []ui.Shot{
		{Name: "help", Doc: "keyboard shortcuts for the current screen", Keys: []string{"?"}},
		{Name: "update-available", Doc: "release notes shown when a new version is out", Msg: updateFoundMsg{demoRelease}},
	}
	if s, ok := r.top().(ui.Shooter); ok {
		out = append(out, s.Shots()...)
	}
	return out
}

// demoRelease is what the update prompt shows in screenshots.
var demoRelease = update.Release{Tag: "v1.4.0", Notes: `### 🚀 Features

- **activity:** Snooze a thread until it changes
- **diff:** Word-level highlighting inside changed lines
- Open the PR's checks with ` + "`C`" + `

### 🐛 Fixes

- **inbox:** Stacks with a merged base no longer disappear
- Keep the scroll position when a refresh lands`}

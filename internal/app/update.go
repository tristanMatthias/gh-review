package app

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/update"
	"github.com/tristanmatthias/gh-review/internal/updates"
	"github.com/tristanmatthias/gh-review/internal/whatsnew"
)

// The update prompt: on launch a background check looks for a newer release;
// if there is one, its notes open in a modal offering to install it.

type (
	updateFoundMsg struct{ rel update.Release }
	updateDoneMsg  struct {
		tag string
		err error
	}
)

type updatePrompt struct {
	shown      string // the release already offered this run: it isn't offered again
	rel        update.Release
	open, busy bool
	scroll     int
}

// updateEvery is how often a running gh-review looks for a new release.
const updateEvery = 5 * time.Minute

type updateTickMsg struct{}

// pollUpdates checks again after updateEvery, and so on while it runs.
func pollUpdates() tea.Cmd {
	return tea.Tick(updateEvery, func(time.Time) tea.Msg { return updateTickMsg{} })
}

// checkUpdate looks for a newer release, at launch and then every few
// minutes. Failures are silent: being offline shouldn't get in the way of
// reviewing.
func checkUpdate() tea.Msg {
	r, ok, err := update.Check()
	if err != nil || !ok {
		return nil
	}
	return updateFoundMsg{r}
}

func (m *Model) updateKey(msg tea.KeyPressMsg) tea.Cmd {
	u := &m.update
	if u.busy {
		return nil
	}
	switch {
	case ui.K.Update.Upgrade.Matches(msg):
		u.busy = true
		rel := u.rel
		return func() tea.Msg { return updateDoneMsg{rel.Tag, update.Apply(rel)} }
	case ui.K.Update.Skip.Matches(msg):
		u.open = false
		if err := update.Skip(u.rel.Tag); err != nil {
			return ui.Fail(err)
		}
		return ui.Toast("Won't mention " + u.rel.Tag + " again")
	case ui.K.Update.Later.Matches(msg):
		u.open = false
	case ui.K.Nav.Down.Matches(msg):
		u.scroll++
	case ui.K.Nav.Up.Matches(msg):
		u.scroll = max(0, u.scroll-1)
	}
	return nil
}

func (m *Model) updateDone(msg updateDoneMsg) tea.Cmd {
	m.update.open, m.update.busy = false, false
	if msg.err != nil {
		return ui.Fail(msg.err)
	}
	// swap in the new version: quit, and main starts it in this terminal
	m.restart = true
	return tea.Sequence(ui.Toast("Updated to "+msg.tag+" — restarting…"), tea.Quit)
}

// updateView renders the modal: header, scrollable release notes, key hints.
func updateView(u *updatePrompt, w, h int) string {
	m := ui.Modal{Edge: ui.Green, Width: 90,
		Title: ui.L(ui.S("⬆  ", ui.FgS(ui.Green)), ui.S("gh-review "+u.rel.Tag+" is available", ui.Title), ui.S("  · you have "+update.Version(), ui.Dim)),
		Keys:  []ui.Hint{{Key: ui.K.Update.Upgrade.Label(), Label: "upgrade & restart"}, {Key: ui.K.Update.Skip.Label(), Label: "skip this version"}, {Key: ui.K.Update.Later.Label(), Label: "later"}}}
	notes := whatsnew.Words(u.rel.Notes)
	if notes == "" {
		notes = "_No release notes._"
	}
	lines := ui.Markdown{Repo: updates.Repo}.Lines(notes, m.Inner(w))
	room := max(3, h-14)
	u.scroll = min(u.scroll, max(0, len(lines)-room))
	if len(lines) > room {
		m.Keys = append(m.Keys, ui.Hint{Key: ui.K.Nav.Down.Label() + "/" + ui.K.Nav.Up.Label(), Label: "scroll"})
	}
	m.Body = lines[u.scroll:min(len(lines), u.scroll+room)]
	if u.busy {
		m.Keys = nil
		m.Body = append(m.Body, "", ui.L(ui.S("Installing "+u.rel.Tag+"…", ui.FgS(ui.Yellow))).Render(m.Inner(w), nil))
	}
	return m.Render(w)
}

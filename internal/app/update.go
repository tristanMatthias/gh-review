package app

import (
	"time"

	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/update"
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

func (m *Model) updateKey(key string) tea.Cmd {
	u := &m.update
	if u.busy {
		return nil
	}
	switch key {
	case "u", "enter":
		u.busy = true
		rel := u.rel
		return func() tea.Msg { return updateDoneMsg{rel.Tag, update.Apply(rel)} }
	case "s":
		u.open = false
		if err := update.Skip(u.rel.Tag); err != nil {
			return ui.Fail(err)
		}
		return ui.Toast("Won't mention " + u.rel.Tag + " again")
	case "esc", "q", "l":
		u.open = false
	case "j", "down":
		u.scroll++
	case "k", "up":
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
	inner := min(w-8, 90)
	notes := strings.TrimSpace(u.rel.Notes)
	if notes == "" {
		notes = "_No release notes._"
	}
	lines := strings.Split(ui.Markdown(notes, inner), "\n")
	room := max(3, h-14)
	u.scroll = min(u.scroll, max(0, len(lines)-room))
	more := len(lines) > room
	lines = lines[u.scroll:min(len(lines), u.scroll+room)]

	head := ui.L(ui.S("⬆  ", ui.FgS(ui.Green)), ui.S("gh-review "+u.rel.Tag+" is available", ui.Title),
		ui.S("  · you have "+update.Version(), ui.Dim))
	key := func(k string) ui.Seg { return ui.S(k, ui.FgS(ui.Blue).Bold(true)) }
	foot := ui.L(key("u"), ui.S(" upgrade & restart  ", ui.Dim), key("s"), ui.S(" skip this version  ", ui.Dim),
		key("esc"), ui.S(" later", ui.Dim))
	if more {
		foot = append(foot, ui.S("  ·  ", ui.FgS(ui.Border)), key("j/k"), ui.S(" scroll", ui.Dim))
	}
	if u.busy {
		foot = ui.L(ui.S("Installing "+u.rel.Tag+"…", ui.FgS(ui.Yellow)))
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.Green).Padding(1, 2).MaxWidth(w)
	return box.Render(head.Render(inner, nil) + "\n\n" + strings.Join(lines, "\n") + "\n\n" + foot.Render(inner, nil))
}

package store

import (
	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Host runs one screen with its store and no app around it, for tests. It
// doesn't Sync: their GitHub gives the same answers whatever's been written.
type Host struct {
	ui.Screen
	Store *Store
}

func (h Host) Update(msg tea.Msg) tea.Cmd {
	if cmd, mine := h.Store.Update(msg); mine {
		return cmd
	}
	return h.Screen.Update(msg)
}

package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// Reload keeps something from GitHub up to date: it's loaded again every so
// often, and as soon as anything changes (WroteMsg), one load at a time.
//
//	m.reload.Start(m.fetch)              // Init, refresh, WroteMsg
//	return m.reload.Done(m.fetch)        // it's loaded
//	case ui.ReloadMsg:                   // the time's come, for whoever's it is
//		if m.reload.Due(msg) { return m.reload.Start(m.fetch) }
type Reload struct {
	Loading bool // set it to start with, to show a skeleton at once
	busy    bool
	again   bool // something changed since this load began
	n       int  // loads so far: only the last one's timer counts
}

// reloadEvery is how often things are loaded again when nothing's changed here.
const reloadEvery = 2 * time.Minute

// ReloadMsg is that a Reload may be due.
type ReloadMsg struct {
	of *Reload
	n  int
}

// WroteMsg is that something has been changed on GitHub from here, whatever
// did it. Marks is whether it was only your 👀 and done marks.
type WroteMsg struct{ Marks bool }

// Start loads, or if that's happening already, loads again after: what's on
// its way may be from before.
func (r *Reload) Start(load tea.Cmd) tea.Cmd {
	if r.busy {
		r.again = true
		return nil
	}
	r.Loading, r.busy = true, true
	r.n++
	return load
}

// Done is for when a load has finished, well or not.
func (r *Reload) Done(load tea.Cmd) tea.Cmd {
	r.Loading, r.busy = false, false
	if r.again {
		r.again = false
		return r.Start(load)
	}
	n := r.n
	return tea.Tick(reloadEvery, func(time.Time) tea.Msg { return ReloadMsg{r, n} })
}

// Due is whether msg is for this one, and nothing's loaded it since.
func (r *Reload) Due(msg ReloadMsg) bool { return msg.of == r && msg.n == r.n }

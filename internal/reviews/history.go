package reviews

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// All reaches back to every pull request you've had a part in, merged and
// closed ones too. They're loaded a page at a time, as you get near the end
// of the list, and only once you look: the other tabs don't need them.

const (
	nearEnd  = 15 // rows from the end of the list when more are loaded, or a screenful
	findWait = 350 * time.Millisecond
)

// history is what's been loaded of it.
type history struct {
	prs     []gh.PullRequest
	words   string // what it was asked for: the filter
	next    string // the next page
	total   int    // how many there are, with no filter
	started bool
	loading bool
	failed  bool
	asked   int // numbers the requests, to drop the answers to old ones
}

type (
	historyMsg struct {
		n     int
		words string
		again bool // a refresh of the first page
		page  gh.History
		err   error
	}
	findMsg struct{ words string } // typing has paused
)

func (m *Model) onAll() bool { return m.tab == len(tabs)-1 }

// fetch loads a page of the history: the first again, or the one after.
func (m *Model) fetch(words, after string) tea.Cmd {
	h := &m.past
	again := after == "" && h.started && !h.failed && h.words == words && len(h.prs) > 0
	h.started, h.loading, h.words = true, true, words
	h.asked++
	n := h.asked
	return func() tea.Msg {
		page, err := m.gh.History(words, after)
		return historyMsg{n, words, again, page, err}
	}
}

// more is the next thing to load for the list as it is, if anything.
func (m *Model) more() tea.Cmd {
	h := &m.past
	switch {
	case !m.onAll():
		return nil
	case !h.started:
		return m.fetch(m.filter.Query(), "")
	case h.words != m.filter.Query():
		if m.filter.Typing() {
			return nil // findMsg asks once you pause
		}
		return m.fetch(m.filter.Query(), "")
	case h.loading || h.next == "" || m.list.Cursor < len(m.rows)-max(nearEnd, m.list.Height()):
		return nil
	}
	return m.fetch(h.words, h.next)
}

// find looks for what's typed on GitHub, beyond what's been loaded, once
// typing pauses.
func (m *Model) find() tea.Cmd {
	if !m.onAll() {
		return nil
	}
	q := m.filter.Query()
	return tea.Tick(findWait, func(time.Time) tea.Msg { return findMsg{q} })
}

func (m *Model) found(msg historyMsg) tea.Cmd {
	h := &m.past
	if msg.n != h.asked {
		return nil
	}
	h.loading, h.failed = false, msg.err != nil
	if msg.err != nil {
		h.next = "" // until the next refresh
		return ui.Fail(msg.err)
	}
	if !msg.again { // else carry on from where it had got to
		h.next = msg.page.Next
	}
	if msg.words == "" {
		h.total = msg.page.Total
	}
	for _, p := range msg.page.PRs {
		if i := slices.IndexFunc(h.prs, func(q gh.PullRequest) bool { return q.ID == p.ID }); i >= 0 {
			h.prs[i] = p
		} else {
			h.prs = append(h.prs, p)
		}
	}
	m.apply()
	return nil
}

// everything is what All picks from: the open ones, and the history.
func (m *Model) everything() []gh.PullRequest {
	out := slices.Clone(m.store.PRs.Data)
	seen := map[string]bool{}
	for _, p := range out {
		seen[p.ID] = true
	}
	for _, p := range m.past.prs {
		if !seen[p.ID] {
			out = append(out, p)
		}
	}
	return out
}

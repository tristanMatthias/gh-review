package app

import (
	tea "charm.land/bubbletea/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest"
	"github.com/tristanmatthias/gh-review/internal/stack"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// showStack opens the stack pr is in, in front of the screen.
func (m *Model) showStack(pr gh.PullRequest) tea.Cmd {
	m.stacked = stack.NewModal(pr)
	m.stacked.SetSize(m.w, m.h)
	load := m.store.PR(pr).Stack.Use()
	m.restack()
	return load
}

// restack shows the stack as the store has it.
func (m *Model) restack() {
	if m.stacked == nil {
		return
	}
	q := m.store.PR(m.stacked.From).Stack
	m.stacked.Show(q.Data, q.Loading(), q.Err)
}

// steps are the keys that open the one above or below the pull request on
// screen in its stack. The app takes them, not the screen, so it's done at
// once: a quick ctrl+k ctrl+k goes up two.
var steps = []struct {
	key ui.Key
	d   int
}{{ui.K.Stack.Down, -1}, {ui.K.Stack.Up, 1}}

// step opens the one above or below in its stack, if msg says to.
func (m *Model) step(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	p, ok := m.top().(*pullrequest.Model)
	if !ok || !p.InStack() {
		return nil, false
	}
	for _, s := range steps {
		if s.key.Matches(msg) {
			pr, ok := p.Step(s.d)
			if !ok {
				return ui.Toast(map[bool]string{true: "it's the top of its stack", false: "it's the bottom of its stack"}[s.d > 0]), true
			}
			return m.openInStack(pr), true
		}
	}
	return nil, false
}

// openInStack opens a pull request from its stack. In place of the one on
// screen, on the same tab, so moving through a stack doesn't pile up
// screens: ‹ back goes back to where you came from. From a list it's
// opened as from the list.
func (m *Model) openInStack(pr gh.PullRequest) tea.Cmd {
	p, ok := m.top().(*pullrequest.Model)
	if !ok {
		return ui.Push(pullrequest.New(m.store, pr))
	}
	if now, _ := p.PR(); now.ID == pr.ID {
		return nil
	}
	p.Leave()
	n := pullrequest.New(m.store, pr).OnTab(p.Tab())
	n.SetSize(m.w, m.bodyH())
	m.stack[len(m.stack)-1] = n
	return n.Init()
}

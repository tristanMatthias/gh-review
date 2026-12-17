package app

import (
	"fmt"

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

// offerStack offers to make the stack of the pull request on screen a
// GitHub stack, once it's known to be only a chain of branches: once a
// run, if you wrote all of it and haven't said never.
func (m *Model) offerStack() {
	p, ok := m.top().(*pullrequest.Model)
	if !ok || !m.calm() {
		return
	}
	pr, _ := p.PR()
	s, ok := m.store.KnownStack(pr)
	if !ok || !s.Unofficial() || m.offered[s.Key] || !s.By(m.store.Me.Data.Login) || stack.Declined(s) {
		return
	}
	m.offerToStack(pr, s)
}

// askToStack offers to make a stack: the one asked about, or the one the
// pull request on screen or selected is in.
func (m *Model) askToStack(msg stack.AskMsg) tea.Cmd {
	pr, s := msg.From, msg.Stack
	if !s.In() {
		p, ok := m.top().(ui.OnPR)
		if !ok {
			return nil
		}
		if pr, ok = p.PR(); !ok {
			return ui.Toast("no pull request selected")
		}
		if s, ok = m.store.KnownStack(pr); !ok {
			for _, g := range stack.Chains(m.store.PRs.Data) {
				if g.Stack != nil && g.Stack.Index(pr.ID) >= 0 {
					s = *g.Stack
				}
			}
		}
	}
	switch {
	case s.Native:
		return ui.Toast("it's a GitHub stack already")
	case !s.Chain():
		return ui.Toast(fmt.Sprintf("#%d isn't in a chain of open pull requests", pr.Number))
	}
	m.offerToStack(pr, s)
	return nil
}

func (m *Model) offerToStack(pr gh.PullRequest, s stack.Stack) {
	if m.offered == nil {
		m.offered = map[string]bool{}
	}
	m.offered[s.Key] = true
	m.offer = stack.NewOffer(pr, s)
	m.offer.SetSize(m.w, m.h)
}

// made is how making a stack went.
func (m *Model) made(msg stack.MadeMsg) tea.Cmd {
	if m.offer == nil || m.offer.Key() != msg.Key {
		if msg.Err != nil {
			return ui.Fail(msg.Err)
		}
		return nil
	}
	if !m.offer.Made(msg.Err) {
		return nil
	}
	s := m.offer.Stack()
	m.offer = nil
	return ui.Toast("✓ " + stack.List(s.Members) + " are a GitHub stack")
}

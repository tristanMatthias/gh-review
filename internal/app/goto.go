package app

import (
	"errors"
	"fmt"

	tea "charm.land/bubbletea/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Opening what a link goes to, a pull request or a place on one: pasted on any screen, typed after O,
// or given on the command line.

// foundMsg is the pull request a link names.
type foundMsg struct {
	ref gh.Ref
	pr  gh.PullRequest
	err error
}

// Open starts the app on a pull request.
func (m *Model) Open(r gh.Ref) { m.start = &r }

func (m *Model) askRef() tea.Cmd {
	return ui.Ask(ui.AskMsg{
		Title: "Open a link", Label: "link", Placeholder: "a pull request, comment, line, job or log; or owner/repo#12", Verb: "open", OnPaste: true,
		Do: func(text string) (tea.Cmd, error) {
			r, ok := gh.ParseRef(text)
			if !ok {
				return nil, errors.New("that isn't a link to a pull request, or to anything on one")
			}
			return m.openRef(r), nil
		},
	})
}

func (m *Model) openRef(r gh.Ref) tea.Cmd {
	return tea.Batch(ui.Toast("opening "+r.String()+"…"), func() tea.Msg {
		pr, err := m.gh.Find(r)
		return foundMsg{r, pr, err}
	})
}

func (m *Model) found(msg foundMsg) tea.Cmd {
	if msg.err != nil {
		return ui.Fail(fmt.Errorf("couldn't open %s: %w", msg.ref, msg.err))
	}
	m.toast = ui.ToastMsg{}
	if p, ok := m.top().(*pullrequest.Model); ok {
		if pr, _ := p.PR(); pr.ID == msg.pr.ID { // it's the one you're on
			if msg.ref.Place == (gh.Place{}) {
				return ui.Toast("that's this one")
			}
			return p.Goto(msg.ref.Place)
		}
	}
	p := pullrequest.New(m.store, msg.pr)
	return tea.Batch(ui.Push(p), p.Goto(msg.ref.Place))
}

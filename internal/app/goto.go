package app

import (
	"errors"
	"fmt"

	tea "charm.land/bubbletea/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Opening a pull request from a link: pasted on any screen, typed after O,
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
		Title: "Open a pull request", Label: "link", Placeholder: "paste its link, or owner/repo#12", Verb: "open", OnPaste: true,
		Do: func(text string) (tea.Cmd, error) {
			r, ok := gh.ParseRef(text)
			if !ok {
				return nil, errors.New("that isn't a link to a pull request")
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
			return ui.Toast("that's this one")
		}
	}
	return ui.Push(pullrequest.New(m.gh, msg.pr))
}

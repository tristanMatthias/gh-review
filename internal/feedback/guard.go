package feedback

import tea "charm.land/bubbletea/v2"

// Guard is m with a crash noted down for next time, in its Update, its View
// or a command they start, before Bubble Tea puts the terminal back as it
// was. private is the names to take out of it (see Catch): it may be asked
// from any goroutine.
func Guard(m tea.Model, private func() []string) tea.Model { return guarded{m, private} }

type guarded struct {
	tea.Model
	private func() []string
}

func (g guarded) Init() tea.Cmd {
	defer Catch(g.private)
	return g.guard(g.Model.Init())
}

func (g guarded) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer Catch(g.private)
	m, cmd := g.Model.Update(msg)
	g.Model = m
	return g, g.guard(cmd)
}

func (g guarded) View() tea.View {
	defer Catch(g.private)
	return g.Model.View()
}

// guard runs cmd, and the commands of a batch it gives, guarded.
func (g guarded) guard(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		defer Catch(g.private)
		msg := cmd()
		if b, ok := msg.(tea.BatchMsg); ok {
			out := make(tea.BatchMsg, len(b))
			for i, c := range b {
				out[i] = g.guard(c)
			}
			return out
		}
		return msg
	}
}

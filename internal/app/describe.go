package app

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// description is a pull request's, being read in front of the screen.
type description struct {
	*ui.Reader
	pr gh.PullRequest
}

type (
	describedMsg struct {
		id, body string
		canEdit  bool
		err      error
	}
	// untickedMsg puts back a task GitHub wouldn't take.
	untickedMsg struct {
		id, body string // as it was
		err      error
	}
)

// describe opens the description of pr, loading it as it is now.
func (m *Model) describe(pr gh.PullRequest) tea.Cmd {
	title := ui.L(ui.PRBadge(pr).Seg(), ui.S(" "+pr.Title, ui.Title))
	by := append(ui.L(ui.S(fmt.Sprintf("%s#%d", pr.Repo, pr.Number), ui.FgS(ui.Teal)), ui.S(" · ", ui.Dim), ui.User(pr.Author), ui.S(" · ", ui.Dim)), ui.Diffstat(pr.Additions, pr.Deletions)...)
	m.desc = &description{ui.NewReader(title, by, ui.Markdown{Repo: pr.RepoURL()}), pr}
	m.desc.SetSize(m.w, m.h)
	return func() tea.Msg {
		body, can, err := m.gh.Description(pr.ID)
		return describedMsg{pr.ID, body, can, err}
	}
}

func (m *Model) described(msg describedMsg) tea.Cmd {
	if m.desc == nil || m.desc.pr.ID != msg.id {
		return nil // closed already
	}
	if msg.err != nil {
		m.desc.Fail(msg.err)
		return nil
	}
	var tick func(ui.MarkdownPart, bool) tea.Cmd
	if msg.canEdit {
		tick = m.tickTask
	}
	m.desc.Show(msg.body, tick)
	return nil
}

// tickTask sets a task of the description on screen, here at once and on
// GitHub in the background.
func (m *Model) tickTask(p ui.MarkdownPart, on bool) tea.Cmd {
	id := m.desc.pr.ID
	was := m.desc.Text()
	body, ok := ui.SetTask(was, p, on)
	if !ok {
		return nil
	}
	m.desc.SetText(body)
	save := m.tasks.Save(id, p, on, m.gh.Body, m.gh.EditDescription)
	return tea.Batch(ui.Emit(ui.DescribedMsg{ID: id, Body: body}), func() tea.Msg {
		if _, err := save(); err != nil {
			return untickedMsg{id, was, err}
		}
		return nil
	})
}

// unticked puts it back here, and on the pull request's screen if it's open.
func (m *Model) unticked(msg untickedMsg) tea.Cmd {
	if m.desc != nil && m.desc.pr.ID == msg.id {
		m.desc.SetText(msg.body)
	}
	return tea.Batch(ui.Emit(ui.DescribedMsg{ID: msg.id, Body: msg.body}), ui.Fail(msg.err))
}

// descriptionClick ticks what's clicked; beside the box, it closes it.
func (m *Model) descriptionClick(msg tea.MouseClickMsg) tea.Cmd {
	if m.comp == nil {
		return nil
	}
	hit := m.comp.Hit(msg.X, msg.Y)
	if hit.ID() != "description" {
		m.desc = nil
		return nil
	}
	return m.desc.Click(msg.Y - hit.Bounds().Min.Y)
}

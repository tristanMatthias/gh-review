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
	pr    gh.PullRequest
	shown bool
}

// describe opens the description of pr, as it is now.
func (m *Model) describe(pr gh.PullRequest) tea.Cmd {
	title := ui.L(ui.PRBadge(pr).Seg(), ui.S(" "+pr.Title, ui.Title))
	by := append(ui.L(ui.S(fmt.Sprintf("%s#%d", pr.Repo, pr.Number), ui.FgS(ui.Teal)), ui.S(" · ", ui.Dim), ui.User(pr.Author), ui.S(" · ", ui.Dim)), ui.Diffstat(pr.Additions, pr.Deletions)...)
	m.desc = &description{ui.NewReader(title, by, ui.Markdown{Repo: pr.RepoURL()}), pr, false}
	m.desc.SetSize(m.w, m.h)
	load := m.store.PR(pr).Detail.Refresh()
	m.described()
	return load
}

// described shows the description as the store has it.
func (m *Model) described() {
	if m.desc == nil {
		return
	}
	q := m.store.PR(m.desc.pr).Detail
	switch {
	case !q.Has && q.Err != nil:
		m.desc.Fail(q.Err)
	case !q.Has:
	case !m.desc.shown:
		m.desc.shown = true
		var tick func(ui.MarkdownPart, bool) tea.Cmd
		if q.Data.CanUpdate {
			tick = m.tickTask
		}
		m.desc.Show(q.Data.Body, tick)
	case m.desc.Text() != q.Data.Body:
		m.desc.SetText(q.Data.Body)
	}
}

// tickTask sets a task of the description on screen.
func (m *Model) tickTask(p ui.MarkdownPart, on bool) tea.Cmd {
	id := m.desc.pr.ID
	cmd := m.store.SetTask(id, id, p, on, m.gh.EditDescription)
	m.described()
	return cmd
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

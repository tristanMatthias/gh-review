package stack

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// OpenMsg asks the app to open a pull request in the stack: in place of the
// one on screen, if a pull request is, so ‹ back still goes to the list.
type OpenMsg struct{ PR gh.PullRequest }

// Modal is a pull request's stack, in front of the screen. Rows go top to
// bottom as the stack does, with the trunk under the last: the way
// branches stack up, and the way git log reads. j/k move, enter opens,
// 1-9 go straight to a position, counted from the bottom as GitHub does.
type Modal struct {
	From    gh.PullRequest // the one it was opened on
	stack   Stack
	loading bool
	err     error
	placed  bool // the cursor has been put on From
	list    ui.List
	done    bool
	w, h    int
}

// NewModal is the stack From is in, once Show has it.
func NewModal(from gh.PullRequest) *Modal { return &Modal{From: from, loading: true} }

// Show is the stack as it is: loading, or why it couldn't be had.
func (m *Modal) Show(s Stack, loading bool, err error) {
	m.stack, m.loading, m.err = s, loading, err
	m.list.Layout(len(s.Members), nil)
	if !m.placed && s.In() {
		m.placed = true
		m.list.Set(m.row(s.Index(m.From.ID)))
	}
	m.size()
}

func (m *Modal) SetSize(w, h int) { m.w, m.h = w, h; m.size() }

func (m *Modal) size() { m.list.Resize(min(len(m.stack.Members), max(1, m.h-12))) }

// row is where member i is shown: the top of the stack first.
func (m *Modal) row(i int) int { return len(m.stack.Members) - 1 - i }

func (m *Modal) at(row int) gh.PullRequest { return m.stack.Members[m.row(row)] }

var keys = append(ui.ListKeys(func(m *Modal) *ui.List { return &m.list }, "pull requests in the stack"), ui.Keymap[*Modal]{
	{Key: ui.K.Nav.Open, Help: "open", When: (*Modal).has, Do: func(m *Modal) tea.Cmd { return m.open(m.at(m.list.Cursor)) }},
	{Key: ui.K.Tabs.Jump, Label: "1-9", Help: "open the one at that place", When: (*Modal).has, DoKey: func(m *Modal, msg tea.KeyPressMsg) tea.Cmd {
		if i := ui.Digit(msg); i < len(m.stack.Members) {
			return m.open(m.stack.Members[i])
		}
		return nil
	}},
	{Key: ui.K.Stack.Make, Help: "make it a GitHub stack", When: func(m *Modal) bool { return m.stack.Chain() }, Do: func(m *Modal) tea.Cmd {
		m.done = true
		return ui.Emit(AskMsg{From: m.From, Stack: m.stack})
	}},
	{Key: ui.K.Stack.Close, Help: "close", Do: func(m *Modal) tea.Cmd { m.done = true; return nil }},
}...)

func (m *Modal) has() bool { return m.stack.In() }

func (m *Modal) open(pr gh.PullRequest) tea.Cmd {
	m.done = true
	return ui.Emit(OpenMsg{pr})
}

// Update takes a key: done is whether the modal closes.
func (m *Modal) Update(msg tea.KeyPressMsg) (cmd tea.Cmd, done bool) {
	cmd, _ = keys.Handle(m, msg)
	return cmd, m.done
}

// table is a row of the stack: the standard cells of a pull request (see
// ui.PRCells), with where it is in the stack before them. Merged and closed
// ones fade, all but their state.
var table = ui.Table[member]{Gap: 1, MinFlex: 30, Columns: []ui.Column[member]{
	{Width: 1, Cell: func(r member) ui.Line {
		if r.here {
			return ui.L(ui.S("▸", ui.FgS(ui.Blue).Bold(true)))
		}
		return nil
	}},
	{Width: 1, Align: lipgloss.Right, Cell: func(r member) ui.Line {
		st := ui.Dim
		if r.here {
			st = ui.FgS(ui.Blue).Bold(true)
		}
		return ui.L(ui.S(fmt.Sprint(r.place), st))
	}},
	{Width: 1, Cell: func(r member) ui.Line { return ui.PRCells.State(r.pr) }},
	{Width: 4, Align: lipgloss.Right, Cell: r(ui.PRCells.Number)},
	{Cell: r(ui.PRCells.Title)},
	{Width: 10, Cell: r(ui.PRCells.Checks)},
	{Width: 10, Shed: 3, Cell: r(ui.PRCells.Decision)},
	{Width: 9, Shed: 2, Cell: r(ui.PRCells.Changes)},
	{Width: 10, Shed: 1, Cell: r(ui.PRCells.Author)},
}}

type member struct {
	pr    gh.PullRequest
	place int // from 1, at the bottom
	here  bool
}

// r is a cell of a member's pull request, faded once it's done with.
func r(cell func(gh.PullRequest) ui.Line) func(member) ui.Line {
	return func(m member) ui.Line {
		if Live(m.pr) {
			return cell(m.pr)
		}
		return cell(m.pr).Faded()
	}
}

func (m *Modal) View() string {
	name := m.stack.Name
	if name == "" {
		name = fmt.Sprintf("#%d", m.From.Number)
	}
	box := ui.Modal{Title: ui.L(ui.S("Stack", ui.Title), ui.S(" · ", ui.Dim), ui.S(name, ui.FgS(ui.Blue).Bold(true))), Edge: ui.Blue, Width: 110}
	inner := box.Inner(m.w)
	switch {
	case m.err != nil && !m.stack.In():
		box.Body = []string{ui.Failed(m.err, inner)}
	case m.loading && !m.stack.In():
		box.Body = []string{ui.Busy("finding its stack").Render(inner, nil)}
	case !m.stack.In():
		box.Body = []string{ui.L(ui.S(fmt.Sprintf("#%d isn't in a stack: no open pull request is based on its branch, and it's based on ", m.From.Number), ui.Soft), ui.S(m.From.BaseRef, ui.FgS(ui.Teal))).Render(inner, nil)}
	default:
		box.Right = m.where()
		ws := table.Widths(m.list.Inner(inner) - 2)
		body := m.list.View(inner, func(i int, sel bool) []string {
			bg, bar := ui.Selected(sel)
			p := m.at(i)
			row := member{pr: p, place: m.row(i) + 1, here: p.ID == m.From.ID}
			if row.here && !sel {
				bg = ui.BgRaised
			}
			return []string{ui.L(bar, ui.Gap(1)).Render(2, bg) + table.Row(ws, row, bg)}
		})
		trunk := ui.L(ui.Gap(4), ui.S("└ ", ui.FgS(ui.Border)), ui.S(m.stack.Base, ui.FgS(ui.Teal)))
		box.Body = []string{body, trunk.Render(inner, nil)}
		box.Keys = []ui.Hint{{Key: "j/k", Label: "move"}, {Key: ui.K.Nav.Enter.Label(), Label: "open"}, {Key: "1-" + fmt.Sprint(min(9, len(m.stack.Members))), Label: "jump"}}
		if m.stack.Chain() {
			box.Keys = append(box.Keys, ui.Hint{Key: ui.K.Stack.Make.Label(), Label: "make it a GitHub stack"})
		}
		box.Keys = append(box.Keys, ui.Hint{Key: "esc", Label: "close"})
	}
	return box.Render(m.w)
}

// where is the title's right end: whose stack it is, and where in it.
func (m *Modal) where() ui.Line {
	kind := "branches"
	if m.stack.Native {
		kind = "GitHub stack"
	}
	l := ui.L(ui.S(kind, ui.Dim))
	if i := m.stack.Index(m.From.ID); i >= 0 {
		l = append(l, ui.S(" · ", ui.Dim), ui.S(fmt.Sprintf("#%d is %d of %d", m.From.Number, i+1, len(m.stack.Members)), ui.Soft))
	}
	return l
}

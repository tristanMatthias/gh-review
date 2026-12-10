package diff

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// The prompt is the line under the diff where searches (/ and ?), commands
// (:) and the file list's filter are typed, as in vim.

func (m *Model) openPrompt(kind string) tea.Cmd {
	m.promptKind = kind
	m.prompt.SetValue("")
	if kind == "filter" {
		m.prompt.SetValue(m.filter)
		m.prompt.CursorEnd()
	}
	return m.prompt.Focus()
}

func (m *Model) closePrompt() {
	m.promptKind = ""
	m.prompt.Blur()
}

func (m *Model) updatePrompt(msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case ui.K.Field.Cancel.Matches(k):
			if m.promptKind == "filter" {
				m.filter = ""
				m.revealFile()
			}
			m.closePrompt()
			return nil
		case ui.K.Field.Accept.Matches(k):
			kind, v := m.promptKind, m.prompt.Value()
			m.closePrompt()
			switch kind {
			case "/", "?":
				if v == "" {
					v = m.search // like vim: search again
				}
				m.search, m.searchBack = v, kind == "?"
				return m.findNext(kind == "/")
			case ":":
				return m.command(v)
			}
			return nil
		case ui.K.Field.Erase.Matches(k):
			if m.prompt.Value() == "" { // like vim: backspace on nothing closes it
				m.closePrompt()
				return nil
			}
		}
	}
	var cmd tea.Cmd
	m.prompt, cmd = m.prompt.Update(msg)
	if (m.promptKind == "/" || m.promptKind == "?") && m.prompt.Value() != "" { // vim's incsearch: go there as you type
		if ms := m.matches(); len(ms) > 0 && !containsInt(ms, m.scroll.Cursor) {
			m.findNext(m.promptKind == "/")
		}
	}
	if m.promptKind == "filter" { // the list narrows as you type
		m.filter = m.prompt.Value()
		if files := m.listed(); len(files) > 0 && !containsInt(files, m.file) {
			m.selectFile(files[0])
		}
		m.tree.Top()
		m.revealFile()
	}
	return cmd
}

func containsInt(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// listed is the files the file list shows, in its order.
func (m *Model) listed() []int {
	var out []int
	for _, e := range m.treeEntries() {
		if e.file >= 0 {
			out = append(out, e.file)
		}
	}
	return out
}

// query is what's highlighted: the search being typed, else the last
// one. Case is ignored unless it has a capital (vim's smartcase).
func (m *Model) query() (q string, fold bool) {
	q = m.search
	if m.promptKind == "/" || m.promptKind == "?" {
		q = m.prompt.Value()
	}
	if strings.ToLower(q) == q {
		return q, true
	}
	return q, false
}

// matches is the rows that contain the query.
func (m *Model) matches() []int {
	q, fold := m.query()
	var out []int
	for i, r := range m.rows {
		t := r.codeText()
		if r.kind == rowBlock {
			t = ansi.Strip(r.text)
		}
		if fold {
			t = strings.ToLower(t)
		}
		if q != "" && strings.Contains(t, q) && r.selectable() {
			out = append(out, i)
		}
	}
	return out
}

// findNext moves to the next match after the cursor (or before it),
// wrapping around the file as vim does.
func (m *Model) findNext(forward bool) tea.Cmd {
	ms := m.matches()
	if len(ms) == 0 {
		return ui.Toast("not found: " + m.search)
	}
	c, pick, wrapped := m.scroll.Cursor, -1, false
	if forward {
		for _, i := range ms {
			if i > c {
				pick = i
				break
			}
		}
		if pick < 0 {
			pick, wrapped = ms[0], true
		}
	} else {
		for j := len(ms) - 1; j >= 0; j-- {
			if ms[j] < c {
				pick = ms[j]
				break
			}
		}
		if pick < 0 {
			pick, wrapped = ms[len(ms)-1], true
		}
	}
	m.moveTo(pick)
	m.keep(pick)
	if wrapped {
		return ui.Toast(map[bool]string{true: "search hit bottom, continuing at top", false: "search hit top, continuing at bottom"}[forward])
	}
	return nil
}

// command runs what was typed after ":".
func (m *Model) command(c string) tea.Cmd {
	c = strings.TrimSpace(c)
	if n, err := strconv.Atoi(c); err == nil {
		return m.gotoLine(n)
	}
	switch c {
	case "set vim":
		m.vim = true
	case "set novim":
		m.vim = false
	case "set split":
		if !m.split {
			return m.toggleSplit()
		}
		return nil
	case "set nosplit", "set unified":
		if m.split {
			return m.toggleSplit()
		}
		return nil
	case "":
		return nil
	default:
		return ui.Toast(fmt.Sprintf("unknown command: %s (try :42, :set vim, :set split)", c))
	}
	vimSetting.Set(m.vim)
	return ui.Toast(map[bool]string{true: "vim mode: counts on (10j, 3]c, 42G)", false: "vim mode off"}[m.vim])
}

// status is the line under the diff when no prompt is open: what's been
// typed towards a key ("10]"), or the search and where it is.
func (m *Model) status() string {
	if p := m.keys.Pending(); p != "" {
		return p
	}
	if m.search != "" && !m.inTree {
		ms := m.matches()
		at := 0
		for j, i := range ms {
			if i == m.scroll.Cursor {
				at = j + 1
			}
		}
		if at > 0 {
			return fmt.Sprintf("/%s  [%d/%d]", m.search, at, len(ms))
		}
		return fmt.Sprintf("/%s  [%d]", m.search, len(ms))
	}
	return ""
}

// statusShown is whether the line under the diff is in use: for the
// prompt, a search, or vim mode's pending keys.
func (m *Model) statusShown() bool {
	return m.promptKind != "" || (m.search != "" && !m.inTree) || m.vim
}

// promptLine is the prompt as it's drawn, or the status.
func (m *Model) promptLine(w int) string {
	var lead string
	switch m.promptKind {
	case "":
		l := ui.L(ui.S(" "+m.status(), ui.Soft))
		if m.vim {
			return ui.Spread(l, ui.L(ui.S("vim ", ui.Dim)), w, nil)
		}
		return l.Render(w, nil)
	case "filter":
		lead = ui.Dim.Render(" files: ")
	default:
		lead = ui.Accent.Render(" " + m.promptKind)
	}
	return ansi.Truncate(lead+m.prompt.View(), w, "")
}

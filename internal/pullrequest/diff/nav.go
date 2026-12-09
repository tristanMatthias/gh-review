package diff

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/bluekeyes/go-gitdiff/gitdiff"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Moving around the diff. Motions follow vim's where there is one.

// step moves to the next selectable row in direction d.
func (m *Model) step(d int) {
	for i := m.scroll.Cursor + d; i >= 0 && i < len(m.rows); i += d {
		if m.rows[i].selectable() {
			m.scroll.Set(i, len(m.rows), m.paneH())
			return
		}
	}
}

func (m *Model) jump(d int) {
	m.scroll.Set(m.scroll.Cursor+d, len(m.rows), m.paneH())
	m.snap(sign(d))
}

// moveTo puts the cursor on row i (or the nearest selectable row after it).
func (m *Model) moveTo(i int) {
	m.scroll.Set(i, len(m.rows), m.paneH())
	m.snap(1)
}

// snap nudges the cursor onto a selectable row.
func (m *Model) snap(d int) {
	if r := m.cur(); r != nil && !r.selectable() {
		before := m.scroll.Cursor
		m.step(d)
		if m.scroll.Cursor == before {
			m.step(-d)
		}
	}
}

// scrollBy scrolls the view without moving the cursor, unless it would
// leave the screen (vim's ctrl+e and ctrl+y).
func (m *Model) scrollBy(d int) {
	h := m.paneH()
	m.scroll.Offset = max(0, min(m.scroll.Offset+d, len(m.rows)-h))
	if c := m.scroll.Cursor; c < m.scroll.Offset || c >= m.scroll.Offset+h {
		m.scroll.Cursor = max(m.scroll.Offset, min(c, m.scroll.Offset+h-1))
		m.snap(sign(d))
	}
}

// place scrolls the cursor's row to the top (0), bottom (1) or middle (2)
// of the screen: vim's zt, zb and zz.
func (m *Model) place(where int) {
	h, c := m.paneH(), m.scroll.Cursor
	m.scroll.Offset = []int{c, c - h + 1, c - h/2}[where]
	m.scroll.Clamp(len(m.rows), h)
}

// blank is a row vim would treat as an empty line: a blank line of code,
// a hunk header, or the gap around a comment card.
func (r row) blank() bool {
	return r.kind == rowHunk || (r.kind == rowCode && strings.TrimSpace(r.codeText()) == "") || (r.kind == rowBlock && r.head)
}

// paragraph moves to the next blank row in direction d, past the one it's
// on: vim's { and }.
func (m *Model) paragraph(d int) {
	i := m.scroll.Cursor
	for i+d >= 0 && i+d < len(m.rows) && m.rows[i+d].blank() {
		i += d
	}
	for i += d; i >= 0 && i < len(m.rows); i += d {
		if m.rows[i].blank() {
			m.scroll.Set(i, len(m.rows), m.paneH())
			m.snap(d)
			return
		}
	}
	m.jump(d << 20) // no more: the end, as vim does
}

// changed is a code row with an added or deleted line.
func (r row) changed() bool {
	switch {
	case r.kind != rowCode:
		return false
	case r.split:
		return r.lop != gitdiff.OpContext || r.rop != gitdiff.OpContext || r.old == 0 || r.new == 0
	}
	return r.op != gitdiff.OpContext
}

// nextChange moves to the start of the next run of changed lines (vim's
// ]c and [c in diff mode).
func (m *Model) nextChange(d int) tea.Cmd {
	starts := func(i int) bool { // the first changed row of its run
		if !m.rows[i].changed() {
			return false
		}
		for j := i - 1; j >= 0; j-- {
			if m.rows[j].kind == rowCode || m.rows[j].kind == rowHunk {
				return !m.rows[j].changed()
			}
		}
		return true
	}
	for i := m.scroll.Cursor + d; i >= 0 && i < len(m.rows); i += d {
		if starts(i) {
			m.moveTo(i)
			m.keep(i)
			return nil
		}
	}
	return ui.Toast(map[int]string{1: "no more changes below", -1: "no more changes above"}[d])
}

// nextHunk moves to the first line of the next hunk (vim's ]] and [[).
func (m *Model) nextHunk(d int) tea.Cmd {
	for i := m.scroll.Cursor + d; i >= 0 && i < len(m.rows); i += d {
		if m.rows[i].kind == rowHunk && (d > 0 || i+1 < m.scroll.Cursor) {
			m.moveTo(i + 1)
			m.scroll.Offset = max(0, i-1) // the header in view, just above
			m.scroll.Clamp(len(m.rows), m.paneH())
			return nil
		}
	}
	return ui.Toast(map[int]string{1: "last hunk in this file", -1: "first hunk in this file"}[d])
}

// keep scrolls row i into view with some context above it.
func (m *Model) keep(i int) {
	h := m.paneH()
	if i < m.scroll.Offset+2 || i >= m.scroll.Offset+h-2 {
		m.scroll.Offset = max(0, i-h/3)
		m.scroll.Clamp(len(m.rows), h)
	}
}

// gotoLine moves to a line of the file: the new version's, or the old
// version's for a deleted line.
func (m *Model) gotoLine(n int) tea.Cmd {
	best, bestD := -1, 1<<30
	for i, r := range m.rows {
		if r.kind != rowCode {
			continue
		}
		for _, side := range []gh.Side{gh.SideRight, gh.SideLeft} {
			if r.at(side, n) {
				m.moveTo(i)
				m.keep(i)
				return nil
			}
		}
		if r.new > 0 && abs(r.new-n) < bestD {
			best, bestD = i, abs(r.new-n)
		}
	}
	if best < 0 {
		return nil
	}
	m.moveTo(best)
	m.keep(best)
	return ui.Toast(fmt.Sprintf("line %d isn't in the diff; nearest shown", n))
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// stepList moves d files along the file list (as filtered), showing each.
func (m *Model) stepList(d int) {
	var files []int
	for _, e := range m.treeEntries() {
		if e.file >= 0 {
			files = append(files, e.file)
		}
	}
	if len(files) == 0 {
		return
	}
	at := slices.Index(files, m.file)
	if at < 0 {
		at = map[bool]int{true: -1, false: len(files)}[d > 0]
	}
	m.selectFile(files[max(0, min(at+d, len(files)-1))])
}

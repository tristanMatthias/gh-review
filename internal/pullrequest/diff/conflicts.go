package diff

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/bluekeyes/go-gitdiff/gitdiff"

	"github.com/tristanmatthias/gh-review/internal/conflicts"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// The conflicts: C turns the Files tab into a list of only the files that
// conflict with the base branch, each conflict a hunk with one side on the
// left and the other on the right. Each is made into a diff of its own, so
// the diff's split view, highlighting and motions show it: ]] is the next
// conflict. b swaps what's compared, to see what each side did to the
// base.

// clash is the Files tab in conflicts mode.
type clash struct {
	on      bool
	view    int              // into clashViews
	unified bool             // one side above the other, not beside it
	landed  bool             // on a file, since going into conflicts mode
	files   []*gitdiff.File  // the conflicts as diffs, for view
	src     []conflicts.File // what each is of
	built   [2]int           // session version and view they were made for
	was     struct {         // where the files were, to go back to
		file           int
		inTree, picked bool
	}
}

// clashView is a way to look at a conflict: one side against another.
type clashView struct {
	Left, Right func(conflicts.Hunk) conflicts.Side
	Names       func(conflicts.Report) (string, string)
	Context     bool // the lines around it are the same on both sides
}

var (
	base   = func(h conflicts.Hunk) conflicts.Side { return h.Base }
	ours   = func(h conflicts.Hunk) conflicts.Side { return h.Ours }
	theirs = func(h conflicts.Hunk) conflicts.Side { return h.Theirs }
)

// clashViews are what b cycles through: the two branches, then what each
// did to the merge base.
var clashViews = []clashView{
	{ours, theirs, func(r conflicts.Report) (string, string) { return r.Ours, r.Theirs }, true},
	{base, ours, func(r conflicts.Report) (string, string) { return "base", r.Ours }, false},
	{base, theirs, func(r conflicts.Report) (string, string) { return "base", r.Theirs }, false},
}

// files is the files the tab is showing: the changed ones, or the ones
// that conflict.
func (m *Model) files() []*gitdiff.File {
	if !m.clash.on {
		return m.s.Files
	}
	m.clashFiles()
	return m.clash.files
}

// conflicting is whether there's anything to show in conflicts mode.
func (m *Model) conflicting() bool { return m.s.Conflicting() }

// toggleConflicts goes into conflicts mode, or back to the files.
func (m *Model) toggleConflicts() tea.Cmd {
	m.ShowConflicts(!m.clash.on)
	if m.clash.on {
		return ui.Toast(ui.K.Diff.Conflicts.Label() + " or " + ui.K.Nav.Cancel.Label() + " to go back")
	}
	return nil
}

// ShowConflicts goes into conflicts mode, or out of it, back to the file
// it was on.
func (m *Model) ShowConflicts(on bool) {
	if on == m.clash.on {
		return
	}
	if on {
		m.SetZen(false)
		m.clash.was.file, m.clash.was.inTree, m.clash.was.picked = m.file, m.inTree, m.picked
		m.file, m.inTree, m.picked = 0, false, true
	} else {
		m.file, m.inTree, m.picked = m.clash.was.file, m.clash.was.inTree, m.clash.was.picked
	}
	m.clash.on, m.clash.landed, m.clash.built = on, false, [2]int{-1} // made again, to land on a file
	m.scroll, m.visual, m.xoff, m.built = ui.List{}, -1, 0, [9]int{-1}
	m.ensure()
	m.snap(1)
	m.revealFile()
}

// Conflicts is whether the tab is in conflicts mode.
func (m *Model) Conflicts() bool { return m.clash.on }

func (m *Model) cycleClashView() tea.Cmd {
	m.clash.view = (m.clash.view + 1) % len(clashViews)
	left, right := clashViews[m.clash.view].Names(*m.s.Conflicts)
	return ui.Toast(left + " │ " + right)
}

// clashFiles makes the conflicts into diffs, if they've changed.
func (m *Model) clashFiles() {
	key := [2]int{m.s.Version, m.clash.view}
	if key == m.clash.built && m.clash.files != nil {
		return
	}
	m.clash.built = key
	for _, f := range m.clash.files { // nothing else shows them
		for _, frag := range f.TextFragments {
			delete(m.hl, frag)
		}
	}
	m.clash.files, m.clash.src = nil, nil
	r := m.s.Conflicts
	if r == nil {
		return
	}
	m.clash.files = []*gitdiff.File{} // there are none, and that's known
	v := clashViews[m.clash.view]
	left, right := v.Names(*r)
	for _, c := range r.Files {
		f := &gitdiff.File{OldName: c.Path, NewName: c.Path, IsBinary: c.Kind != conflicts.Lines}
		if c.Was != "" {
			f.OldName, f.IsRename = c.Was, true
		}
		for i, h := range c.Hunks {
			f.TextFragments = append(f.TextFragments, clashFragment(h, v, fmt.Sprintf("conflict %d of %d", i+1, len(c.Hunks)), left, right))
		}
		m.clash.files = append(m.clash.files, f)
		m.clash.src = append(m.clash.src, c)
	}
	if !m.clash.landed && len(m.clash.src) > 0 { // on the first in the list with lines to show
		m.clash.landed = true
		for _, i := range m.order() {
			if m.clash.src[i].Kind == conflicts.Lines {
				m.file = i
				break
			}
		}
	}
}

// clashFragment is one conflict as a hunk: the left side's lines deleted,
// the right side's added, and, where both sides have them, the lines around.
func clashFragment(h conflicts.Hunk, v clashView, title, left, right string) *gitdiff.TextFragment {
	l, r := v.Left(h), v.Right(h)
	var above, below []string
	if v.Context {
		above, below = h.Above, h.Below
	}
	frag := &gitdiff.TextFragment{
		OldPosition: int64(max(1, l.At-len(above))), NewPosition: int64(max(1, r.At-len(above))),
		LinesDeleted: int64(len(l.Lines)), LinesAdded: int64(len(r.Lines)),
		LeadingContext: int64(len(above)), TrailingContext: int64(len(below)),
	}
	frag.OldLines = frag.LeadingContext + frag.LinesDeleted + frag.TrailingContext
	frag.NewLines = frag.LeadingContext + frag.LinesAdded + frag.TrailingContext
	add := func(op gitdiff.LineOp, lines []string) {
		for _, s := range lines {
			frag.Lines = append(frag.Lines, gitdiff.Line{Op: op, Line: s + "\n"})
		}
	}
	add(gitdiff.OpContext, above)
	add(gitdiff.OpDelete, l.Lines)
	add(gitdiff.OpAdd, r.Lines)
	add(gitdiff.OpContext, below)
	frag.Comment = fmt.Sprintf("⚠ %s · %s, line %d │ %s, line %d", title, left, l.At, right, r.At)
	return frag
}

// conflictsIn is how the file at path conflicts, if it does and that's known.
func (m *Model) conflictsIn(path string) (conflicts.File, bool) {
	if m.s.Conflicts == nil {
		return conflicts.File{}, false
	}
	return m.s.Conflicts.File(path)
}

// clashOf is what the conflict diff f is of.
func (m *Model) clashOf(f *gitdiff.File) (conflicts.File, bool) {
	for i, g := range m.clash.files {
		if g == f {
			return m.clash.src[i], true
		}
	}
	return conflicts.File{}, false
}

// clashHeader is a conflict's header row: side by side, each side's
// branch over its half.
func (m *Model) clashHeader(r row, w int) string {
	title, sides, _ := strings.Cut(r.text, " · ")
	if !m.splitOn() {
		return ui.L(ui.S(" "+title, ui.FgS(ui.Orange).Bold(true)), ui.S("   "+sides, ui.FgS(ui.Cyan).Italic(true))).Render(w, ui.HunkBg)
	}
	left, right, _ := strings.Cut(sides, " │ ")
	lw := (w - 1) / 2
	half := func(lead ui.Line, name string, w int) string {
		return append(lead, ui.S(" "+name, ui.FgS(ui.Cyan).Italic(true))).Render(w, ui.HunkBg)
	}
	return half(ui.L(ui.S(" "+title, ui.FgS(ui.Orange).Bold(true)), ui.S("  ·", ui.Dim)), left, lw) + ui.FgS(ui.Border).Render("│") + half(nil, right, w-lw-1)
}

// clashSummary is the line in the file header on what's compared.
func (m *Model) clashSummary(f *gitdiff.File) ui.Line {
	c, _ := m.clashOf(f)
	left, right := clashViews[m.clash.view].Names(*m.s.Conflicts)
	l := ui.L(ui.S("   ", ui.Dim))
	if c.Kind == conflicts.Lines {
		l = append(l, ui.S(ui.Plural(len(c.Hunks), "conflict"), ui.FgS(ui.Orange)), ui.S("   ", ui.Dim))
	}
	l = append(l, ui.S("− "+left, ui.FgS(ui.Red)), ui.S(" │ ", ui.Dim), ui.S("+ "+right, ui.FgS(ui.Green)))
	if c.Kind == conflicts.Lines {
		nl, nr := clashViews[(m.clash.view+1)%len(clashViews)].Names(*m.s.Conflicts)
		l = append(l, ui.S("   "+ui.K.Diff.ConflictBase.Label()+" for "+nl+" │ "+nr, ui.Dim))
	}
	return l
}

// clashEmpty is what the tab says in conflicts mode with none to show.
func (m *Model) clashEmpty() ui.Line {
	switch {
	case m.s.ConflictsErr != nil:
		return ui.L(ui.S("  couldn't find the conflicts: "+m.s.ConflictsErr.Error(), ui.FgS(ui.Red)))
	case m.s.Conflicts == nil:
		return append(ui.L(ui.Gap(2)), ui.Busy("finding the conflicts")...)
	}
	return ui.L(ui.S("  GitHub says it conflicts, but no lines do: try R, or see it on github.com", ui.Dim))
}

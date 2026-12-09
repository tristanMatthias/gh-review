package diff

import (
	"cmp"
	"fmt"
	"image/color"
	"path"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// treeLayout is how the sidebar arranges files; ` cycles through them. A
// layout is just an order plus how each file's directory splits into
// headers — the rendering is shared.
type treeLayout struct {
	Name string
	Less func(a, b string) int // sidebar order (n/p and J/K follow it too)
	// Dirs maps every path to its directory headers, outermost first.
	Dirs func(paths []string) map[string][]string
}

var layouts = []treeLayout{
	{
		Name: "grouped", // one header per directory
		Less: func(a, b string) int { return cmp.Or(strings.Compare(dirOf(a), dirOf(b)), strings.Compare(a, b)) },
		Dirs: func(paths []string) map[string][]string {
			out := map[string][]string{}
			for _, p := range paths {
				if d := dirOf(p); d != "" {
					out[p] = []string{d}
				}
			}
			return out
		},
	},
	{
		Name: "tree", // nested folders, single-child chains compacted
		Less: func(a, b string) int { // explorer order: folders before files at each level
			pa, pb := strings.Split(a, "/"), strings.Split(b, "/")
			for i := 0; ; i++ {
				aDir, bDir := i < len(pa)-1, i < len(pb)-1
				if aDir != bDir {
					return map[bool]int{true: -1, false: 1}[aDir]
				}
				if c := strings.Compare(pa[i], pb[i]); c != 0 || !aDir {
					return c
				}
			}
		},
		Dirs: compactDirs,
	},
}

// compactDirs splits each path's directory into folders, folding a folder
// into its parent when the parent holds nothing else (a/b/c/ → one header).
func compactDirs(paths []string) map[string][]string {
	kids := map[string]map[string]bool{} // dir → its direct children
	for _, p := range paths {
		for c := p; c != ""; c = dirOf(c) {
			if kids[dirOf(c)] == nil {
				kids[dirOf(c)] = map[string]bool{}
			}
			kids[dirOf(c)][c] = true
		}
	}
	out := map[string][]string{}
	for _, p := range paths {
		var segs []string
		for start, dir := "", dirOf(p); start != dir; {
			end := dir // the child of start on the way to p…
			for dirOf(end) != start {
				end = dirOf(end)
			}
			for len(kids[end]) == 1 && end != dir { // …extended while it's a lone folder
				for k := range kids[end] {
					end = k
				}
			}
			segs = append(segs, strings.TrimPrefix(end[len(start):], "/"))
			start = end
		}
		out[p] = segs
	}
	return out
}

func (m *Model) layout() treeLayout { return layouts[m.treeMode] }

func (m *Model) cycleLayout() tea.Cmd {
	m.treeMode = (m.treeMode + 1) % len(layouts)
	treeModeSetting.Set(m.treeMode)
	m.tree = ui.Scroll{}
	m.revealFile()
	return ui.Toast("files: " + m.layout().Name + " view")
}

// order is the file indices in sidebar order.
func (m *Model) order() []int {
	idx := make([]int, len(m.s.Files))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int {
		return m.layout().Less(pathOf(m.s.Files[a]), pathOf(m.s.Files[b]))
	})
	if m.hideViewed { // the open file stays, so you're never left on nothing
		shown := slices.DeleteFunc(slices.Clone(idx), func(i int) bool { return m.viewed(i) && !(m.picked && i == m.file) })
		if len(shown) > 0 {
			return shown
		}
	}
	return idx
}

// stepFile moves d files along the sidebar order, optionally skipping files
// you've marked viewed.
func (m *Model) stepFile(d int, skipViewed bool) tea.Cmd {
	o := m.order()
	at := slices.Index(o, m.file)
	for j := at + d; j >= 0 && j < len(o); j += d {
		if !skipViewed || !m.viewed(o[j]) {
			m.selectFile(o[j])
			return nil
		}
	}
	if skipViewed {
		return ui.Toast(map[int]string{1: "no unviewed files below", -1: "no unviewed files above"}[d])
	}
	return nil
}

func (m *Model) viewedCount() int {
	n := 0
	for i := range m.s.Files {
		if m.viewed(i) {
			n++
		}
	}
	return n
}

type treeEntry struct {
	file  int // -1 for directory headers
	label ui.Line
	stats ui.Line
}

func (m *Model) treeEntries() []treeEntry {
	order := m.order()
	if q := strings.ToLower(m.filter); q != "" {
		order = slices.DeleteFunc(order, func(i int) bool { return !strings.Contains(strings.ToLower(pathOf(m.s.Files[i])), q) })
	}
	paths := make([]string, len(order))
	for j, i := range order {
		paths[j] = pathOf(m.s.Files[i])
	}
	dirs := m.layout().Dirs(paths)
	var out []treeEntry
	var prev []string
	for j, i := range order {
		f, p := m.s.Files[i], paths[j]
		segs := dirs[p]
		same := 0 // headers shared with the previous file aren't repeated
		for same < min(len(prev), len(segs)) && prev[same] == segs[same] {
			same++
		}
		for d := same; d < len(segs); d++ {
			out = append(out, treeEntry{file: -1, label: ui.L(ui.S(" "+strings.Repeat("  ", d)+segs[d]+"/", ui.FgS(ui.Blue)))})
		}
		prev = segs
		add, del := stats(f)
		name := path.Base(p)
		indent := ui.S(" "+strings.Repeat("  ", len(segs)), ui.Dim)
		lbl := ui.L(indent, kindOf(f).Seg(), ui.S(" "+name, ui.Plain))
		var st ui.Line
		if n := len(m.s.Threads(p)); n > 0 {
			st = append(st, ui.S(fmt.Sprintf("●%d ", n), ui.FgS(ui.Yellow)))
		}
		st = append(st, ui.S(fmt.Sprintf("+%d", add), ui.FgS(ui.Green)), ui.S(fmt.Sprintf(" -%d ", del), ui.FgS(ui.Red)))
		if m.viewed(i) { // checked off: a tick, and everything else greyed out
			lbl = ui.L(indent, ui.S("✓", ui.FgS(ui.Green).Bold(true)), ui.S(" "+name, ui.Dim))
			st = ui.L(ui.S(fmt.Sprintf("+%d -%d ", add, del), ui.Dim))
		}
		out = append(out, treeEntry{file: i, label: lbl, stats: st})
	}
	return out
}

// revealFile scrolls the sidebar so the selected file is visible.
func (m *Model) revealFile() {
	es := m.treeEntries()
	for j, e := range es {
		if e.file == m.file {
			ts := ui.Scroll{Cursor: j, Offset: m.tree.Offset}
			ts.Follow(len(es), m.h)
			m.tree.Offset = ts.Offset
		}
	}
}

func (m *Model) renderTree(w int) string {
	es := m.treeEntries()
	m.tree.Clamp(len(es), m.h)
	var lines []string
	from, to := m.tree.Window(len(es), m.h)
	for _, e := range es[from:to] {
		var bg color.Color
		if e.file == m.file {
			bg = ui.BgRaised
			if m.inTree {
				bg = ui.BgSelect
			}
		}
		label := e.label
		if e.file < 0 {
			label = ui.L(ui.S(leftTruncate(e.label[0].Text, w), e.label[0].Style))
		}
		sw := min(e.stats.Width(), w/2)
		lines = append(lines, label.Render(w-sw, bg)+e.stats.RenderAligned(sw, bg, lipgloss.Right))
	}
	return ui.FitLines(lines, w, m.h)
}

// leftTruncate keeps the end of a path, which is the informative part.
func leftTruncate(s string, w int) string {
	r := []rune(s)
	if len(r) <= w {
		return s
	}
	return " …" + string(r[len(r)-w+2:])
}

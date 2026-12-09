package conversation

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

const (
	previewLines = 2 // under an entry
	replyLines   = 1 // under a reply
	iconW        = 7 // " 🧵 🟡 "
)

// row is one selectable block of the list. The list is a tree, up to three
// levels deep: review → threads started in it → replies in each thread.
type row struct {
	item  int    // index into Model.items
	reply int    // 0 = the entry itself, n = its thread's nth comment
	depth int    // 0 = top level
	stems []bool // per ancestor level (below the top): draw │ if that ancestor has later siblings
	last  bool   // last of its siblings (└─ instead of ├─)
	fold  bool   // collapsed entry: one line, no preview or children
	end   bool   // last row of a top-level group (a spacer follows)
}

func (r row) body() int {
	switch {
	case r.fold:
		return 0
	case r.reply > 0:
		return replyLines
	}
	return previewLines
}

func (r row) height() int {
	h := 1 + r.body()
	if r.end {
		h++
	}
	return h
}

// tree draws the guide columns for a nested row: ancestors' stems, then this
// row's own branch (header line) or continuation (body lines).
func (r row) tree(header bool) ui.Line {
	if r.depth == 0 {
		return nil
	}
	var b strings.Builder
	for _, s := range r.stems {
		b.WriteString(map[bool]string{true: "│  ", false: "   "}[s])
	}
	switch {
	case header && r.last:
		b.WriteString("└─ ")
	case header:
		b.WriteString("├─ ")
	case r.last:
		b.WriteString("   ")
	default:
		b.WriteString("│  ")
	}
	return ui.L(ui.S(b.String(), ui.FgS(ui.Border)))
}

// emoji is what the entry is, then its state (if any): "🧵 🟡".
func emoji(it item) string {
	e := kinds[it.kind].Emoji
	if b, ok := it.status(); ok {
		e += " " + b.Emoji
	}
	return e
}

// icons is the first column of a top-level row.
func icons(it item) ui.Line { return ui.L(ui.S(" "+emoji(it), lipgloss.NewStyle())) }

// metaParts make up the first line of an entry, joined by " · ". Parts
// returning nil are skipped.
var metaParts = []func(m *Model, it item) ui.Line{
	func(_ *Model, it item) ui.Line { return ui.L(ui.S("@"+it.author, ui.FgS(it.accent()).Bold(true))) },
	func(_ *Model, it item) ui.Line {
		if it.thread == nil {
			return nil
		}
		return it.where()
	},
	func(m *Model, it item) ui.Line {
		if n := it.replies(); n > 0 {
			return ui.L(ui.S(fmt.Sprintf("↩ %d", n), ui.Soft))
		}
		return nil
	},
}

// age is right-aligned on every row.
func age(at time.Time) ui.Line { return ui.L(ui.S(" "+ui.Ago(at)+" ", ui.Dim)) }

func (m *Model) metaLine(it item) ui.Line {
	var l ui.Line
	for _, part := range metaParts {
		p := part(m, it)
		if p == nil {
			continue
		}
		if l != nil {
			l = append(l, ui.S(" · ", ui.FgS(ui.Border)))
		}
		l = append(l, p...)
	}
	return l
}

// emptyText stands in when an entry has no visible text (bots often post
// only hidden HTML).
var emptyText = map[kind]string{
	kindDescription: "no description provided",
	kindComment:     "nothing visible here (hidden content only) · ⏎ to read",
	kindReview:      "no comment left with this review",
	kindThread:      "nothing visible here · ⏎ to read",
}

func clampPadded(text string, w, n int) []string {
	lines := ui.Clamp(text, w, n)
	for len(lines) < n {
		lines = append(lines, "")
	}
	return lines
}

func preview(it item, w int) ([]string, lipgloss.Style) {
	text, st := ui.Excerpt(it.text()), ui.Soft
	switch {
	case text == "" && len(it.kids) > 0:
		text, st = fmt.Sprintf("left %d line comment%s", len(it.kids), map[bool]string{true: "", false: "s"}[len(it.kids) == 1]), ui.Dim.Italic(true)
	case text == "":
		text, st = emptyText[it.kind], ui.Dim.Italic(true)
	}
	return clampPadded(text, w, previewLines), st
}

// ---- layout ----

// buildRows lays the filtered entries out as a tree, keeping the cursor on the
// same entry/reply. Threads nest under the review that started them (when
// that review is shown); collapsed entries hide their children, and runs of
// collapsed top-level entries stack without spacers.
func (m *Model) buildRows(keep rowKey) {
	index := make(map[string]int, len(m.items))
	for i, it := range m.items {
		index[it.key] = i
	}
	shown := map[string]bool{}
	for _, idx := range m.filtered {
		shown[m.items[idx].key] = true
	}

	var rows []row
	var add func(idx, depth int, stems []bool, last bool)
	add = func(idx, depth int, stems []bool, last bool) {
		it := m.items[idx]
		fold := m.collapsed(it)
		rows = append(rows, row{item: idx, depth: depth, stems: stems, last: last, fold: fold})
		if fold {
			return
		}
		inner := stems
		if depth > 0 {
			inner = append(slices.Clone(stems), !last)
		}
		total, k := len(it.kids)+it.replies(), 0
		for _, t := range it.kids {
			k++
			add(index[t.ID], depth+1, inner, k == total)
		}
		for r := 1; r <= it.replies(); r++ {
			k++
			rows = append(rows, row{item: idx, reply: r, depth: depth + 1, stems: inner, last: k == total, fold: m.replyFolded(it.key, r)})
		}
	}
	var tops []int
	for _, idx := range m.filtered {
		if p := m.items[idx].parent; p == "" || !shown[p] {
			tops = append(tops, idx)
		}
	}
	for n, idx := range tops {
		add(idx, 0, nil, true)
		nextFolded := n+1 < len(tops) && m.collapsed(m.items[tops[n+1]])
		rows[len(rows)-1].end = !m.collapsed(m.items[idx]) || !nextFolded
	}

	m.rows, m.starts = rows, m.starts[:0]
	exact, entry, line := -1, 0, 0
	for i, r := range rows {
		key := m.items[r.item].key
		switch {
		case (rowKey{key, r.reply}) == keep:
			exact = i
		case r.reply == 0 && key == keep.key:
			entry = i // fallback if the reply was folded away
		}
		m.starts = append(m.starts, line)
		line += r.height()
	}
	m.total = line
	if exact < 0 {
		exact = entry
	}
	m.cursor = max(0, min(exact, len(m.rows)-1))
	m.follow()
}

type rowKey struct {
	key   string
	reply int
}

func (m *Model) listTop() int { return 2 } // chips, blank
func (m *Model) listH() int   { return max(1, m.h-m.listTop()) }

// follow scrolls so the cursor row is fully visible.
func (m *Model) follow() {
	if len(m.rows) == 0 {
		m.loff = 0
		return
	}
	top := m.starts[m.cursor]
	bottom := top + m.rows[m.cursor].height()
	if top < m.loff {
		m.loff = top
	}
	if bottom > m.loff+m.listH() {
		m.loff = bottom - m.listH()
	}
	m.clampList()
}

func (m *Model) clampList() { m.loff = max(0, min(m.loff, m.total-m.listH())) }

func (m *Model) move(d int) {
	if len(m.rows) == 0 {
		return
	}
	m.cursor = max(0, min(m.cursor+d, len(m.rows)-1))
	m.follow()
}

// rowAt maps a list line to the row covering it.
func (m *Model) rowAt(line int) int {
	i, ok := slices.BinarySearch(m.starts, line)
	if !ok {
		i--
	}
	return max(0, min(i, len(m.rows)-1))
}

// wheel scrolls by lines, dragging the cursor along only if it leaves view.
func (m *Model) wheel(d int) {
	m.loff += d
	m.clampList()
	top, bottom := m.loff, m.loff+m.listH()
	for m.cursor < len(m.rows)-1 && m.starts[m.cursor] < top {
		m.cursor++
	}
	for m.cursor > 0 && m.starts[m.cursor]+m.rows[m.cursor].height() > bottom {
		m.cursor--
	}
}

// ---- view ----

func (m *Model) viewList() *lipgloss.Layer {
	root := lipgloss.NewLayer(strings.Repeat("\n", max(0, m.h-1)))
	root.AddLayers(m.filterChips()...)

	w := m.w - 2
	var lines []string
	if len(m.rows) == 0 {
		lines = append(lines, ui.L(ui.S("  nothing matches this filter ✨", ui.Dim)).Render(w, nil))
	}
	first := m.rowAt(m.loff)
	for i := first; i < len(m.rows) && m.starts[i] < m.loff+m.listH(); i++ {
		lines = append(lines, m.renderRow(i, w)...)
	}
	if len(m.rows) > 0 {
		lines = lines[min(len(lines), m.loff-m.starts[first]):]
	}
	root.AddLayers(lipgloss.NewLayer(ui.FitLines(lines, w, m.listH())).X(1).Y(m.listTop()).ID(ui.Zone("clist", 0)))
	return root
}

func (m *Model) renderRow(i, w int) []string {
	r := m.rows[i]
	it := m.items[r.item]
	cw := w - 1 - iconW // accent bar, icon column
	var bg color.Color
	bar := ui.S(" ", lipgloss.NewStyle())
	if i == m.cursor {
		bg, bar = ui.BgSelect, ui.S("▌", ui.FgS(ui.Blue))
	}
	lead := func(icon ui.Line) string { return ui.L(bar).Render(1, bg) + icon.Render(iconW, bg) }
	// top-level entries put their emoji in the icon column; nested ones inline
	head := func() (string, ui.Line) {
		if r.depth == 0 {
			return lead(icons(it)), nil
		}
		return lead(nil), append(r.tree(true), ui.S(emoji(it)+" ", lipgloss.NewStyle()))
	}

	var out []string
	switch {
	case r.reply > 0:
		c := it.thread.Comments[r.reply]
		who := append(r.tree(true), ui.S("@"+c.Author, ui.FgS(it.accent()).Bold(true)))
		if r.fold {
			who = append(who, ui.S("  "+ui.Excerpt(c.Body), ui.Dim.Italic(true)))
		}
		out = append(out, lead(nil)+ui.Spread(who, age(c.CreatedAt), cw, bg))
		tree := r.tree(false)
		for _, p := range clampPadded(ui.Excerpt(c.Body), cw-tree.Width(), r.body()) {
			out = append(out, lead(nil)+append(tree, ui.S(p, ui.Soft)).Render(cw, bg))
		}
	default:
		lp, prefix := head()
		meta := append(prefix, m.metaLine(it)...)
		if r.fold {
			// one line: the usual meta, then as much of the text as fits
			meta = append(meta, ui.S("  "+ui.Excerpt(it.text()), ui.Dim.Italic(true)))
		}
		out = append(out, lp+ui.Spread(meta, age(it.at), cw, bg))
		if !r.fold {
			tree := r.tree(false)
			body, st := preview(it, cw-tree.Width())
			for _, p := range body {
				out = append(out, lead(nil)+append(tree, ui.S(p, st)).Render(cw, bg))
			}
		}
	}
	if r.end {
		out = append(out, "")
	}
	return out
}

func (m *Model) filterChips() []*lipgloss.Layer {
	var out []*lipgloss.Layer
	x := 1
	for i, f := range filters {
		n := 0
		for _, it := range m.items {
			if f.Match(it) {
				n++
			}
		}
		label := ui.L(ui.S(" "+f.Title+" ", ui.Soft), ui.S(fmt.Sprintf("%d ", n), ui.Dim))
		bg := color.Color(ui.BgRaised)
		if i == m.filter {
			label = ui.L(ui.S(" "+f.Title+" ", ui.FgS(ui.Bg).Bold(true)), ui.S(fmt.Sprintf("%d ", n), ui.FgS(ui.BgRaised)))
			bg = ui.Magenta
		}
		out = append(out, lipgloss.NewLayer(label.Render(label.Width(), bg)).X(x).ID(ui.Zone("cfilter", i)))
		x += label.Width() + 1
	}
	return out
}

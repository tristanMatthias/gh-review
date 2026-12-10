package conversation

import (
	"fmt"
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
	desc  int    // the description: how many lines of it show
}

func (r row) body() int {
	switch {
	case r.fold:
		return 0
	case r.reply > 0:
		return replyLines
	case r.desc > 0:
		return r.desc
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

// tree draws the guide columns for a nested row (see ui.TreeGuide).
func (r row) tree(header bool) ui.Line { return ui.TreeGuide(r.depth, r.stems, r.last, header) }

// emoji is what the entry is, then its state (if any): "🧵 🟡".
func emoji(it item) string {
	e := kinds[it.kind].Emoji
	if b, ok := it.status(); ok {
		e += " " + b.Emoji
	}
	return e
}

// icons is the first column of a top-level row.
func icons(it item) ui.Line { return ui.L(ui.Raw(" " + emoji(it))) }

// metaParts make up the first line of an entry, joined by " · ". Parts
// returning nil are skipped.
var metaParts = []func(m *Model, it item) ui.Line{
	func(_ *Model, it item) ui.Line { return ui.L(ui.User(it.author, ui.FgS(it.accent()).Bold(true))) },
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
func age(at time.Time) ui.Line { return ui.Age(at, true) }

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
		text, st = "left "+ui.Plural(len(it.kids), "line comment"), ui.Dim.Italic(true)
	case text == "":
		text, st = emptyText[it.kind], ui.Dim.Italic(true)
	}
	return clampPadded(text, w, previewLines), st
}

// descW is the description's width: the list's, less the accent bar, the
// icon column and, whether or not it's there, the scrollbar, so how tall it
// is never depends on how tall it is.
func (m *Model) descW() int { return max(20, m.w-2-1-iconW-1) }

// description is the pull request's, its markdown rendered: all of it, or
// as much as leaves half the list for the conversation. None if it's empty.
func (m *Model) description(it item) []string {
	lines := ui.Markdown{Repo: m.s.PR.RepoURL(), Folds: ui.Folds{}}.Lines(it.body, m.descW())
	if most := max(8, (m.h-m.listTop())/2); len(lines) > most {
		more := len(lines) - (most - 1)
		lines = append(slices.Clone(lines[:most-1]), ui.Dim.Render(fmt.Sprintf("… %s · %s to read it all", ui.Plural(more, "more line"), ui.K.Conversation.Read.Label())))
	}
	return lines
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
		r := row{item: idx, depth: depth, stems: stems, last: last, fold: fold}
		if it.kind == kindDescription {
			r.desc = len(m.description(it))
		}
		rows = append(rows, r)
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

	m.rows = rows
	exact, entry := -1, 0
	for i, r := range rows {
		key := m.items[r.item].key
		switch {
		case (rowKey{key, r.reply}) == keep:
			exact = i
		case r.reply == 0 && key == keep.key:
			entry = i // fallback if the reply was folded away
		}
	}
	if exact < 0 {
		exact = entry
	}
	m.list.Resize(m.listH())
	m.list.Layout(len(rows), func(i int) int { return rows[i].height() })
	m.list.Set(exact)
}

type rowKey struct {
	key   string
	reply int
}

func (m *Model) listTop() int { return 2 } // chips, blank
func (m *Model) listH() int {
	if m.search.Shown() {
		return max(1, m.h-m.listTop()-m.search.Height())
	}
	return max(1, m.h-m.listTop())
}

// ---- view ----

func (m *Model) viewList() *lipgloss.Layer {
	root := ui.Canvas(m.h)
	root.AddLayers(m.filterChips()...)

	w := m.w - 2
	body := ui.Empty("nothing matches this filter ✨", w)
	if m.search.Shown() {
		m.search.SetWidth(w)
		root.AddLayers(lipgloss.NewLayer(m.search.View(w)).X(1).Y(m.h - m.search.Height()))
	}
	if len(m.rows) > 0 {
		m.list.Resize(m.listH())
		body = m.list.View(w, func(i int, _ bool) []string { return paint(&m.search, m.renderRow(i, m.list.Inner(w))) })
	}
	root.AddLayers(lipgloss.NewLayer(body).X(1).Y(m.listTop()).ID(ui.Zone("clist", 0)))
	return root
}

func (m *Model) renderRow(i, w int) []string {
	r := m.rows[i]
	it := m.items[r.item]
	cw := w - 1 - iconW // accent bar, icon column
	bg, bar := ui.Selected(i == m.list.Cursor)
	lead := func(icon ui.Line) string { return ui.L(bar).Render(1, bg) + icon.Render(iconW, bg) }
	// top-level entries put their emoji in the icon column; nested ones inline
	head := func() (string, ui.Line) {
		if r.depth == 0 {
			return lead(icons(it)), nil
		}
		return lead(nil), append(r.tree(true), ui.Raw(emoji(it)+" "))
	}

	var out []string
	switch {
	case r.reply > 0:
		c := it.thread.Comments[r.reply]
		who := append(r.tree(true), ui.User(c.Author, ui.FgS(it.accent()).Bold(true)))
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
		switch {
		case r.fold:
		case r.desc > 0:
			for _, l := range m.description(it) {
				l += strings.Repeat(" ", max(0, cw-lipgloss.Width(l)))
				if bg != nil {
					l = ui.Highlight(l, bg)
				}
				out = append(out, lead(nil)+l)
			}
		default:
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
	t := ui.Tabs{Zone: "cfilter", Active: m.filter, Accent: ui.Magenta}
	for _, f := range filters {
		n := 0
		for _, it := range m.items {
			if f.Match(it) {
				n++
			}
		}
		t.Items = append(t.Items, ui.Tab{Title: f.Title, Count: n})
	}
	return t.Layers(1, 0)
}

func paint(s *ui.Search, lines []string) []string {
	for i := range lines {
		lines[i] = s.Paint(lines[i])
	}
	return lines
}

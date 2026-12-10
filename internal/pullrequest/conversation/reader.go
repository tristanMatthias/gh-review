package conversation

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/session"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// The reader shows one item in full and scrolls line by line, so long
// comments are always readable to the end.

const replyIndent = 4

func (m *Model) readerW() int { return max(30, min(m.w-4, 110)) }
func (m *Model) readerH() int { return max(1, m.h-1) }

// page is the reader's lines, with where each comment starts and the texts
// in it that can be acted on.
type page struct {
	lines  []string
	starts []int
	texts  []ui.PlacedText
}

func (p *page) add(s ...string) {
	for _, l := range s {
		p.lines = append(p.lines, strings.Split(l, "\n")...)
	}
}

// put adds another page, each of its lines after prefix.
func (p *page) put(q page, prefix string) {
	at := len(p.lines)
	for _, t := range q.texts {
		p.texts = append(p.texts, ui.PlacedText{At: at + t.At, View: t.View})
	}
	for _, l := range q.lines {
		p.lines = append(p.lines, prefix+l)
	}
}

// renderReader lays out an item.
func (m *Model) renderReader(it item) page {
	w := m.readerW()
	var out page

	// a shaded title card for the item
	k := kinds[it.kind]
	title := ui.L(ui.S(" "+k.Emoji+" "+k.Label, ui.FgS(k.Color)))
	if b, ok := it.status(); ok {
		title = append(title, ui.S("   "+b.Emoji+" "+b.Label, ui.FgS(b.Color)))
	}
	title = append(title, ui.S("   ", ui.Dim))
	title = append(title, it.where()...)
	if n := it.replies(); n > 0 {
		title = append(title, ui.S(fmt.Sprintf("   ↩ %d replies", n), ui.Soft))
	}
	if n := len(it.kids); n > 0 {
		title = append(title, ui.S("   🧵 "+ui.Plural(n, "thread"), ui.Soft))
	}
	out.add(ui.Panel{Fill: ui.BgRaised}.Render([]string{title.Render(w-2, ui.BgRaised)}, w), "")

	if it.thread == nil {
		out.starts = []int{len(out.lines)}
		out.put(m.comment(it.author, it.at, m.text(it), it.accent(), it.review, w), "")
		// a review's threads follow, nested under it
		for _, t := range it.kids {
			child := item{kind: kindThread, thread: t}
			head := ui.L(ui.Raw(emoji(child) + " "))
			head = append(head, child.where()...)
			out.add(ui.FgS(ui.Border).Render("  ├─ ") + head.Render(w-replyIndent-1, nil))
			out.put(m.threadPage(t, child.accent(), w-replyIndent), ui.FgS(ui.Border).Render("  │ "))
		}
		return out
	}
	at := len(out.lines)
	t := m.threadPage(it.thread, it.accent(), w)
	for _, s := range t.starts {
		out.starts = append(out.starts, at+s)
	}
	out.put(t, "")
	return out
}

// threadPage is a thread: the code it's on, the opening comment, then its
// replies one level in.
func (m *Model) threadPage(t *gh.Thread, accent color.Color, w int) page {
	var out page
	for _, l := range hunkPreview(t.Path, t.DiffHunk, w-2) {
		out.add("  " + l)
	}
	for i, c := range t.Comments {
		out.starts = append(out.starts, len(out.lines))
		text := m.view(c.ID, c.Body, c.CanEdit, m.s.GH.EditThreadComment)
		text.Path, text.Was = t.Path, t.Was()
		if i == 0 {
			out.put(m.comment(c.Author, c.CreatedAt, text, accent, "", w), "")
			continue
		}
		if i == 1 {
			out.add(ui.L(ui.S(fmt.Sprintf("  ↩ %d %s", len(t.Comments)-1, map[bool]string{true: "reply", false: "replies"}[len(t.Comments) == 2]), ui.Dim)).Render(w, nil), "")
		}
		// replies sit one level in, under a tree stem
		out.put(m.comment(c.Author, c.CreatedAt, text, accent, "", w-replyIndent), ui.FgS(ui.Border).Render("  │ "))
	}
	return out
}

// view is a comment's text, which keeps what's folded and selected in it.
// Its tasks tick if you may edit it.
func (m *Model) view(id, body string, can bool, save func(id, body string) error) *ui.MarkdownView {
	v := m.texts[id]
	if v == nil {
		v = &ui.MarkdownView{}
		m.texts[id] = v
	}
	v.Repo, v.Text, v.Tick = m.s.PR.RepoURL(), body, nil
	if can {
		v.Tick = func(p ui.MarkdownPart, on bool) tea.Cmd {
			return m.s.SetTask(session.Text{ID: id, Save: save}, p, on)
		}
	}
	return v
}

// text is an item's own: the description, a comment, a review's summary.
func (m *Model) text(it item) *ui.MarkdownView {
	d := m.s.Detail
	switch it.kind {
	case kindDescription:
		return m.view(m.s.PR.ID, it.body, d.CanUpdate, m.s.GH.EditDescription)
	case kindReview:
		i := slices.IndexFunc(d.Reviews, func(r gh.Review) bool { return r.ID == it.subject })
		return m.view(it.subject, it.body, i >= 0 && d.Reviews[i].CanEdit, m.s.GH.EditReview)
	}
	i := slices.IndexFunc(d.IssueComments, func(c gh.Comment) bool { return c.ID == it.subject })
	return m.view(it.subject, it.body, i >= 0 && d.IssueComments[i].CanEdit, m.s.GH.EditComment)
}

// comment renders a shaded byline bar followed by the markdown body.
func (m *Model) comment(author string, at time.Time, text *ui.MarkdownView, accent color.Color, review gh.ReviewState, w int) page {
	bar := append(ui.L(ui.S("▎ ", ui.FgS(accent))), ui.BylineIn(author, at, accent)...)
	if review != "" {
		bar = append(bar, ui.S("  ", ui.Dim), ui.Lookup(ui.ReviewBadges, review).Long())
	}
	var out page
	out.add(bar.Render(w, ui.BgRaised), "")
	if lines := text.Lines(w - 2); len(lines) > 0 {
		out.put(page{lines: lines, texts: []ui.PlacedText{{View: text}}}, "  ")
	} else {
		out.add(ui.Dim.Italic(true).Render("  (no text)"))
	}
	out.add("")
	return out
}

// hunkStyles colours a diff-hunk preview by its leading marker.
var hunkStyles = map[byte]struct{ Fg, Bg color.Color }{
	'+': {ui.Green, ui.AddBg},
	'-': {ui.Red, ui.DelBg},
	'@': {ui.Cyan, ui.HunkBg},
	' ': {ui.FgDim, nil},
}

// hunkPreview is the end of a hunk, the code a thread is on, highlighted.
func hunkPreview(path, hunk string, w int) []string {
	if hunk == "" {
		return nil
	}
	lines := strings.Split(strings.TrimRight(hunk, "\n"), "\n")
	if len(lines) > 8 {
		lines = lines[len(lines)-8:]
	}
	code := make([]string, len(lines))
	for i, l := range lines {
		if l != "" && l[0] != '@' {
			code[i] = l[1:]
		}
	}
	painted := ui.LanguageOf(path).Lines(code)
	out := make([]string, 0, len(lines)+1)
	for i, l := range lines {
		if l == "" {
			l = " "
		}
		st, ok := hunkStyles[l[0]]
		if !ok {
			st = hunkStyles[' ']
		}
		line := ui.L(ui.S(l, ui.FgS(st.Fg)))
		if l[0] != '@' {
			line = append(ui.L(ui.S(l[:1], ui.FgS(st.Fg))), painted[i]...)
		}
		out = append(out, line.Render(w, st.Bg))
	}
	return append(out, "")
}

func (m *Model) viewReader() *lipgloss.Layer {
	root := ui.Canvas(m.h)
	back := ui.L(ui.S(" ‹ list ", ui.FgS(ui.Blue).Bold(true))).Render(8, ui.BgRaised)
	pos := ui.L(ui.S(fmt.Sprintf("  %d of %d · %s", m.position(), len(m.filtered), filters[m.filter].Title), ui.Dim))
	if st := m.reader.Status(); len(st) > 0 {
		pos = append(append(pos, ui.Gap(3)), st...)
	}
	root.AddLayers(
		lipgloss.NewLayer(back).X(1).ID(ui.Zone("cback", 0)),
		lipgloss.NewLayer(pos.Render(m.w-10, nil)).X(9),
	)
	m.reader.Resize(m.readerH())
	return root.AddLayers(lipgloss.NewLayer(m.reader.View(m.w - 1)).X(1).Y(1).ID(ui.Zone("creader", 0)))
}

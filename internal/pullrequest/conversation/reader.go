package conversation

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// The reader shows one item in full and scrolls line by line, so long
// comments are always readable to the end.

const replyIndent = 4

func (m *Model) readerW() int { return max(30, min(m.w-4, 110)) }
func (m *Model) readerH() int { return max(1, m.h-1) }

// renderReader returns the reader lines and the first line of each comment.
func (m *Model) renderReader(it item) ([]string, []int) {
	w := m.readerW()
	var out []string
	add := func(s ...string) {
		for _, l := range s {
			out = append(out, strings.Split(l, "\n")...)
		}
	}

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
		title = append(title, ui.S(fmt.Sprintf("   🧵 %d thread%s", n, map[bool]string{true: "", false: "s"}[n == 1]), ui.Soft))
	}
	add(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.Border).
		BorderBackground(ui.BgRaised).Render(title.Render(w-2, ui.BgRaised)), "")

	if it.thread == nil {
		starts := []int{len(out)}
		add(m.comment(it.author, it.at, it.body, it.accent(), it.review, w)...)
		// a review's threads follow, nested under it
		for _, t := range it.kids {
			child := item{kind: kindThread, thread: t}
			head := ui.L(ui.S(emoji(child)+" ", lipgloss.NewStyle()))
			head = append(head, child.where()...)
			add(ui.FgS(ui.Border).Render("  ├─ ") + head.Render(w-replyIndent-1, nil))
			lines, _ := m.threadLines(t, child.accent(), w-replyIndent)
			for _, l := range lines {
				add(ui.FgS(ui.Border).Render("  │ ") + l)
			}
		}
		return out, starts
	}
	lines, starts := m.threadLines(it.thread, it.accent(), w)
	for i := range starts {
		starts[i] += len(out)
	}
	add(lines...)
	return out, starts
}

// threadLines renders a thread: the code it's on, the opening comment, then
// its replies one level in. starts holds each comment's first line.
func (m *Model) threadLines(t *gh.Thread, accent color.Color, w int) ([]string, []int) {
	var starts []int
	var lines []string
	add := func(s ...string) {
		for _, l := range s {
			lines = append(lines, strings.Split(l, "\n")...)
		}
	}
	for _, l := range hunkPreview(t.DiffHunk, w-2) {
		add("  " + l)
	}
	for i, c := range t.Comments {
		starts = append(starts, len(lines))
		if i == 0 {
			add(m.comment(c.Author, c.CreatedAt, c.Body, accent, "", w)...)
			continue
		}
		if i == 1 {
			add(ui.L(ui.S(fmt.Sprintf("  ↩ %d %s", len(t.Comments)-1, map[bool]string{true: "reply", false: "replies"}[len(t.Comments) == 2]), ui.Dim)).Render(w, nil), "")
		}
		// replies sit one level in, under a tree stem
		for _, l := range m.comment(c.Author, c.CreatedAt, c.Body, accent, "", w-replyIndent) {
			add(ui.FgS(ui.Border).Render("  │ ") + l)
		}
	}
	return lines, starts
}

// comment renders a shaded byline bar followed by the markdown body.
func (m *Model) comment(author string, at time.Time, body string, accent color.Color, review gh.ReviewState, w int) []string {
	bar := append(ui.L(ui.S("▎ ", ui.FgS(accent))), ui.BylineIn(author, at, accent)...)
	if review != "" {
		bar = append(bar, ui.S("  ", ui.Dim), ui.Lookup(ui.ReviewBadges, review).Long())
	}
	out := []string{bar.Render(w, ui.BgRaised)}
	if strings.TrimSpace(body) == "" {
		out = append(out, "", ui.Dim.Italic(true).Render("  (no text)"))
	} else {
		out = append(out, strings.Split(ui.Markdown(body, w-2), "\n")...)
	}
	return append(out, "")
}

// hunkStyles colours a diff-hunk preview by its leading marker.
var hunkStyles = map[byte]struct{ Fg, Bg color.Color }{
	'+': {ui.Green, ui.AddBg},
	'-': {ui.Red, ui.DelBg},
	'@': {ui.Cyan, ui.HunkBg},
	' ': {ui.FgDim, nil},
}

func hunkPreview(hunk string, w int) []string {
	if hunk == "" {
		return nil
	}
	lines := strings.Split(strings.TrimRight(hunk, "\n"), "\n")
	if len(lines) > 8 {
		lines = lines[len(lines)-8:]
	}
	out := make([]string, 0, len(lines)+1)
	for _, l := range lines {
		st := hunkStyles[' ']
		if len(l) > 0 {
			if s, ok := hunkStyles[l[0]]; ok {
				st = s
			}
		}
		out = append(out, ui.L(ui.S(strings.ReplaceAll(l, "\t", "    "), ui.FgS(st.Fg))).Render(w, st.Bg))
	}
	return append(out, "")
}

func (m *Model) viewReader() *lipgloss.Layer {
	root := lipgloss.NewLayer(strings.Repeat("\n", max(0, m.h-1)))
	back := ui.L(ui.S(" ‹ list ", ui.FgS(ui.Blue).Bold(true))).Render(8, ui.BgRaised)
	pos := ui.L(ui.S(fmt.Sprintf("  %d of %d · %s", m.position(), len(m.filtered), filters[m.filter].Title), ui.Dim))
	if total := len(m.rlines); total > m.readerH() {
		pct := 100 * min(m.roffset+m.readerH(), total) / total
		pos = append(pos, ui.S(fmt.Sprintf("   ↓ %d%%", pct), ui.Dim))
	}
	root.AddLayers(
		lipgloss.NewLayer(back).X(1).ID(ui.Zone("cback", 0)),
		lipgloss.NewLayer(pos.Render(m.w-10, nil)).X(9),
	)
	end := min(len(m.rlines), m.roffset+m.readerH())
	body := ui.FitLines(m.rlines[min(m.roffset, end):end], m.w-2, m.readerH())
	return root.AddLayers(lipgloss.NewLayer(body).X(2).Y(1).ID(ui.Zone("creader", 0)))
}

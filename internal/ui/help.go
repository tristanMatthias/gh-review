package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// HelpItem is one documented key.
type HelpItem struct {
	Key, Desc string
	Bar       bool // also shown in the footer bar
	Off       bool // not available right now (e.g. "resolve" off a thread)
}

// HelpSection is a titled group of keys. Screens describe their keys as
// sections (usually straight from a Keymap); the footer bar and the ? overlay
// are both derived from them.
type HelpSection struct {
	Title string
	Items []HelpItem
}

// Bar is what fits the footer: the sections' bar items that apply right now.
func Bar(sections []HelpSection) []HelpItem {
	var out []HelpItem
	for _, s := range sections {
		for _, it := range s.Items {
			if it.Bar && !it.Off {
				out = append(out, it)
			}
		}
	}
	return out
}

// merge folds sections with the same title together, keeping first-seen order.
func merge(sections []HelpSection) []HelpSection {
	var out []HelpSection
	at := map[string]int{}
	for _, s := range sections {
		if len(s.Items) == 0 {
			continue
		}
		if i, ok := at[s.Title]; ok {
			out[i].Items = append(out[i].Items, s.Items...)
			continue
		}
		at[s.Title] = len(out)
		out = append(out, HelpSection{s.Title, append([]HelpItem(nil), s.Items...)})
	}
	return out
}

// HelpView renders the ? overlay: sections packed into as many columns as
// fit, in a box. Keys that don't apply right now are dimmed.
func HelpView(title string, sections []HelpSection, w, h int) string {
	const gap = 4
	var blocks []string
	for _, s := range merge(sections) {
		kw := 0
		for _, it := range s.Items {
			kw = max(kw, lipgloss.Width(it.Key))
		}
		lines := []string{FgS(Magenta).Bold(true).Render(s.Title)}
		for _, it := range s.Items {
			key, desc := FgS(Blue).Bold(true), Soft
			if it.Off {
				key, desc = Dim, Dim
			}
			pad := strings.Repeat(" ", kw-lipgloss.Width(it.Key))
			lines = append(lines, "  "+pad+key.Render(it.Key)+"  "+desc.Render(it.Desc))
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}

	// pack blocks top-to-bottom into balanced columns (up to 3), never taller
	// than the screen allows
	total, tallest := 0, 0
	for _, b := range blocks {
		total += lipgloss.Height(b) + 1
		tallest = max(tallest, lipgloss.Height(b)+1)
	}
	ncols := min(3, len(blocks))
	maxH := max(tallest, (total+ncols-1)/max(1, ncols))
	if room := h - 8; room > 8 {
		maxH = min(maxH, room)
	}
	var cols [][]string
	colH := 0
	for _, b := range blocks {
		bh := lipgloss.Height(b) + 1
		if len(cols) == 0 || colH+bh > maxH {
			cols, colH = append(cols, nil), 0
		}
		cols[len(cols)-1] = append(cols[len(cols)-1], b)
		colH += bh
	}
	var rendered []string
	for i, c := range cols {
		col := lipgloss.JoinVertical(lipgloss.Left, strings.Join(c, "\n\n"))
		if i > 0 {
			col = lipgloss.NewStyle().PaddingLeft(gap).Render(col)
		}
		rendered = append(rendered, col)
	}
	body := lipgloss.JoinHorizontal(lipgloss.Top, rendered...)
	head := L(S("⌨  ", FgS(Yellow)), S("Keyboard shortcuts", Title), S(" · "+title, Dim))
	foot := L(S("dimmed: not available here", Dim), S("  ·  ", FgS(Border)), S("?", FgS(Blue).Bold(true)), S(" or ", Dim),
		S("esc", FgS(Blue).Bold(true)), S(" close", Dim))
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(Blue).Padding(1, 2).MaxWidth(w)
	return box.Render(head.Render(head.Width(), nil) + "\n\n" + body + "\n\n" + foot.Render(foot.Width(), nil))
}

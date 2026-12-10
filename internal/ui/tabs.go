package ui

import (
	"fmt"
	"image/color"

	"charm.land/lipgloss/v2"
)

// Tabs is a row of tabs, each with a count: the inbox's, a pull request's,
// the conversation's filters. Clicks come back as a ClickMsg with Kind
// Zone and Index the tab.
//
//	ui.Tabs{Zone: "tab", Active: m.tab, Items: []ui.Tab{{Title: "Mine", Count: 3}}}.Layers(1, 0)
type Tabs struct {
	Items  []Tab
	Active int
	Zone   string
	Accent color.Color // the active tab's colour; Blue if nil
}

type Tab struct {
	Title   string
	Count   int
	NoCount bool // no number after the title
}

func (t Tab) line(active bool) Line {
	title, count := Soft, Dim
	if active {
		title, count = FgS(Bg).Bold(true), FgS(BgRaised)
	}
	l := L(S(" "+t.Title+" ", title))
	if !t.NoCount {
		l = append(l, S(fmt.Sprintf("%d ", t.Count), count))
	}
	return l
}

// Layers places the tabs from x, y, a space apart.
func (t Tabs) Layers(x, y int) []*lipgloss.Layer {
	accent := t.Accent
	if accent == nil {
		accent = Blue
	}
	var out []*lipgloss.Layer
	for i, tab := range t.Items {
		l, bg := tab.line(i == t.Active), color.Color(BgRaised)
		if i == t.Active {
			bg = accent
		}
		out = append(out, lipgloss.NewLayer(l.Render(l.Width(), bg)).X(x).Y(y).Z(1).ID(Zone(t.Zone, i)))
		x += l.Width() + 1
	}
	return out
}

// Width is how far the tabs reach.
func (t Tabs) Width() int {
	w := 0
	for i, tab := range t.Items {
		w += tab.line(i == t.Active).Width() + 1
	}
	return w
}

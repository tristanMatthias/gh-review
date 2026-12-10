package ui

import (
	"image/color"
	"math"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"
)

// Panel is a rounded box: a pull request's header card, the inbox
// summary, every modal. Lines go in at Inner(w) wide.
//
//	p := ui.Panel{Fill: ui.BgRaised}
//	p.Render([]string{title.Render(p.Inner(w), ui.BgRaised)}, w)
type Panel struct {
	Edge color.Color // the border; Border if nil
	Fill color.Color // the background, border included; none if nil
	PadX int         // columns inside the border, each side
	PadY int         // lines inside the border, top and bottom
	Card bool        // a flat filled card, no border: Edge, if set, is a bar down its left
}

// Inner is the width lines should be, for the panel to be w wide.
func (p Panel) Inner(w int) int { return max(1, w-2-2*p.PadX) }

// Render draws the panel around lines.
func (p Panel) Render(lines []string, w int) string {
	edge := p.Edge
	if edge == nil {
		edge = Border
	}
	st := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(edge).Padding(p.PadY, p.PadX).Width(w)
	switch {
	case p.Fill != nil && p.Card: // flat: filled edge to edge, no border; Edge is a bar down the left
		inner := p.Inner(w)
		left := L(Gap(p.PadX + 1))
		if p.Edge != nil {
			left = L(S("▌", FgS(p.Edge)), Gap(p.PadX))
		}
		right := L(Gap(p.PadX + 1))
		blank := left.Render(p.PadX+1, p.Fill) + L().Render(inner, p.Fill) + right.Render(p.PadX+1, p.Fill)
		var out []string
		for range p.PadY {
			out = append(out, blank)
		}
		for _, l := range lines {
			out = append(out, left.Render(p.PadX+1, p.Fill)+l+right.Render(p.PadX+1, p.Fill))
		}
		for range p.PadY {
			out = append(out, blank)
		}
		return strings.Join(out, "\n")
	case p.Fill != nil:
		st = st.BorderBackground(p.Fill).Background(p.Fill)
	}
	return st.Render(strings.Join(lines, "\n"))
}

// Modal is a box in front of everything: a title, a body and its keys.
type Modal struct {
	Title Line
	Body  []string // at Inner width
	Keys  []Hint
	Edge  color.Color
	Width int // the most it may be; 64 if 0
}

// Hint is a key and what it does, in a modal's or panel's footer.
type Hint struct{ Key, Label string }

// Hints draws key hints: "y yes  n no".
func Hints(hs ...Hint) Line {
	var l Line
	for _, h := range hs {
		l = append(l, S(h.Key, FgS(Blue).Bold(true)), S(" "+h.Label+"  ", Dim))
	}
	return l
}

func (m Modal) panel() Panel { return Panel{Edge: m.Edge, PadX: 2, PadY: 1} }

// Inner is the width body lines should be, on a screen w wide.
func (m Modal) Inner(w int) int { return m.panel().Inner(min(w-4, cmpOr(m.Width, 64)+6)) }

// Render draws the modal for a screen w wide.
func (m Modal) Render(w int) string {
	inner := m.Inner(w)
	lines := []string{m.Title.Render(inner, nil), ""}
	lines = append(lines, m.Body...)
	if len(m.Keys) > 0 {
		lines = append(lines, "", Hints(m.Keys...).Render(inner, nil))
	}
	return m.panel().Render(lines, inner+6)
}

// Center places box in the middle of a w×h screen, in front (z) of the rest.
func Center(box string, w, h, z int, id string) *lipgloss.Layer {
	x := max(0, (w-lipgloss.Width(box))/2)
	y := max(1, (h-lipgloss.Height(box))/2)
	return lipgloss.NewLayer(box).X(x).Y(y).Z(z).ID(id)
}

// Empty is the line a list shows when there's nothing in it.
func Empty(text string, w int) string { return L(S("  "+text, Dim)).Render(w, nil) }

// Failed is the line a screen shows when it couldn't load.
func Failed(err error, w int) string { return L(S("  ✗ "+err.Error(), FgS(Red))).Render(w, nil) }

// Divider is a vertical rule h lines tall, between side-by-side panes.
func Divider(h int) string {
	return strings.TrimSuffix(strings.Repeat(FgS(Border).Render("│")+"\n", max(0, h)), "\n")
}

// Rule is a horizontal line across w columns, between a header or footer
// and the page.
func Rule(w int) string { return FgS(Border).Render(strings.Repeat("─", max(0, w))) }

// ProgressRule is a Rule that fills, a little heavier, as work gets done.
// For a moment after Moved it grows from From to Done with a glint running
// along it: a file finished, a milestone.
type ProgressRule struct {
	Done, Total int
	From        int
	Moved       time.Time
}

const (
	ruleGrows = 700 * time.Millisecond
	ruleGlint = 1500 * time.Millisecond
)

// Render draws the bar w wide.
func (p ProgressRule) Render(w int) string {
	w = max(0, w)
	if p.Total <= 0 {
		return Rule(w)
	}
	cells := func(done int) int { // something done always shows, and only everything done fills it
		switch {
		case done <= 0:
			return 0
		case done >= p.Total:
			return w
		}
		return min(max(1, w*done/p.Total), max(0, w-1))
	}
	n := cells(p.Done)
	gone := Now().Sub(p.Moved)
	moving := gone >= 0 && gone < ruleGlint
	if moving {
		animating.Store(true)
		left := 1 - min(1, float64(gone)/float64(ruleGrows))
		from := cells(p.From)
		n = from + int(math.Round(float64(n-from)*(1-left*left*left))) // quick, then settling
	}
	var b strings.Builder
	const glint = 16.0
	at := float64(gone)/float64(ruleGlint)*(float64(n)+2*glint) - glint
	run, last := 0, -1
	flush := func() {
		if run > 0 {
			c := EdgeGreen.Color().BlendLab(palette.Load().ansi[10], float64(last)/4).Clamped()
			b.WriteString(FgS(c).Render(strings.Repeat("━", run)))
		}
		run = 0
	}
	for x := range n {
		lit := 0 // in a few steps, so neighbours share a style
		if moving && p.Done >= p.From {
			lit = int(math.Round(4 * max(0, 1-abs(float64(x)-at)/glint)))
		}
		if lit != last {
			flush()
			last = lit
		}
		run++
	}
	flush()
	return b.String() + Rule(w-n)
}

// Dimmed is layer drawn w×h with every colour most of the way to the
// background, for what's behind a drawer.
func Dimmed(layer *lipgloss.Layer, w, h int) string {
	c := lipgloss.NewCanvas(w, h).Compose(lipgloss.NewCompositor(layer))
	p := palette.Load()
	seen := map[color.Color]color.Color{}
	dim := func(col color.Color, none colorful.Color) color.Color {
		if col == nil {
			return none.BlendRgb(p.bg, dimBy).Clamped()
		}
		if d, ok := seen[col]; ok {
			return d
		}
		from, ok := colorful.MakeColor(col)
		if i, basic := col.(ansi.BasicColor); basic { // the terminal's own
			from, ok = p.ansi[i&15], true
		}
		if !ok {
			from = none
		}
		d := from.BlendRgb(p.bg, dimBy).Clamped()
		seen[col] = d
		return d
	}
	for y := range h {
		for x := range w {
			cell := c.CellAt(x, y)
			if cell == nil {
				continue
			}
			cell.Style.Fg = dim(cell.Style.Fg, p.fg)
			if cell.Style.Bg != nil {
				cell.Style.Bg = dim(cell.Style.Bg, p.bg)
			}
		}
	}
	return c.Render()
}

const dimBy = 0.65

// Split lays out two panes side by side, h high, with a Divider between:
// left is lw wide and right starts after the divider. It returns the left
// pane, the divider and the right pane, for the caller to ID or offset.
func Split(left string, lw int, right string, h int) (l, div, r *lipgloss.Layer) {
	return lipgloss.NewLayer(left), lipgloss.NewLayer(Divider(h)).X(lw), lipgloss.NewLayer(right).X(lw + 1)
}

// Indent is depth levels of tree indentation, two columns each.
func Indent(depth int) string { return strings.Repeat("  ", max(0, depth)) }

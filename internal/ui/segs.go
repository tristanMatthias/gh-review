package ui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Seg is a run of text with one style. Lines are built from segs so that a
// background (selection, diff add/remove) can be applied uniformly afterwards
// without fighting embedded ANSI resets.
type Seg struct {
	Text  string
	Style lipgloss.Style
}

// Now is the clock relative times are measured against. Demos and
// screenshots pin it to the simulated world's time.
var Now = time.Now

func S(text string, st lipgloss.Style) Seg { return Seg{text, st} }

type Line []Seg

func L(segs ...Seg) Line { return segs }

func (l Line) Width() (w int) {
	for _, s := range l {
		w += ansi.StringWidth(s.Text)
	}
	return
}

// Render paints the line into exactly width cells, truncating with an ellipsis
// and padding with bg. A nil bg leaves the terminal background alone.
func (l Line) Render(width int, bg color.Color) string {
	return l.RenderAligned(width, bg, lipgloss.Left)
}

func (l Line) RenderAligned(width int, bg color.Color, align lipgloss.Position) string {
	if width <= 0 {
		return ""
	}
	// paint applies the line background, unless a seg brings its own (pills).
	paint := func(st lipgloss.Style) lipgloss.Style {
		if _, unset := st.GetBackground().(lipgloss.NoColor); bg != nil && unset {
			return st.Background(bg)
		}
		return st
	}
	var b strings.Builder
	used, total := 0, l.Width()
	pad := max(0, width-total)
	if align == lipgloss.Right && pad > 0 {
		b.WriteString(paint(lipgloss.NewStyle()).Render(strings.Repeat(" ", pad)))
		used = pad
	}
	for _, s := range l {
		if used >= width {
			break
		}
		text := s.Text
		if w := ansi.StringWidth(text); used+w > width {
			text = ansi.Truncate(text, width-used, "…")
		}
		b.WriteString(paint(s.Style).Render(text))
		used += ansi.StringWidth(text)
	}
	if used < width {
		b.WriteString(paint(lipgloss.NewStyle()).Render(strings.Repeat(" ", width-used)))
	}
	return b.String()
}

func Gap(n int) Seg { return S(strings.Repeat(" ", max(0, n)), lipgloss.NewStyle()) }

// Ago renders a compact relative time: 5m, 3h, 2d, 6w.
func Ago(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := Now().Sub(t)
	for _, u := range []struct {
		d time.Duration
		s string
	}{{7 * 24 * time.Hour, "w"}, {24 * time.Hour, "d"}, {time.Hour, "h"}, {time.Minute, "m"}} {
		if d >= u.d {
			return fmt.Sprintf("%d%s", d/u.d, u.s)
		}
	}
	return "now"
}

// FitLines makes s exactly h lines tall (each padded to w).
func FitLines(lines []string, w, h int) string {
	out := make([]string, h)
	for i := range out {
		if i < len(lines) {
			out[i] = lines[i]
			if lw := ansi.StringWidth(out[i]); lw < w {
				out[i] += strings.Repeat(" ", w-lw)
			} else if lw > w {
				out[i] = ansi.Truncate(out[i], w, "")
			}
		} else {
			out[i] = strings.Repeat(" ", w)
		}
	}
	return strings.Join(out, "\n")
}

// Spread renders left and right into exactly width cells, right flush to the
// edge. The left side is truncated first when they don't both fit.
func Spread(left, right Line, width int, bg color.Color) string {
	rw := min(right.Width(), width)
	return left.Render(width-rw, bg) + right.RenderAligned(rw, bg, lipgloss.Right)
}

// Byline is the "@author · 3h" header used on every comment.
func Byline(author string, at time.Time) Line { return BylineIn(author, at, Magenta) }

// BylineIn is a Byline with the author in a given colour.
func BylineIn(author string, at time.Time, c color.Color) Line {
	return L(S("@"+author, FgS(c).Bold(true)), S(" · "+Ago(at), Dim))
}

// Drop removes the first n cells (horizontal scroll).
func (l Line) Drop(n int) Line {
	if n <= 0 {
		return l
	}
	var out Line
	for _, s := range l {
		w := ansi.StringWidth(s.Text)
		if n >= w {
			n -= w
			continue
		}
		out = append(out, S(ansi.Cut(s.Text, n, w), s.Style))
		n = 0
	}
	return out
}

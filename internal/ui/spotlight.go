package ui

import (
	"image"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"
)

// Spotlight dims everything on c but keep, so what's in it stands out: the
// colours there go most of the way to the background. Nothing moves, and
// what's dimmed can still be read. Links go from what's dimmed, so the
// moving background (see package backdrop), which shows through cells
// marked with one, stays behind it.
func Spotlight(c *lipgloss.Canvas, keep image.Rectangle) {
	p := palette.Load()
	for y := range c.Height() {
		for x := range c.Width() {
			if image.Pt(x, y).In(keep) {
				continue
			}
			cell := c.CellAt(x, y)
			if cell == nil {
				continue
			}
			cell.Style.Fg = toward(mixable(cell.Style.Fg, p.fg, p), p.bg, 0.62)
			cell.Style.Bg = toward(mixable(cell.Style.Bg, p.bg, p), p.bg, 0.5)
			cell.Link = uv.Link{}
			c.SetCell(x, y, cell)
		}
	}
}

// Shadow darkens r on c, as a card's shadow on what's behind it.
func Shadow(c *lipgloss.Canvas, r image.Rectangle) {
	p := palette.Load()
	dark := p.bg.BlendRgb(colorful.Color{}, 0.35).Clamped()
	r = r.Intersect(image.Rect(0, 0, c.Width(), c.Height()))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if cell := c.CellAt(x, y); cell != nil {
				cell.Style.Fg = toward(mixable(cell.Style.Fg, p.fg, p), dark, 0.6)
				cell.Style.Bg, cell.Link = dark, uv.Link{}
				c.SetCell(x, y, cell)
			}
		}
	}
}

// Find is where on screen the layers whose IDs start with prefix are, all
// of them together: "card" is every card#n. ok is false if there are none.
func Find(c *lipgloss.Compositor, w, h int, prefix string) (r image.Rectangle, ok bool) {
	if c == nil || prefix == "" {
		return r, false
	}
	for y := range h {
		for x := 0; x < w; x++ {
			hit := c.Hit(x, y)
			if !strings.HasPrefix(hit.ID(), prefix) {
				continue
			}
			b := hit.Bounds()
			if !ok {
				r, ok = b, true
			} else {
				r = r.Union(b)
			}
			x = max(x, b.Max.X-1) // the rest of it is known
		}
	}
	return r.Intersect(image.Rect(0, 0, w, h)), ok
}

// mixable is c as a colour to mix: the terminal's own for its ANSI colours,
// and def for none.
func mixable(c color.Color, def colorful.Color, p *pal) colorful.Color {
	switch c := c.(type) {
	case nil, lipgloss.NoColor:
		return def
	case ansi.BasicColor:
		if int(c) < len(p.ansi) {
			return p.ansi[c]
		}
	}
	if m, ok := colorful.MakeColor(c); ok {
		return m
	}
	return def
}

func toward(c, to colorful.Color, by float64) color.Color { return c.BlendRgb(to, by).Clamped() }

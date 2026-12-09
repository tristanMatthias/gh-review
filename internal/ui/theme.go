// Package ui is the design system: palette, status badges, styled text
// segments, declarative keymaps, mouse zones and shared widgets.
package ui

import (
	"image/color"
	"sync/atomic"

	"charm.land/lipgloss/v2"
	"github.com/lucasb-eyer/go-colorful"
)

// The palette comes from the terminal, so gh-review looks at home in any
// theme, light or dark:
//
//   - accents are the terminal's own ANSI colours (red, green, blue…), and
//     text is its default foreground;
//   - greys and tinted backgrounds (selection, added and deleted lines) are
//     mixed from the terminal's background colour, which is asked for at
//     start (see SetBackground). Until it answers, or if it never does, the
//     background is taken to be Tokyo Night's.
var (
	Fg      color.Color = lipgloss.NoColor{}
	Blue                = lipgloss.Blue
	Cyan                = lipgloss.Cyan
	Magenta             = lipgloss.Magenta
	Yellow              = lipgloss.Yellow
	Green               = lipgloss.Green
	Red                 = lipgloss.Red
	Teal                = lipgloss.Cyan
	Orange              = lipgloss.BrightRed

	Bg       = tone(0, nil)        // the background itself, for text on coloured badges
	BgDark   = tone(-0.03, nil)    // bars
	BgRaised = tone(0.05, nil)     // headers, the cursor line
	BgSelect = tone(0.18, blueish) // the selected item
	BgCursor = tone(0.25, blueish)
	FgDim    = tone(0.85, nil) // secondary text
	Muted    = tone(0.68, nil) // tertiary text, at least 4.5:1 against the background
	Border   = tone(0.25, nil)

	AddBg     = tone(0.13, greenish)
	AddGutter = tone(0.24, greenish)
	DelBg     = tone(0.13, reddish)
	DelGutter = tone(0.24, reddish)
	HunkBg    = tone(0.12, blueish)
)

// Tints, a dark and a light version of each: mixing a dark background with
// a pale colour gives a muddy tint, so each side gets its own.
var (
	blueish  = &[2]colorful.Color{hex("#7aa2f7"), hex("#2e7de9")}
	greenish = &[2]colorful.Color{hex("#9ece6a"), hex("#4f9a3c")}
	reddish  = &[2]colorful.Color{hex("#f7768e"), hex("#d0354d")}
)

// A Tone is a colour mixed from the terminal's background: towards a tint
// (or, without one, towards the text colour) by Mix. It is worked out each
// time it's drawn, so styles made before the terminal answered still follow
// it. Negative Mix goes the other way: darker on a dark background.
type Tone struct {
	Mix  float64
	tint *[2]colorful.Color
}

func tone(mix float64, tint *[2]colorful.Color) *Tone { return &Tone{mix, tint} }

func (t *Tone) RGBA() (r, g, b, a uint32) { return t.Color().RGBA() }

// Color is the tone against the current background.
func (t *Tone) Color() colorful.Color {
	p := palette.Load()
	to := p.fg
	if t.tint != nil {
		to = t.tint[map[bool]int{true: 0, false: 1}[p.dark]]
	}
	if t.Mix < 0 {
		to = p.away
	}
	return p.bg.BlendRgb(to, abs(t.Mix)).Clamped()
}

type pal struct {
	bg, fg, away colorful.Color
	dark         bool
}

var palette atomic.Pointer[pal]

// ThemeVersion changes whenever the palette does, for caches of rendered text.
var ThemeVersion atomic.Int64

func init() { SetBackground(hex("#1a1b26")) }

// SetBackground mixes the palette from the terminal's background colour.
// The text colour is assumed to be its opposite: near white on dark, near
// black on light.
func SetBackground(c color.Color) {
	bg, ok := colorful.MakeColor(c)
	if !ok {
		return
	}
	_, _, l := bg.Hsl()
	p := &pal{bg: bg, dark: l < 0.5, fg: hex("#c0caf5"), away: hex("#000000")}
	if !p.dark {
		p.fg, p.away = hex("#1a1b26"), hex("#ffffff")
	}
	palette.Store(p)
	ThemeVersion.Add(1)
}

// Dark reports whether the terminal's background is dark.
func Dark() bool { return palette.Load().dark }

func hex(s string) colorful.Color { c, _ := colorful.Hex(s); return c }

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func FgS(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

var (
	Plain  = FgS(Fg)
	Dim    = FgS(Muted)
	Soft   = FgS(FgDim)
	Bold   = Plain.Bold(true)
	Accent = FgS(Blue).Bold(true)
	Title  = FgS(Fg).Bold(true)
)

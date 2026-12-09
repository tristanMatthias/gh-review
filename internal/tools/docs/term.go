package main

import (
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/rivo/uniseg"
)

// The terminal grid that frames are drawn on: every character sits in its
// cell, whatever the viewer's font, so borders and columns line up even
// after emoji (which fonts draw at their own width).
const (
	cellW    = 8.4 // a 14px monospace advance
	cellH    = 18.0
	fontSize = 14.0
	pad      = 16.0
	fgColor  = "#c0caf5"
	bgColor  = "#1a1b26"
	fontList = `'JetBrains Mono', 'SF Mono', ui-monospace, Menlo, Consolas, 'DejaVu Sans Mono', monospace`
)

// ansiColors are the 16 basic colours, as Tokyo Night draws them.
var ansiColors = [16]string{
	"#15161e", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6",
	"#414868", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#c0caf5",
}

type style struct {
	fg, bg                                      string
	bold, faint, italic, underline, strike, rev bool
}

type cell struct {
	text  string // a grapheme; "" for the second half of a wide one
	width int
	st    style
}

// svgFrame draws a frame of terminal output (text with ANSI colour codes)
// as an SVG, cell by cell.
func svgFrame(out string) string {
	grid := parse(out)
	cols := 0
	for _, row := range grid {
		cols = max(cols, len(row))
	}
	w, h := float64(cols)*cellW+2*pad, float64(len(grid))*cellH+2*pad
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f">`, w, h, w, h)
	fmt.Fprintf(&b, "\n"+`<rect width="100%%" height="100%%" fill="%s"/>`+"\n", bgColor)
	b.WriteString(body(grid))
	b.WriteString("</svg>\n")
	return b.String()
}

// body is a frame's backgrounds and text, without the <svg> around it.
func body(grid [][]cell) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<g font-family="%s" font-size="%.0f" xml:space="preserve">`+"\n", html.EscapeString(fontList), fontSize)
	for y, row := range grid {
		// backgrounds, merged into runs
		for x := 0; x < len(row); {
			bg := row[x].bg()
			end := x + 1
			for end < len(row) && row[end].bg() == bg {
				end++
			}
			if bg != "" {
				fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.0f" fill="%s"/>`, pad+float64(x)*cellW, pad+float64(y)*cellH, float64(end-x)*cellW, cellH, bg)
			}
			x = end
		}
		// text, in runs of one style; wide graphemes stand alone in their cells
		for x := 0; x < len(row); {
			c := row[x]
			if strings.TrimSpace(c.text) == "" && !c.st.underline && !c.st.strike {
				x++
				continue
			}
			end, text := x+1, c.text
			if c.width == 1 {
				for end < len(row) && row[end].width == 1 && row[end].st == c.st {
					text += row[end].text
					end++
				}
				text = strings.TrimRight(text, " ")
			}
			n := uniseg.StringWidth(text)
			fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" textLength="%.1f" lengthAdjust="spacingAndGlyphs"%s>%s</text>`,
				pad+float64(x)*cellW, pad+float64(y)*cellH+cellH*0.75, float64(n)*cellW, attrs(c.st), html.EscapeString(text))
			x += max(end-x, c.width)
		}
		b.WriteString("\n")
	}
	b.WriteString("</g>\n")
	return b.String()
}

func (c cell) bg() string {
	if c.st.rev {
		return cmpOr(c.st.fg, fgColor)
	}
	return c.st.bg
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func attrs(st style) string {
	fg := cmpOr(st.fg, fgColor)
	if st.rev {
		fg = cmpOr(st.bg, bgColor)
	}
	a := ` fill="` + fg + `"`
	if st.bold {
		a += ` font-weight="bold"`
	}
	if st.faint {
		a += ` opacity="0.6"`
	}
	if st.italic {
		a += ` font-style="italic"`
	}
	switch {
	case st.underline && st.strike:
		a += ` text-decoration="underline line-through"`
	case st.underline:
		a += ` text-decoration="underline"`
	case st.strike:
		a += ` text-decoration="line-through"`
	}
	return a
}

// parse reads text with ANSI escape codes into rows of cells. Only colour
// and style codes (SGR) matter for a still frame; others are skipped.
func parse(s string) [][]cell {
	var grid [][]cell
	var row []cell
	var st style
	for len(s) > 0 {
		switch {
		case s[0] == '\n':
			grid, row = append(grid, row), nil
			s = s[1:]
		case s[0] == '\r':
			s = s[1:]
		case strings.HasPrefix(s, "\x1b["):
			end := 2
			for end < len(s) && (s[end] < 0x40 || s[end] > 0x7e) {
				end++
			}
			if end < len(s) && s[end] == 'm' {
				sgr(&st, s[2:end])
			}
			s = s[min(end+1, len(s)):]
		case strings.HasPrefix(s, "\x1b]"): // OSC, e.g. a hyperlink: up to BEL or ST
			end := strings.IndexAny(s, "\x07")
			if st := strings.Index(s, "\x1b\\"); st >= 0 && (end < 0 || st < end) {
				end = st + 1
			}
			if end < 0 {
				end = len(s) - 1
			}
			s = s[end+1:]
		case s[0] == 0x1b:
			s = s[min(2, len(s)):]
		default:
			g, rest, w, _ := uniseg.FirstGraphemeClusterInString(s, -1)
			s = rest
			if w == 0 {
				if len(row) > 0 {
					row[len(row)-1].text += g
				}
				continue
			}
			row = append(row, cell{text: g, width: w, st: st})
			for range w - 1 {
				row = append(row, cell{width: 0, st: st})
			}
		}
	}
	if len(row) > 0 {
		grid = append(grid, row)
	}
	return grid
}

// sgr applies "Select Graphic Rendition" parameters, e.g. "1;38;2;122;162;247".
func sgr(st *style, params string) {
	if params == "" {
		*st = style{}
		return
	}
	p := strings.FieldsFunc(params, func(r rune) bool { return r == ';' || r == ':' })
	num := func(i int) int {
		if i >= len(p) {
			return 0
		}
		n, _ := strconv.Atoi(p[i])
		return n
	}
	for i := 0; i < len(p); i++ {
		switch n := num(i); {
		case n == 0:
			*st = style{}
		case n == 1:
			st.bold = true
		case n == 2:
			st.faint = true
		case n == 3:
			st.italic = true
		case n == 4:
			st.underline = true
		case n == 7:
			st.rev = true
		case n == 9:
			st.strike = true
		case n == 22:
			st.bold, st.faint = false, false
		case n == 23:
			st.italic = false
		case n == 24:
			st.underline = false
		case n == 27:
			st.rev = false
		case n == 29:
			st.strike = false
		case n >= 30 && n <= 37:
			st.fg = ansiColors[n-30]
		case n >= 90 && n <= 97:
			st.fg = ansiColors[n-90+8]
		case n == 39:
			st.fg = ""
		case n >= 40 && n <= 47:
			st.bg = ansiColors[n-40]
		case n >= 100 && n <= 107:
			st.bg = ansiColors[n-100+8]
		case n == 49:
			st.bg = ""
		case n == 38 || n == 48:
			var c string
			switch num(i + 1) {
			case 2:
				c = fmt.Sprintf("#%02x%02x%02x", num(i+2), num(i+3), num(i+4))
				i += 4
			case 5:
				c = xterm(num(i + 2))
				i += 2
			}
			if n == 38 {
				st.fg = c
			} else {
				st.bg = c
			}
		}
	}
}

// xterm is a 256-colour palette entry.
func xterm(n int) string {
	switch {
	case n < 16:
		return ansiColors[n]
	case n < 232:
		n -= 16
		lv := func(v int) int {
			if v == 0 {
				return 0
			}
			return 55 + v*40
		}
		return fmt.Sprintf("#%02x%02x%02x", lv(n/36), lv(n/6%6), lv(n%6))
	default:
		g := 8 + (n-232)*10
		return fmt.Sprintf("#%02x%02x%02x", g, g, g)
	}
}

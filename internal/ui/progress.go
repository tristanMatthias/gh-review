package ui

import (
	"fmt"
	"image/color"
	"strings"
)

// Part is a share of a progress bar: n of the total, in a colour.
type Part struct {
	N     int
	Color color.Color
	Label string
}

// Progress is a bar w wide split between parts in order; the last part is
// what's left, drawn lighter.
func Progress(parts []Part, w int) Line {
	total := 0
	for _, p := range parts {
		total += p.N
	}
	var l Line
	at, sum := 0, 0
	for i, p := range parts {
		sum += p.N
		end := w
		if total > 0 && i < len(parts)-1 {
			end = (w*sum + total/2) / total
		}
		glyph := "█"
		if i == len(parts)-1 {
			glyph = "░"
		}
		l = append(l, S(strings.Repeat(glyph, max(0, end-at)), FgS(p.Color)))
		at = max(at, end)
	}
	return l
}

// Legend names a bar's parts: "● 3 to do   ● 5 viewed".
func Legend(parts []Part) Line {
	var l Line
	for i, p := range parts {
		if i > 0 {
			l = append(l, S("   ", Dim))
		}
		l = append(l, S("● ", FgS(p.Color)), S(fmt.Sprint(p.N), Bold), S(" "+p.Label, Soft))
	}
	return l
}

// Metric is a number in a coloured block, over what it counts: the
// activity's "13 to do", the checks' "2 failing".
type Metric struct {
	Value, Label string
	Color        color.Color
}

func (m Metric) Width() int { return max(len([]rune(m.Value)), len([]rune(m.Label))) + 4 }

// Lines is the block, two lines tall.
func (m Metric) Lines() [2]string {
	w := m.Width()
	centre := func(t string, st Line) string {
		pad := (w - st.Width()) / 2
		return append(L(Gap(pad)), st...).Render(w, m.Color)
	}
	return [2]string{
		centre(m.Value, L(S(m.Value, FgS(Bg).Bold(true)))),
		centre(m.Label, L(S(m.Label, FgS(Bg)))),
	}
}

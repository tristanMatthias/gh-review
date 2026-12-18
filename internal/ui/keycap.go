package ui

import (
	"image/color"
	"strings"
)

// Keycaps are keys to press, drawn as caps three lines tall in c: the
// face like a Badge's Pill, with a rim round it. Between them, sep.
func Keycaps(labels []string, sep string, c color.Color) [3]Line {
	rim, face := FgS(c), FgS(Bg).Background(c).Bold(true)
	var out [3]Line
	for i, label := range labels {
		if i > 0 {
			gap := Gap(L(S(sep, Dim)).Width())
			out[0], out[1], out[2] = append(out[0], gap), append(out[1], S(sep, Dim)), append(out[2], gap)
		}
		name := " " + label + " "
		w := L(S(name, face)).Width()
		out[0] = append(out[0], S("▗"+strings.Repeat("▄", w)+"▖", rim))
		out[1] = append(out[1], S("▐", rim), S(name, face), S("▌", rim))
		out[2] = append(out[2], S("▝"+strings.Repeat("▀", w)+"▘", rim))
	}
	return out
}

package ui

import (
	"math"
	"time"
)

// How long a swell, and the smaller one riding on it, take to pass a cell.
const (
	mergeSwell  = 1600 * time.Millisecond
	mergeRipple = 2300 * time.Millisecond
)

// mergeMouth is how many cells wide the branch's way into the base is.
const mergeMouth = 3

// Merging is a branch on its way into another, for as long as that takes:
// two glass pipes with water in them, the branch's flowing up into the
// base's, which is calm before they join and runs full after. done drains
// the branch and turns the base a still green. Five lines, w wide.
//
//	────────────────────────────────
//	∼∼∼∼∼∼∼∼∼∼∼∼∼∼∼≈≋≋≈≈∼∼≈≈≋≋≈≈∼∼≈≈
//	────────────────≈≋┬─────────────
//	∼∼≈≈≋≋≈≈∼∼≈≈≋≋≈≈≋≋│
//	──────────────────╯
func Merging(w int, done bool) []Line {
	animating.Store(true)
	pal, now := palette.Load(), Now()
	w = max(12, w)
	end := w/2 + 1 // the branch's end wall
	mouth := end - mergeMouth

	swell, ripple := phase(now, mergeSwell), phase(now, mergeRipple)
	// water is one cell of it, at cells along the way it flows; force is how
	// hard it's running, 0 to 1.
	water := func(at int, force float64) Seg {
		d := float64(at)
		h := 0.5 + 0.34*math.Sin(2*math.Pi*(d/13-swell)) + 0.16*math.Sin(2*math.Pi*(d/7-ripple))
		h *= 0.3 + 0.7*force
		glyph := "∼"
		switch {
		case h > 0.66:
			glyph = "≋"
		case h > 0.36:
			glyph = "≈"
		}
		deep, crest := pal.ansi[4], pal.ansi[6]
		if done {
			deep, crest = pal.ansi[2], pal.ansi[2]
		}
		body := pal.bg.BlendLab(deep, 0.14+0.16*h).Clamped()
		c := deep.BlendLab(pal.bg, 0.45*(1-h)).BlendLab(crest, h).BlendLab(pal.fg, 0.3*h*h).Clamped()
		return S(glyph, FgS(c).Background(body))
	}
	glass := func(glyph string) Seg { return S(glyph, FgS(Border)) }

	out := make([]Line, 5)
	for x := range w {
		out[0] = append(out[0], glass("─"))
		out[4] = append(out[4], at(x, end, glass("─"), glass("╯")))

		// The base: calm up to the mouth, then the branch's water comes in.
		force := min(1, max(0, float64(x-mouth+1)/mergeMouth))
		if done {
			force = 0
		}
		out[1] = append(out[1], water(x+2, force))

		switch { // the wall between them, open at the mouth
		case x >= mouth && x < end && !done:
			out[2] = append(out[2], water(x+1, 1))
		case x >= mouth && x < end:
			out[2] = append(out[2], Gap(1))
		case x == end:
			out[2] = append(out[2], glass("┬"))
		default:
			out[2] = append(out[2], glass("─"))
		}

		branch := Gap(1)
		if !done {
			branch = water(x, 1)
		}
		out[3] = append(out[3], at(x, end, branch, glass("│")))
	}
	return out
}

// at is before up to end, wall on it, and nothing after.
func at(x, end int, before, wall Seg) Seg {
	switch {
	case x < end:
		return before
	case x == end:
		return wall
	}
	return Gap(1)
}

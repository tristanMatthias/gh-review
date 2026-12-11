package ui

import (
	"math"
	"time"

	"github.com/lucasb-eyer/go-colorful"
)

// mergeStep is how long a commit takes to move one cell.
const mergeStep = 45 * time.Millisecond

// Merging is a branch on its way into another, for as long as that takes:
// its commits run along the lower track, climb, and stream off down the
// upper one in a rainbow. done lights both up, all in. Five lines, w wide.
//
//	main    ●━━━━━━━━━━━━┳━━●━━━━●━━━━●━━▶
//	                     ┃
//	branch  ━●━━━━●━━━━●━┛
func Merging(w int, done bool) []Line {
	animating.Store(true)
	pal, now := palette.Load(), Now()
	w = max(12, w)
	bend := w / 2
	const gap = 5 // cells between commits
	at := int(now.UnixMilli() / mergeStep.Milliseconds())

	type cell struct{ x, y int }
	var path []cell // the way a commit goes
	for x := range bend {
		path = append(path, cell{x, 2})
	}
	path = append(path, cell{bend, 2}, cell{bend, 1})
	for x := bend; x < w-1; x++ {
		path = append(path, cell{x, 0})
	}

	track := func(glyph string) Seg { return S(glyph, FgS(Border)) }
	glow := func(i int, c colorful.Color) Seg { // the green runs along once it's in
		lit := 0.5 + 0.5*math.Sin(2*math.Pi*(phase(now, pipPulse)-float64(i)/float64(w)))
		return S("━", FgS(c.BlendLab(pal.fg, 0.35*lit).Clamped()))
	}
	grid := [3][]Seg{}
	for y := range grid {
		grid[y] = make([]Seg, w)
		for x := range grid[y] {
			grid[y][x] = Gap(1)
		}
	}
	green := pal.ansi[2]
	for x := range w {
		grid[0][x] = track("━")
		if done {
			grid[0][x] = glow(x, green)
		}
	}
	for x := range bend {
		grid[2][x] = track("━")
	}
	grid[0][bend], grid[1][bend], grid[2][bend] = track("┳"), track("┃"), track("┛")
	grid[0][w-1] = track("▶")
	if done {
		grid[0][w-1] = S("▶", FgS(Green))
	}
	for i, p := range path {
		if d := ((i-at)%gap + gap) % gap; d == 0 {
			c := rainbow(pal, float64(i)/float64(len(path))+phase(now, pipCycle))
			if done && p.y > 0 { // all through
				continue
			}
			grid[p.y][p.x] = S("●", FgS(c).Bold(true))
		}
	}
	out := []Line{{}, nil, nil, nil, {}}
	for y := range grid {
		out[y+1] = Line(grid[y])
	}
	return out
}

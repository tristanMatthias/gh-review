package ui

import (
	"math"
	"time"

	"github.com/lucasb-eyer/go-colorful"
)

// Pips is a level as a row of circles: "● ● ◑ ○ ○". They change colour
// together as it climbs, the next fills in quarters on the way, a new
// level flashes, and the highest pulses through the rainbow for as long
// as it lasts.
type Pips struct {
	Level, Of int
	Next      float64   // how far to the next level, 0–1
	Up        time.Time // when Level last rose, for the flash
}

const (
	pipFlash = 600 * time.Millisecond
	pipCycle = 2400 * time.Millisecond // once round the rainbow
	pipPulse = 1200 * time.Millisecond // a breath
)

// The terminal's own colours: the levels on the way up, and the rainbow.
var (
	pipLevels  = []int{4, 6, 2, 3, 1} // blue, cyan, green, yellow, red
	pipRainbow = []int{1, 3, 2, 6, 4, 5}
)

// Line is the circles, a space between.
func (p Pips) Line() Line {
	pal, now := palette.Load(), Now()
	top := p.Level >= p.Of
	c := pal.ansi[pipLevels[min(max(0, p.Level-1), len(pipLevels)-1)]]
	flash := 0.0
	if gone := now.Sub(p.Up); gone >= 0 && gone < pipFlash {
		flash = 1 - float64(gone)/float64(pipFlash)
	}
	if top || flash > 0 {
		animating.Store(true)
	}
	var l Line
	for i := range p.Of {
		if i > 0 {
			l = append(l, Gap(1))
		}
		switch {
		case i < p.Level && top:
			turn := phase(now, pipCycle) - float64(i)/float64(p.Of+1)
			breath := 0.5 + 0.5*math.Sin(2*math.Pi*(phase(now, pipPulse)-float64(i)/float64(2*p.Of)))
			col := rainbow(pal, turn).BlendLab(pal.bg, 0.2*(1-breath)).BlendLab(pal.fg, 0.6*flash)
			l = append(l, S("●", FgS(col.Clamped()).Bold(true)))
		case i < p.Level:
			lit := 0.0
			if i == p.Level-1 { // the one just won
				lit = flash
			}
			l = append(l, S("●", FgS(c.BlendLab(pal.fg, 0.8*lit).Clamped())))
		case i == p.Level && p.Next >= 0.25:
			l = append(l, S([]string{"◔", "◑", "◕"}[min(2, int(p.Next*4)-1)], FgS(c)))
		default:
			l = append(l, S("○", Dim))
		}
	}
	return l
}

// phase is how far through a cycle now is, 0–1.
func phase(now time.Time, every time.Duration) float64 {
	return float64(now.UnixNano()%int64(every)) / float64(every)
}

// rainbow is the colour t of the way round, any t.
func rainbow(p *pal, t float64) colorful.Color {
	t = (t - math.Floor(t)) * float64(len(pipRainbow))
	i := int(t) % len(pipRainbow)
	return p.ansi[pipRainbow[i]].BlendHcl(p.ansi[pipRainbow[(i+1)%len(pipRainbow)]], t-math.Floor(t)).Clamped()
}

package ui

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lucasb-eyer/go-colorful"
)

// Ocean is a faint sea seen from above, a watermark behind a screen: a
// few layers of sharp-crested waves rolling under a fixed camera, lit by
// a sun or moon that follows the time of day.
//
// Each cell is two pixels (▀: its top in the foreground colour, its
// bottom in the background), shades are a handful of steps so runs of
// cells share a style, and a frame is only worked out again every
// oceanEvery: everything else is the cached one.
type Ocean struct {
	Strength float64 // how far from the background towards the sea, 0–1

	mu    sync.Mutex
	w, h  int
	at    time.Time
	frame string
}

const (
	oceanEvery  = 120 * time.Millisecond
	oceanLevels = 12 // shades of water
)

// wave is one train of waves: its direction, length, speed and height.
type wave struct{ dx, dz, k, speed, amp float64 }

var waves = func() []wave {
	var out []wave
	dirs := [][2]float64{{1, 0.35}, {-0.45, 1}, {0.8, -0.6}, {0.15, 1}}
	k, amp := 2*math.Pi/46, 1.0 // the longest swell: 46 pixels
	for _, d := range dirs {
		n := math.Hypot(d[0], d[1])
		out = append(out, wave{d[0] / n, d[1] / n, k, 1.6 * math.Sqrt(k), amp})
		k, amp = k*1.9, amp*0.5
	}
	return out
}()

// height is the sea at pixel x, z at time t: each wave rounded in the
// troughs and pointed at the crests, as real ones are.
func height(x, z, t float64) float64 {
	h := 0.0
	for _, w := range waves {
		p := (w.dx*x+w.dz*z)*w.k + t*w.speed
		c := 1 - math.Abs(math.Sin(p))
		r := math.Abs(math.Cos(p))
		c += (r - c) * c // soften the cusp a little
		h += w.amp * c * c
	}
	return h
}

// light is the time of day's: the water's colours and where the light is.
type light struct {
	deep, shallow, glint colorful.Color
	sun                  [3]float64 // direction towards it
}

func lightAt(hour int) light {
	p := palette.Load()
	bg, fg, a := p.bg, p.fg, p.ansi
	mix := func(c colorful.Color, to int, f float64) colorful.Color { return c.BlendLab(a[to], f).Clamped() }
	switch { // from the terminal's own colours: 1 red, 3 yellow, 4 blue, 5 magenta, 6 cyan
	case hour < 5 || hour >= 21: // night: moonlight
		return light{mix(bg, 4, 0.25), mix(bg, 4, 0.55), fg, [3]float64{0.3, 0.8, -0.5}}
	case hour < 8: // dawn
		return light{mix(bg, 4, 0.3), mix(bg, 5, 0.5), mix(fg, 1, 0.3), [3]float64{-0.7, 0.4, -0.6}}
	case hour < 17: // day
		return light{mix(bg, 4, 0.45), mix(bg, 6, 0.65), fg, [3]float64{0.2, 0.9, -0.4}}
	default: // sunset
		return light{mix(bg, 5, 0.3), mix(bg, 1, 0.45), mix(fg, 3, 0.6), [3]float64{0.8, 0.35, -0.5}}
	}
}

// View is the sea w×h cells at the current time, from the cache if it's
// fresh. Drawing it keeps the app animating.
func (o *Ocean) View(w, h int) string {
	animating.Store(true)
	o.mu.Lock()
	defer o.mu.Unlock()
	now := Now()
	if o.frame != "" && o.w == w && o.h == h && now.Sub(o.at) < oceanEvery && !now.Before(o.at) {
		return o.frame
	}
	o.w, o.h, o.at = w, h, now
	o.frame = o.render(w, h, float64(now.UnixMilli()%3_600_000)/1000, now.Hour())
	return o.frame
}

func (o *Ocean) render(w, h int, t float64, hour int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	l := lightAt(hour)
	bg := palette.Load().bg
	strength := o.Strength
	if strength == 0 {
		strength = 0.15
	}
	// the shades, blended into the background
	var shades [oceanLevels + 1]string
	for i := range shades {
		s := float64(i) / oceanLevels
		var c colorful.Color
		if s < 0.75 {
			c = l.deep.BlendLab(l.shallow, s/0.75)
		} else {
			c = l.shallow.BlendLab(l.glint, (s-0.75)/0.25)
		}
		shades[i] = bg.BlendLab(c, strength).Clamped().Hex()[1:]
	}
	sgr := func(hex string, fg bool) string {
		r, g, b := hexByte(hex[0:2]), hexByte(hex[2:4]), hexByte(hex[4:6])
		if fg {
			return "38;2;" + r + ";" + g + ";" + b
		}
		return "48;2;" + r + ";" + g + ";" + b
	}
	sx, sy, sz := l.sun[0], l.sun[1], l.sun[2]
	n := math.Sqrt(sx*sx + sy*sy + sz*sz)
	sx, sy, sz = sx/n, sy/n, sz/n

	// shade is one pixel, x across and z down, both in pixels (a cell is
	// one wide and two tall): the height, lit from the side, and a glint
	// where a slope catches the light
	const e = 0.5
	shade := func(x, z float64) int {
		hc := height(x, z, t)
		gx := (height(x+e, z, t) - hc) / e
		gz := (height(x, z+e, t) - hc) / e
		nx, ny, nz := -gx*6, 1.0, -gz*6
		nn := math.Sqrt(nx*nx + ny*ny + nz*nz)
		nx, ny, nz = nx/nn, ny/nn, nz/nn
		diffuse := max(0, nx*sx+ny*sy+nz*sz)
		rdot := 2*diffuse*ny - sy // the light reflected straight up, at the camera
		spec := math.Pow(max(0, rdot), 24)
		v := 0.1 + 0.45*hc/1.9 + 0.3*diffuse + 0.35*spec
		return max(0, min(oceanLevels, int(v*oceanLevels)))
	}

	var b strings.Builder
	b.Grow(w * h * 8)
	for row := range h {
		lastT, lastB := -1, -1
		for col := range w {
			x := float64(col)
			top := shade(x, float64(row*2))
			bot := shade(x, float64(row*2+1))
			if top != lastT || bot != lastB {
				b.WriteString("\x1b[" + sgr(shades[top], true) + ";" + sgr(shades[bot], false) + "m")
				lastT, lastB = top, bot
			}
			b.WriteString("▀")
		}
		b.WriteString("\x1b[0m")
		if row < h-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// hexByte is a two-digit hex number in decimal, for an SGR sequence.
func hexByte(h string) string {
	v := 0
	for _, c := range h {
		v *= 16
		switch {
		case c >= '0' && c <= '9':
			v += int(c - '0')
		case c >= 'a' && c <= 'f':
			v += int(c-'a') + 10
		}
	}
	return itoa[v]
}

var itoa = func() (t [256]string) {
	for i := range t {
		t[i] = strconv.Itoa(i)
	}
	return
}()

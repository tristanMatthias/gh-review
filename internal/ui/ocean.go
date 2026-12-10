package ui

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lucasb-eyer/go-colorful"
)

// Ocean is a sea behind a screen, a watermark: a camera hangs over it,
// looking down at 45°, and each pixel's ray meets a surface of many waves
// pushing one another about, lit by a sky and a sun (or moon) that follow
// the time of day, in the terminal's own colours.
//
// A cell is two pixels (▀: its top in the foreground colour, its bottom
// in the background). A frame is worked out at most every oceanEvery and
// cached between; far pixels sum fewer waves, and normals come from
// neighbouring pixels' heights rather than more samples.
type Ocean struct {
	Strength float64 // how far from the background towards the sea, 0–1

	mu    sync.Mutex
	w, h  int
	at    time.Time
	frame string
}

const oceanEvery = 180 * time.Millisecond

// View is the sea w×h cells now, from the cache if it's fresh. Drawing
// it keeps the app animating.
func (o *Ocean) View(w, h int) string {
	animating.Store(true)
	o.mu.Lock()
	defer o.mu.Unlock()
	now := Now()
	if o.frame != "" && o.w == w && o.h == h && now.Sub(o.at) < oceanEvery && !now.Before(o.at) {
		return o.frame
	}
	o.w, o.h, o.at = w, h, now
	t := float64(now.UnixMilli()%(24*3_600_000)) / 1000
	o.frame = o.render(w, h, t, now.Hour())
	return o.frame
}

// seaHeight is the surface at x, z at time t, between 0 and 1: waves of
// exp(sin)-1, sharp at the crest and broad in the trough, each in a
// scattered direction, each nudging where the next is sampled by its
// slope so they jostle like real water. iters is how many: fewer far
// away, where the small ones would only alias.
func seaHeight(x, z, t float64, iters int) float64 {
	var sum, weights float64
	freq, weight, speed, angle := 0.9, 1.0, 1.1, 0.0
	for range iters {
		dx, dz := math.Sin(angle), math.Cos(angle)
		s, c := math.Sincos((dx*x+dz*z)*freq + t*speed)
		wave := math.Exp(s - 1)
		slope := wave * c
		sum += wave * weight
		weights += weight
		x -= dx * slope * weight * 0.38 / freq // the drag
		z -= dz * slope * weight * 0.38 / freq
		weight *= 0.8
		freq *= 1.18
		speed *= 1.07
		angle += 1232.399963 // a scatter of directions that never lines up
	}
	return sum / weights
}

// sea is the light of a time of day, in the terminal's colours.
type sea struct {
	zenith, horizon, deep, crest, sun colorful.Color
	sunDir                            [3]float64 // towards it
	sunPower                          float64
}

func seaAt(hour int) sea {
	p := palette.Load()
	bg, fg, a := p.bg, p.fg, p.ansi
	mix := func(c, to colorful.Color, f float64) colorful.Color { return c.BlendLab(to, f).Clamped() }
	// the terminal's 1 red, 2 green, 3 yellow, 4 blue, 5 magenta, 6 cyan
	switch {
	case hour < 5 || hour >= 21: // night, under a moon
		return sea{mix(bg, a[4], 0.15), mix(bg, a[4], 0.4), mix(bg, a[4], 0.12), mix(bg, a[6], 0.35), mix(bg, fg, 0.9), [3]float64{0.25, 0.55, 0.8}, 0.6}
	case hour < 8: // dawn
		return sea{mix(bg, a[4], 0.45), mix(a[5], a[1], 0.35), mix(bg, a[4], 0.3), mix(bg, a[6], 0.5), mix(fg, a[3], 0.4), [3]float64{-0.5, 0.2, 0.85}, 1}
	case hour < 17: // day
		return sea{mix(bg, a[4], 0.75), mix(a[6], fg, 0.5), mix(bg, a[4], 0.45), mix(a[6], a[2], 0.3), fg, [3]float64{0.3, 0.7, 0.65}, 1}
	default: // sunset
		return sea{mix(bg, a[5], 0.45), mix(a[3], a[1], 0.4), mix(bg, a[4], 0.3), mix(bg, a[5], 0.5), mix(a[3], fg, 0.3), [3]float64{0.55, 0.12, 0.85}, 1.3}
	}
}

func (o *Ocean) render(w, h int, t float64, hour int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	pw, ph := w, h*2 // pixels: a cell is one wide, two tall, so they're square
	light := seaAt(hour)
	sx, sy, sz := norm3(light.sunDir[0], light.sunDir[1], light.sunDir[2])
	bg := palette.Load().bg
	strength := o.Strength
	if strength == 0 {
		strength = 0.3
	}

	// the camera: 9 up, pitched 45° down, 55° of view tall
	const camY, depth = 9.0, 1.4 // depth: how tall the waves stand
	pitch := -math.Pi / 4
	tanY := math.Tan(55 * math.Pi / 360)
	tanX := tanY * float64(pw) / float64(ph)
	fy, fz := math.Sin(pitch), math.Cos(pitch)  // forward, in y and z
	uy, uz := math.Cos(pitch), -math.Sin(pitch) // up

	// where each pixel's ray meets the sea, and the height there
	n := pw * ph
	px, pz, dist, ht := make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n)
	vx, vy, vz := make([]float64, n), make([]float64, n), make([]float64, n)
	for j := range ph {
		v := 1 - 2*(float64(j)+0.5)/float64(ph)
		for i := range pw {
			u := 2*(float64(i)+0.5)/float64(pw) - 1
			dx, dy, dz := norm3(u*tanX, fy+v*tanY*uy, fz+v*tanY*uz)
			k := j*pw + i
			d := camY / -dy // every ray here looks down
			x, z := dx*d, dz*d
			iters := max(7, 18-int(d*0.25)) // fewer, smaller waves further off
			px[k], pz[k], dist[k] = x, z, d
			ht[k] = seaHeight(x, z, t, iters) * depth
			vx[k], vy[k], vz[k] = -dx, -dy, -dz // towards the camera
		}
	}

	shade := func(k, i, j int) colorful.Color {
		// the normal, from the neighbouring pixels' points on the surface
		r, d := k+1, k+pw
		if i == pw-1 {
			r = k - 1
		}
		if j == ph-1 {
			d = k - pw
		}
		ax, ay, az := px[r]-px[k], ht[r]-ht[k], pz[r]-pz[k]
		bx, by, bz := px[d]-px[k], ht[d]-ht[k], pz[d]-pz[k]
		nx, ny, nz := norm3(ay*bz-az*by, az*bx-ax*bz, ax*by-ay*bx)
		if ny < 0 {
			nx, ny, nz = -nx, -ny, -nz
		}
		// soften it with distance, where a pixel spans many waves
		f := math.Exp(-dist[k] * 0.012)
		nx, ny, nz = norm3(nx*f, ny+(1-f)*2, nz*f)

		cv := vx[k]*nx + vy[k]*ny + vz[k]*nz
		fresnel := 0.04 + 0.96*math.Pow(1-max(0, cv), 5)
		// the sky in the reflection: brighter towards the horizon
		rx, ry, rz := 2*cv*nx-vx[k], 2*cv*ny-vy[k], 2*cv*nz-vz[k]
		sky := light.horizon.BlendRgb(light.zenith, math.Sqrt(max(0, ry)))
		// the water itself: deep, lighter at the crests where light passes through
		water := light.deep.BlendRgb(light.crest, math.Pow(max(0, ht[k]/depth), 2.2)*0.9)
		// lit from the side: slopes facing the light brighter, away darker
		diffuse := max(0, nx*sx+ny*sy+nz*sz)
		water = scale(water, 0.45+0.9*diffuse)
		c := water.BlendRgb(sky, min(1, fresnel*1.6))
		// the glint
		spec := math.Pow(max(0, rx*sx+ry*sy+rz*sz), 90) * light.sunPower
		c = c.BlendRgb(light.sun, min(1, spec))
		// haze with distance
		c = c.BlendRgb(light.horizon, 1-math.Exp(-dist[k]*0.012))
		return bg.BlendRgb(c.Clamped(), strength)
	}

	var b strings.Builder
	b.Grow(w * h * 40)
	for row := range h {
		last := ""
		for i := range pw {
			top := shade(row*2*pw+i, i, row*2)
			bot := shade((row*2+1)*pw+i, i, row*2+1)
			sgr := "\x1b[38;2;" + sgrRGB(top) + ";48;2;" + sgrRGB(bot) + "m"
			if sgr != last {
				b.WriteString(sgr)
				last = sgr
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

// scale is c brightened (f > 1) or darkened.
func scale(c colorful.Color, f float64) colorful.Color {
	return colorful.Color{R: c.R * f, G: c.G * f, B: c.B * f}.Clamped()
}

func norm3(x, y, z float64) (float64, float64, float64) {
	l := math.Sqrt(x*x + y*y + z*z)
	if l == 0 {
		return 0, 1, 0
	}
	return x / l, y / l, z / l
}

// sgrRGB is a colour as an SGR's "r;g;b", each channel in steps of 2 so
// neighbours more often share one.
func sgrRGB(c colorful.Color) string {
	r, g, b := c.Clamped().RGB255()
	return itoa[r&^1] + ";" + itoa[g&^1] + ";" + itoa[b&^1]
}

var itoa = func() (t [256]string) {
	for i := range t {
		t[i] = strconv.Itoa(i)
	}
	return
}()

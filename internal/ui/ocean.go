package ui

import (
	"math"
	"runtime"
	"strconv"
	"sync"
	"time"
	"unsafe"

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
	On       bool    // showing: it fades in when set, out when not

	fade float64   // 0–1, how far it's faded in
	seen time.Time // when the fade last moved

	mu    sync.Mutex
	w, h  int
	frame string
	busy  bool // a frame is being worked out
	rays  *rays
}

const oceanFade = 600 * time.Millisecond

// OceanStill skips the fade, for screenshots: the sea is there at once.
var OceanStill bool

// View is the latest sea w×h cells, at once: the next frame is worked
// out in the background, on every core, and shows on the redraw after
// it's done. Drawing it keeps the app animating.
func (o *Ocean) View(w, h int) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := Now()
	// ease the fade towards on or off, over oceanFade; the first step of
	// a fade is from now, not from whenever the last one ended
	step := 0.0
	if !o.seen.IsZero() {
		step = max(0, float64(now.Sub(o.seen))/float64(oceanFade))
	}
	o.seen = now
	on := o.On && (Settled() || OceanStill) // not until the terminal's colours are known
	if OceanStill {
		step = 1
	}
	if on {
		o.fade = min(1, o.fade+step)
	} else {
		o.fade = max(0, o.fade-step)
	}
	if o.fade == 0 && !on {
		o.frame, o.seen = "", time.Time{} // gone: nothing to work out
		if o.On {
			animating.Store(true) // waiting on the terminal's colours
		}
		return ""
	}
	if w <= 0 || h <= 0 {
		return ""
	}
	animating.Store(true)
	// fading in eases out: quick, then settling; fading out eases in:
	// lingering, then gone
	shown := 1 - (1-o.fade)*(1-o.fade)*(1-o.fade)
	if !on {
		p := 1 - o.fade
		shown = 1 - p*p*p
	}
	resized := o.w != w || o.h != h
	if resized {
		o.w, o.h = w, h
		o.rays = castRays(w, h*2)
	}
	if !o.busy {
		o.busy = true
		strength := o.Strength
		if strength == 0 {
			strength = 0.3
		}
		r, strength := o.rays, strength*shown
		t := float64(now.UnixMilli()%(24*3_600_000)) / 1000
		hour := now.Hour()
		if resized || o.frame == "" { // nothing to show yet: wait for it
			o.frame = r.render(w, h, t, hour, strength)
			o.busy = false
		} else {
			go func() {
				f := r.render(w, h, t, hour, strength)
				o.mu.Lock()
				if o.rays == r {
					o.frame = f
				}
				o.busy = false
				o.mu.Unlock()
			}()
		}
	}
	return o.frame
}

// seaHeight is the surface at x, z at time t, between 0 and 1: waves of
// exp(sin)-1, sharp at the crest and broad in the trough, each in a
// scattered direction, each nudging where the next is sampled by its
// slope so they jostle like real water. iters is how many: fewer far
// away, where the small ones would only alias.
func seaHeight(x, z, t float64, iters int) float64 {
	var sum float64
	for _, w := range seaWaves[:iters] {
		ph := (w.dx*x+w.dz*z)*w.freq + t*w.speed
		e := &expSin[int(ph*lutScale)&lutMask]
		sum += e[0] * w.weight
		x -= w.dx * e[1] * w.drag
		z -= w.dz * e[1] * w.drag
	}
	return sum / seaWeights[iters]
}

// seaWave is one of the waves, worked out once.
type seaWave struct{ dx, dz, freq, speed, weight, drag float64 }

const (
	lutSize  = 4096
	lutMask  = lutSize - 1
	lutScale = lutSize / (2 * math.Pi)
	maxWaves = 18
)

var (
	// expSin is exp(sin p - 1) and that times cos p, over one turn of p
	expSin = func() (t [lutSize][2]float64) {
		for i := range t {
			s, c := math.Sincos(float64(i) / lutScale)
			t[i] = [2]float64{math.Exp(s - 1), math.Exp(s-1) * c}
		}
		return
	}()
	seaWaves, seaWeights = func() ([]seaWave, []float64) {
		var ws []seaWave
		sums := []float64{1}
		freq, weight, speed, angle, total := 0.9, 1.0, 1.1, 0.0, 0.0
		for range maxWaves {
			ws = append(ws, seaWave{math.Sin(angle), math.Cos(angle), freq, speed, weight, weight * 0.55 / freq})
			total += weight
			sums = append(sums, total)
			weight *= 0.86
			freq *= 1.18
			speed *= 1.07
			angle += 1232.399963 // a scatter of directions that never lines up
		}
		return ws, sums
	}()
)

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

// rays is the fixed camera's view: where each pixel's ray meets the
// flat sea, how far, and how many waves to sum there. The camera never
// moves, so this is worked out once a size.
type rays struct {
	pw, ph           int
	x, z, dist       []float64
	vx, vy, vz, haze []float64
	soft             []float64
	iters            []int
	ht               []float64 // this frame's heights
}

// the camera: camY up, pitched down, 55° of view tall
const (
	camY      = 6.0
	camPitch  = -25 * math.Pi / 180
	waveDepth = 1.8 // how tall the waves stand
)

func castRays(pw, ph int) *rays {
	n := pw * ph
	r := &rays{pw: pw, ph: ph, iters: make([]int, n)}
	for _, p := range []*[]float64{&r.x, &r.z, &r.dist, &r.vx, &r.vy, &r.vz, &r.haze, &r.soft, &r.ht} {
		*p = make([]float64, n)
	}
	tanY := math.Tan(55 * math.Pi / 360)
	tanX := tanY * float64(pw) / float64(ph)
	fy, fz := math.Sin(camPitch), math.Cos(camPitch)  // forward, in y and z
	uy, uz := math.Cos(camPitch), -math.Sin(camPitch) // up
	for j := range ph {
		v := 1 - 2*(float64(j)+0.5)/float64(ph)
		for i := range pw {
			u := 2*(float64(i)+0.5)/float64(pw) - 1
			dx, dy, dz := norm3(u*tanX, fy+v*tanY*uy, fz+v*tanY*uz)
			k := j*pw + i
			d := camY / -min(dy, -0.02) // every ray here looks down
			r.x[k], r.z[k], r.dist[k] = dx*d, dz*d, d
			r.vx[k], r.vy[k], r.vz[k] = -dx, -dy, -dz
			r.iters[k] = max(7, min(maxWaves, 18-int(d*0.25))) // fewer, smaller waves further off
			r.soft[k] = math.Exp(-d * 0.012)
			r.haze[k] = 1 - math.Exp(-d*0.012)
		}
	}
	return r
}

// parallel runs f over rows 0..n-1 on every core.
func parallel(n int, f func(row int)) {
	workers := min(n, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for row := w; row < n; row += workers {
				f(row)
			}
		}()
	}
	wg.Wait()
}

func (r *rays) render(w, h int, t float64, hour int, strength float64) string {
	pw, ph := r.pw, r.ph
	light := seaAt(hour)
	sx, sy, sz := norm3(light.sunDir[0], light.sunDir[1], light.sunDir[2])
	bg := palette.Load().bg
	parallel(ph, func(j int) {
		for k := j * pw; k < (j+1)*pw; k++ {
			r.ht[k] = seaHeight(r.x[k], r.z[k], t, r.iters[k]) * waveDepth
		}
	})
	px, pz, ht := r.x, r.z, r.ht

	shade := func(k, i, j int) colorful.Color {
		// the normal, from the neighbouring pixels' points on the surface
		rt, dn := k+1, k+pw
		if i == pw-1 {
			rt = k - 1
		}
		if j == ph-1 {
			dn = k - pw
		}
		ax, ay, az := px[rt]-px[k], ht[rt]-ht[k], pz[rt]-pz[k]
		bx, by, bz := px[dn]-px[k], ht[dn]-ht[k], pz[dn]-pz[k]
		nx, ny, nz := norm3(ay*bz-az*by, az*bx-ax*bz, ax*by-ay*bx)
		if ny < 0 {
			nx, ny, nz = -nx, -ny, -nz
		}
		// soften it with distance, where a pixel spans many waves
		f := r.soft[k]
		nx, ny, nz = norm3(nx*f, ny+(1-f)*2, nz*f)

		vx, vy, vz := r.vx[k], r.vy[k], r.vz[k]
		cv := vx*nx + vy*ny + vz*nz
		m := 1 - max(0, cv)
		fresnel := 0.04 + 0.96*m*m*m*m*m
		// the sky in the reflection: brighter towards the horizon
		rx, ry, rz := 2*cv*nx-vx, 2*cv*ny-vy, 2*cv*nz-vz
		sky := light.horizon.BlendRgb(light.zenith, math.Sqrt(max(0, ry)))
		// the water itself: deep, lighter at the crests where light passes through
		hc := max(0, ht[k]/waveDepth)
		water := light.deep.BlendRgb(light.crest, hc*hc*0.9)
		// lit from the side: slopes facing the light brighter, away darker
		diffuse := max(0, nx*sx+ny*sy+nz*sz)
		water = scale(water, 0.45+0.9*diffuse)
		c := water.BlendRgb(sky, min(1, fresnel*1.6))
		// the glint
		if g := rx*sx + ry*sy + rz*sz; g > 0.9 {
			c = c.BlendRgb(light.sun, min(1, math.Pow(g, 90)*light.sunPower))
		}
		// haze with distance
		c = c.BlendRgb(light.horizon, r.haze[k])
		return bg.BlendRgb(c, strength)
	}

	// each row into its own slice of bytes, no strings in between: a
	// colour change only when a cell's pair differs from the last's
	lines := make([][]byte, h)
	parallel(h, func(row int) {
		b := make([]byte, 0, pw*24)
		last := uint64(1 << 63)
		for i := range pw {
			top := pack(shade(row*2*pw+i, i, row*2))
			bot := pack(shade((row*2+1)*pw+i, i, row*2+1))
			if pair := top<<32 | bot; pair != last {
				b = append(b, "\x1b[38;2;"...)
				b = appendRGB(b, top)
				b = append(b, ";48;2;"...)
				b = appendRGB(b, bot)
				b = append(b, 'm')
				last = pair
			}
			b = append(b, "▀"...)
		}
		lines[row] = append(b, "\x1b[0m"...)
	})
	n := h
	for _, l := range lines {
		n += len(l)
	}
	out := make([]byte, 0, n)
	for row, l := range lines {
		if row > 0 {
			out = append(out, '\n')
		}
		out = append(out, l...)
	}
	return unsafe.String(unsafe.SliceData(out), len(out))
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

// pack is a colour as 0xRRGGBB, each channel in steps of 2 so
// neighbours more often share one.
func pack(c colorful.Color) uint64 {
	ch := func(v float64) uint64 { return uint64(max(0, min(255, v*255+0.5))) &^ 1 }
	return ch(c.R)<<16 | ch(c.G)<<8 | ch(c.B)
}

// appendRGB is a packed colour as an SGR's "r;g;b".
func appendRGB(b []byte, c uint64) []byte {
	b = append(b, itoa[c>>16&255]...)
	b = append(b, ';')
	b = append(b, itoa[c>>8&255]...)
	b = append(b, ';')
	return append(b, itoa[c&255]...)
}

var itoa = func() (t [256]string) {
	for i := range t {
		t[i] = strconv.Itoa(i)
	}
	return
}()

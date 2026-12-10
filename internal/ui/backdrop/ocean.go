package backdrop

import (
	"math"

	"github.com/lucasb-eyer/go-colorful"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// The ocean: a camera hangs over a sea, looking down at 45°, and each
// pixel's ray meets a surface of many waves pushing one another about, lit
// by a sky and a sun (or moon) that follow the time of day, in the
// terminal's own colours. Far pixels sum fewer waves, and normals come from
// neighbouring pixels' heights rather than more samples.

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
	bg, fg, a := ui.TerminalColors()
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

func newOcean(pw, ph int) painter {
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

// paint is the sea at time t, lit for the hour.
func (r *rays) paint(px []colorful.Color, m moment) {
	t := m.t
	pw, ph := r.pw, r.ph
	light := seaAt(int(m.hour))
	light.sunPower *= 1 + 1.5*swell(m.cheer, 0.6, 4)
	tall := waveDepth * (1 + 0.5*swell(m.nudge, 0.8, 4)) // a card went: a swell
	sx, sy, sz := norm3(light.sunDir[0], light.sunDir[1], light.sunDir[2])
	parallel(ph, func(j int) {
		for k := j * pw; k < (j+1)*pw; k++ {
			r.ht[k] = seaHeight(r.x[k], r.z[k], t, r.iters[k]) * tall
		}
	})
	wx, wz, ht := r.x, r.z, r.ht

	shade := func(k, i, j int) colorful.Color {
		// the normal, from the neighbouring pixels' points on the surface
		rt, dn := k+1, k+pw
		if i == pw-1 {
			rt = max(0, k-1)
		}
		if j == ph-1 {
			dn = max(0, k-pw)
		}
		ax, ay, az := wx[rt]-wx[k], ht[rt]-ht[k], wz[rt]-wz[k]
		bx, by, bz := wx[dn]-wx[k], ht[dn]-ht[k], wz[dn]-wz[k]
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
		hc := max(0, ht[k]/tall)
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
		return c
	}
	parallel(ph, func(j int) {
		for i := range pw {
			px[j*pw+i] = shade(j*pw+i, i, j)
		}
	})
}

package backdrop

import (
	"math"
	"math/rand/v2"
)

// The sky: its light through the day, and its stars by night.

// air is the light at an hour.
type air struct {
	hour                 float64
	zenith, horizon, sun rgb
	shade                rgb     // the light on what the sun doesn't reach
	high                 float64 // the sun's height, as a slope; the moon's, by night
	night                float32
}

// airs are the hours that differ; between them the light is a mix.
var airs = []air{
	{0, rgb{0.006, 0.010, 0.030}, rgb{0.030, 0.045, 0.085}, rgb{0.20, 0.26, 0.38}, rgb{0.020, 0.030, 0.062}, 0.40, 1},
	{4.6, rgb{0.008, 0.014, 0.042}, rgb{0.050, 0.055, 0.110}, rgb{0.18, 0.22, 0.34}, rgb{0.026, 0.034, 0.070}, 0.30, 1},
	{5.6, rgb{0.040, 0.070, 0.190}, rgb{0.75, 0.30, 0.26}, rgb{1.00, 0.32, 0.20}, rgb{0.10, 0.10, 0.20}, 0.03, 0.3},
	{6.8, rgb{0.090, 0.190, 0.420}, rgb{1.25, 0.66, 0.46}, rgb{2.10, 1.00, 0.60}, rgb{0.22, 0.24, 0.40}, 0.09, 0},
	{9, rgb{0.100, 0.270, 0.640}, rgb{0.70, 0.88, 1.05}, rgb{2.10, 1.85, 1.50}, rgb{0.24, 0.36, 0.60}, 0.30, 0},
	{15.5, rgb{0.085, 0.250, 0.640}, rgb{0.68, 0.88, 1.08}, rgb{2.15, 1.95, 1.65}, rgb{0.24, 0.36, 0.60}, 0.34, 0},
	{17.3, rgb{0.090, 0.180, 0.420}, rgb{1.30, 0.74, 0.40}, rgb{2.50, 1.25, 0.55}, rgb{0.22, 0.23, 0.38}, 0.13, 0},
	{18.6, rgb{0.055, 0.080, 0.230}, rgb{1.35, 0.42, 0.20}, rgb{1.90, 0.55, 0.22}, rgb{0.13, 0.11, 0.22}, 0.04, 0.1},
	{19.8, rgb{0.014, 0.024, 0.075}, rgb{0.24, 0.10, 0.16}, rgb{0.30, 0.16, 0.22}, rgb{0.040, 0.045, 0.095}, 0.10, 0.8},
	{21, rgb{0.006, 0.010, 0.030}, rgb{0.030, 0.045, 0.085}, rgb{0.20, 0.26, 0.38}, rgb{0.020, 0.030, 0.062}, 0.40, 1},
	{24, rgb{0.006, 0.010, 0.030}, rgb{0.030, 0.045, 0.085}, rgb{0.20, 0.26, 0.38}, rgb{0.020, 0.030, 0.062}, 0.40, 1},
}

func airAt(hour float64) air {
	for i := 1; i < len(airs); i++ {
		a, b := airs[i-1], airs[i]
		if hour > b.hour {
			continue
		}
		f := smooth(a.hour, b.hour, hour)
		g := float32(f)
		return air{hour, mix(a.zenith, b.zenith, g), mix(a.horizon, b.horizon, g), mix(a.sun, b.sun, g), mix(a.shade, b.shade, g), a.high + (b.high-a.high)*f, lerp(a.night, b.night, g)}
	}
	return airs[0]
}

// sky is the light from x, and rise above the horizon, both in heights of
// a screen ph pixels high, with the sun or moon at sunX and sunRise.
func (a *air) sky(x, rise, sunX, sunRise, ph, t, flare float32) rgb {
	up := max(0, rise)
	dx, dy := x-sunX, sunRise-rise
	d2 := dx*dx + dy*dy
	low := exp32(-up * 9)
	l := mix(a.zenith, a.horizon, low)
	// the side with the sun is the warmer
	l = l.add(a.sun.times((0.30*exp32(-d2*9) + 0.02*exp32(-d2*1.5)) * (1 - 0.6*a.night)))
	// thin high cloud, combed out by the wind
	if up > 0 {
		far := 0.16 / (up + 0.10)
		w := fbm((x-sunX)*far*2.2+t*0.004, far*9+(x-sunX)*far*1.3, 4)
		wisp := smooth32(0.46, 0.85, w) * smooth32(0, 0.10, up)
		l = mix(l, a.sun.times(0.42).add(a.horizon.times(0.35)), wisp*0.55)
	}
	if a.night > 0.5 { // the moon, with its seas
		r := float32(0.030)
		if d := sqrt32(d2); d < r+0.01 {
			seas := 0.72 + 0.5*noise2(dx*70+3, dy*70)
			l = mix(l, rgb{1.7, 1.75, 1.7}.times(seas*flare), clamp01((r-d)*ph+0.5))
		}
		l = l.add(rgb{0.10, 0.13, 0.19}.times(exp32(-d2 * 60)))
		return l
	}
	if d2 < 0.0012 {
		l = l.add(a.sun.times(14 * flare * min(1, (0.0012-d2)*2400)))
	}
	return l
}

type star struct {
	k           int // its pixel
	col         rgb
	rate, phase float64
}

// starry scatters stars over the top of the canvas, down to low (0–1):
// many faint and few bright, as they are, from blue-white to orange.
func (c *canvas) starry(r *rand.Rand, low float64) []star {
	n := int(150 * c.aspect * low)
	out := make([]star, 0, n)
	for range n {
		x, y := r.IntN(c.pw), int(r.Float64()*low*float64(c.ph))
		mag := 0.05 + 0.9*math.Pow(r.Float64(), 7)
		warm := float32(r.Float64())
		l := mix(rgb{0.7, 0.85, 1.2}, rgb{1.2, 0.95, 0.7}, warm*warm).times(float32(mag))
		out = append(out, star{min(y, c.ph-1)*c.pw + x, l, 1 + 4*r.Float64(), 6.3 * r.Float64()})
	}
	return out
}

// shine adds the stars, twinkling.
func (c *canvas) shine(stars []star, t float64) {
	for _, s := range stars {
		c.light[s.k] = c.light[s.k].add(s.col.times(float32(0.75 + 0.25*math.Sin(t*s.rate+s.phase))))
	}
}

// shoot draws a shooting star that set off since seconds ago, from x, y
// (in heights) down to the left: which picks its way and pace.
func (c *canvas) shoot(since, x, y float64) {
	const lasts = 1.3
	if since < 0 || since > lasts {
		return
	}
	p := since / lasts
	dx, dy := -0.88, 0.40
	hx, hy := x+dx*p*0.95, y+dy*p*0.95
	tail := 0.34 * math.Sin(math.Pi*min(1, p*1.25+0.08))
	if tail <= 0.01 {
		return
	}
	ph := float64(c.ph)
	width := max(0.55, ph*0.004)
	for j := max(0, int((hy-tail)*ph)); j <= min(c.ph-1, int((hy+0.03)*ph)); j++ {
		for i := max(0, int((hx-0.03)*ph)); i <= min(c.pw-1, int((hx+tail)*ph)); i++ {
			px, py := float64(i)+0.5-hx*ph, float64(j)+0.5-hy*ph
			back, off := -(px*dx+py*dy)/(tail*ph*0.967), (py*dx-px*dy)/width
			if back < -0.03 || back > 1 {
				continue
			}
			f := math.Exp(-off*off) * math.Pow(1-max(0, back), 2.2) * (1 - p*p)
			c.light[j*c.pw+i] = c.light[j*c.pw+i].add(rgb{2.6, 3.2, 3.6}.times(float32(3 * f)))
		}
	}
}

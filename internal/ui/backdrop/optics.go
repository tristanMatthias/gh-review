package backdrop

import (
	"math"

	"github.com/lucasb-eyer/go-colorful"
)

// What scenes are painted with. Light is linear and has no upper limit, as
// in the world: a scene adds up what reaches each pixel, what's too bright
// spills over (bloom), and only then is it developed like a photograph.

type rgb struct{ r, g, b float32 }

func (a rgb) add(b rgb) rgb       { return rgb{a.r + b.r, a.g + b.g, a.b + b.b} }
func (a rgb) mul(b rgb) rgb       { return rgb{a.r * b.r, a.g * b.g, a.b * b.b} }
func (a rgb) times(f float32) rgb { return rgb{a.r * f, a.g * f, a.b * f} }

// exp32 is e to the x for x ≤ 0, looked up: finely enough for light.
func exp32(x float32) float32 {
	if x <= -expFar {
		return 0
	}
	f := min(0, x) * -(expSize / expFar)
	i := int(f)
	return exps[i] + (exps[i+1]-exps[i])*(f-float32(i))
}

const (
	expFar  = 16
	expSize = 4096
)

var exps = func() (t [expSize + 2]float32) {
	for i := range t {
		t[i] = float32(math.Exp(-float64(i) * expFar / expSize))
	}
	return
}()

// sinq and cosq are sine and cosine, looked up.
func sinq(x float64) float64 { return sines[int(math.Floor(x*lutScale))&lutMask] }
func cosq(x float64) float64 { return sinq(x + math.Pi/2) }

func sin32(x float32) float32 { return float32(sinq(float64(x))) }

var sines = func() (t [lutSize]float64) {
	for i := range t {
		t[i] = math.Sin((float64(i) + 0.5) / lutScale)
	}
	return
}()

func mix(a, b rgb, f float32) rgb {
	return rgb{a.r + (b.r-a.r)*f, a.g + (b.g-a.g)*f, a.b + (b.b-a.b)*f}
}
func lerp(a, b, f float32) float32 { return a + (b-a)*f }
func sqrt32(x float32) float32     { return float32(math.Sqrt(float64(x))) }
func clamp01(x float32) float32    { return max(0, min(1, x)) }
func smooth32(a, b, v float32) float32 {
	v = clamp01((v - a) / (b - a))
	return v * v * (3 - 2*v)
}

// canvas is the light reaching each pixel of a screen.
type canvas struct {
	pw, ph int
	aspect float64
	light  []rgb
	glow   [2][]rgb // the bloom, at a quarter size
	qw, qh int
}

func newCanvas(pw, ph int) canvas {
	c := canvas{pw: pw, ph: ph, aspect: float64(pw) / float64(ph), light: make([]rgb, pw*ph), qw: (pw + 3) / 4, qh: (ph + 3) / 4}
	c.glow = [2][]rgb{make([]rgb, c.qw*c.qh), make([]rgb, c.qw*c.qh)}
	return c
}

// bloom is the light brighter than from, more than a lens can hold, spread
// about: at a quarter of the size, blurred three times over by 1/spread of
// the height, which is near a Gaussian.
func (c *canvas) bloom(from float32, spread int) {
	g := c.glow[0]
	parallel(c.qh, func(j int) {
		for i := range c.qw {
			var sum rgb
			for y := j * 4; y < min(c.ph, j*4+4); y++ {
				for x := i * 4; x < min(c.pw, i*4+4); x++ {
					p := c.light[y*c.pw+x]
					sum.r, sum.g, sum.b = sum.r+max(0, p.r-from), sum.g+max(0, p.g-from), sum.b+max(0, p.b-from)
				}
			}
			g[j*c.qw+i] = rgb{sum.r / 16, sum.g / 16, sum.b / 16}
		}
	})
	radius := max(1, c.ph/spread)
	for range 3 {
		blur(c.glow[1], c.glow[0], c.qw, c.qh, radius) // across, turned on its side
		blur(c.glow[0], c.glow[1], c.qh, c.qw, radius)
	}
}

// glowAt is the bloom at a pixel, smoothly between its own.
func (c *canvas) glowAt(i, j int) rgb {
	fx, fy := max(0, (float32(i)+0.5)/4-0.5), max(0, (float32(j)+0.5)/4-0.5)
	x0, y0 := int(fx), int(fy)
	x1, y1 := min(c.qw-1, x0+1), min(c.qh-1, y0+1)
	fx, fy = fx-float32(x0), fy-float32(y0)
	g := c.glow[0]
	return mix(mix(g[y0*c.qw+x0], g[y0*c.qw+x1], fx), mix(g[y1*c.qw+x0], g[y1*c.qw+x1], fx), fy)
}

// expose develops the canvas, with its bloom by as much as given.
func (c *canvas) expose(px []colorful.Color, bloom float32) {
	parallel(c.ph, func(j int) {
		for i := range c.pw {
			px[j*c.pw+i] = develop(c.light[j*c.pw+i].add(c.glowAt(i, j).times(bloom)))
		}
	})
}

// blur averages src (w×h) along its rows into dst, turned on its side. It
// keeps a running sum, so it costs the same however wide it is.
func blur(dst, src []rgb, w, h, radius int) {
	n := 1 / float32(2*radius+1)
	parallel(h, func(j int) {
		row := src[j*w : (j+1)*w]
		var s rgb
		for x := -radius; x <= radius; x++ {
			s = s.add(row[max(0, min(w-1, x))])
		}
		for i := range w {
			dst[i*h+j] = rgb{max(0, s.r) * n, max(0, s.g) * n, max(0, s.b) * n}
			in, out := row[min(w-1, i+radius+1)], row[max(0, i-radius)]
			s.r, s.g, s.b = s.r+in.r-out.r, s.g+in.g-out.g, s.b+in.b-out.b
		}
	})
}

// develop is how light comes out on a photograph.
func develop(l rgb) colorful.Color {
	return colorful.Color{R: film(l.r), G: film(l.g), B: film(l.b)}
}

// film is how bright light comes out, 0–1: the ACES curve, which rolls
// off towards white rather than clipping, then the screen's gamma.
func film(v float32) float64 { return filmed[int(min(16, max(0, v))*filmScale)] }

const filmScale = 2048

var filmed = func() (t [16*filmScale + 1]float64) {
	for i := range t {
		x := float64(i) / filmScale * 0.8
		y := x * (2.51*x + 0.03) / (x*(2.43*x+0.59) + 0.14)
		t[i] = math.Pow(max(0, min(1, y)), 1/2.2)
	}
	return
}()

// smooth is 0 below a, 1 above b, and eases between.
func smooth(a, b, v float64) float64 {
	v = max(0, min(1, (v-a)/(b-a)))
	return v * v * (3 - 2*v)
}

// swell is how far through something that started since seconds ago is:
// 0 to 1 over rise, then dying away over fall.
func swell(since, rise, fall float64) float64 {
	if since < 0 || since > rise+6*fall {
		return 0
	}
	if since < rise {
		return smooth(0, rise, since)
	}
	return math.Exp(-(since - rise) / fall * 2)
}

func abs32(x float32) float32 { return max(x, -x) }
func frac(x float64) float64  { return x - math.Floor(x) }

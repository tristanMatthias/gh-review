package backdrop

import (
	"math"
	"math/rand/v2"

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

// over covers cov of pixel k with l.
func (c *canvas) over(k int, cov float32, l rgb) {
	p := &c.light[k]
	p.r, p.g, p.b = p.r+(l.r-p.r)*cov, p.g+(l.g-p.g)*cov, p.b+(l.b-p.b)*cov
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

// ---- noise ----

// noise is smooth and random, 0–1, about one bump to a unit.
func noise(x, y float64) float64 {
	ix, iy := math.Floor(x), math.Floor(y)
	fx, fy := x-ix, y-iy
	fx, fy = fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	at := func(a, b float64) float64 {
		v := math.Sin(a*127.1+b*311.7) * 43758.5453
		return v - math.Floor(v)
	}
	top := at(ix, iy) + (at(ix+1, iy)-at(ix, iy))*fx
	bot := at(ix, iy+1) + (at(ix+1, iy+1)-at(ix, iy+1))*fx
	return top + (bot-top)*fy
}

// grain is random numbers 0–1 to make quick noise from, with perm to mix
// up which is used where.
var grain, perm = func() (g [256]float32, p [512]uint8) {
	r := rand.New(rand.NewPCG(3, 5))
	for i, v := range r.Perm(256) {
		g[i], p[i], p[i+256] = float32(r.Float64()), uint8(v), uint8(v)
	}
	return
}()

func floor32(x float32) (int, float32) {
	i := int(x)
	if float32(i) > x {
		i--
	}
	return i, x - float32(i)
}

// noise2 is noise, many times quicker; it repeats every 256.
func noise2(x, y float32) float32 {
	xi, fx := floor32(x)
	yi, fy := floor32(y)
	fx, fy = fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	a, b := int(perm[xi&255]), int(perm[(xi+1)&255])
	y0, y1 := yi&255, (yi+1)&255
	top := lerp(grain[perm[a+y0]], grain[perm[b+y0]], fx)
	return lerp(top, lerp(grain[perm[a+y1]], grain[perm[b+y1]], fx), fy)
}

// fbm is noise with n finer and fainter layers on it, 0–1.
func fbm(x, y float32, n int) float32 {
	var sum, all float32
	w := float32(1)
	for range n {
		sum, all = sum+w*noise2(x, y), all+w
		x, y, w = 1.6*x+1.2*y+17.3, 1.6*y-1.2*x+9.1, w*0.5
	}
	return sum / all
}

// tile is a picture that repeats, worked out once: for noise that's wanted
// too often to work out each time.
type tile [tileSize * tileSize]float32

const tileSize = 256

// bake fills a tile from f, over 0–1 each way. f must meet itself at the
// edges; see looped.
func bake(f func(x, y float32) float32) *tile {
	t := new(tile)
	parallel(tileSize, func(j int) {
		for i := range tileSize {
			t[j*tileSize+i] = f(float32(i)/tileSize, float32(j)/tileSize)
		}
	})
	return t
}

// at is the tile at x, y, in pixels of it, smoothly between them.
func (t *tile) at(x, y float32) float32 {
	xi, fx := floor32(x)
	yi, fy := floor32(y)
	x0, x1 := xi&(tileSize-1), (xi+1)&(tileSize-1)
	r0, r1 := (yi&(tileSize-1))*tileSize, ((yi+1)&(tileSize-1))*tileSize
	a, b, c, d := t[r0+x0], t[r0+x1], t[r1+x0], t[r1+x1]
	top := a + (b-a)*fx
	return top + (c+(d-c)*fx-top)*fy
}

// looped is noise over 0–1 each way with n bumps, that meets itself.
func looped(x, y float32, n int, seed int) float32 {
	xi, fx := floor32(x * float32(n))
	yi, fy := floor32(y * float32(n))
	fx, fy = fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	at := func(a, b int) float32 { return grain[perm[(int(perm[(a%n+seed)&255])+b%n)&255]] }
	top := lerp(at(xi, yi), at(xi+1, yi), fx)
	return lerp(top, lerp(at(xi, yi+1), at(xi+1, yi+1), fx), fy)
}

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

// ---- the night sky ----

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

package backdrop

import (
	"math"
	"math/rand/v2"
	"sync"

	"github.com/lucasb-eyer/go-colorful"
)

// The globe: the Earth as it is now, from space.
//
// The sun is where it really is, by the date and the time, so the countries
// in daylight are the ones in daylight, and the poles have their seasons.
// The rest have their cities' lights on. The clouds and storms are real
// too: see satellite.go. The air is a thin blue line, red where the sun's
// setting through it, and there are aurorae in rings round the magnetic
// poles.
//
// It turns slowly. Your mouse tips it.
type globe struct {
	canvas
	stars    []star
	disc     []spot
	rim      []halo
	cx, cy   float64 // its middle, and its radius, in heights
	r        float64
	land     []rgb // what's there, and how much of it is sea
	sea      []float32
	lights   *chart
	lw, lh   int
	lon, lat float64 // how far the mouse has tipped it
	was      float64
}

// spot is a pixel of the globe: which way it faces (right, up, to you).
type spot struct {
	k          int
	x, y, z    float32
	cov        float32
	edge, deep float32 // how much air is in front of it
}

// halo is a pixel of the air beyond its edge.
type halo struct {
	k    int
	x, y float32
	air  float32
}

// ground is the land and sea in linear light, with how much is sea.
type ground struct {
	w, h int
	col  []rgb
	sea  []float32
	lit  []float32
}

var bakeGround = sync.OnceValue(func() *ground {
	land, lights := worldMap("land.jpg"), worldMap("lights.jpg")
	w, h := land.Bounds().Dx(), land.Bounds().Dy()
	g := &ground{w, h, make([]rgb, w*h), make([]float32, w*h), make([]float32, w*h)}
	linear := func(v float32) float32 { return v * v * (0.3*v + 0.7) }
	parallel(h, func(j int) {
		for i := range w {
			r, gr, b, _ := pixel(land, i, j)
			k := j*w + i
			g.sea[k] = smooth32(0.015, 0.06, b-max(r, gr))
			c := rgb{linear(r), linear(gr), linear(b)}
			// the sea floor's drawn on the map, but hardly shows in life
			g.col[k] = mix(c, rgb{0.004, 0.016, 0.050}.add(c.times(0.22)), g.sea[k])
			l, _, _, _ := pixel(lights, i, j)
			l = max(0, l-0.04)
			g.lit[k] = l * sqrt32(l)
		}
	})
	return g
})

func (g *ground) half() *ground {
	h := &ground{g.w / 2, g.h / 2, make([]rgb, g.w*g.h/4), make([]float32, g.w*g.h/4), make([]float32, g.w*g.h/4)}
	for j := range h.h {
		for i := range h.w {
			k := j*h.w + i
			for n := range 4 {
				q := (j*2+n>>1)*g.w + i*2 + n&1
				h.col[k] = h.col[k].add(g.col[q].times(0.25))
				h.sea[k] += g.sea[q] / 4
				h.lit[k] += g.lit[q] / 4
			}
		}
	}
	return h
}

func newGlobe(pw, ph int) painter {
	c := &globe{canvas: newCanvas(pw, ph), was: -1}
	r := rand.New(rand.NewPCG(12, 72))
	c.stars = append(c.starry(r, 1), c.starry(r, 1)...)
	c.r = min(0.57, 0.44*c.aspect)
	c.cx, c.cy = c.aspect/2, 0.615
	g := bakeGround()
	for float64(g.w) > 2*2*math.Pi*c.r*float64(ph) && g.w > 64 { // no finer than shows
		g = g.half()
	}
	c.land, c.sea, c.lw, c.lh = g.col, g.sea, g.w, g.h
	c.lights = &chart{g.w, g.h, g.lit}
	usual()
	size := float64(ph)
	for j := range ph {
		for i := range pw {
			x, y := ((float64(i)+0.5)/size-c.cx)/c.r, -((float64(j)+0.5)/size-c.cy)/c.r
			d := math.Hypot(x, y)
			if cov := clamp01(float32((1-d)*c.r*size + 0.5)); cov > 0 {
				f := min(1, 0.999/max(d, 1e-9))
				x, y := x*f, y*f
				z := math.Sqrt(1 - min(1, x*x+y*y))
				c.disc = append(c.disc, spot{j*pw + i, float32(x), float32(y), float32(z), cov, float32((1 - z) * (1 - z) * (1 - z)), float32(math.Pow(1-z, 1.3))})
			}
			if d > 1-1/(c.r*size) && d < 1.25 {
				c.rim = append(c.rim, halo{j*pw + i, float32(x / d), float32(y / d), float32(math.Exp(-max(0, d-1)*32)) * clamp01(float32((d-1)*c.r*size+0.5))})
			}
		}
	}
	return c
}

type vec [3]float32

func (a vec) dot(b vec) float32 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

// towards is the direction of a place from the middle of the Earth: x to
// where the equator meets 0°, z to the north pole.
func towards(lat, lon float64) vec {
	return vec{float32(math.Cos(lat) * math.Cos(lon)), float32(math.Cos(lat) * math.Sin(lon)), float32(math.Sin(lat))}
}

// sunOver is the place the sun is right over, year of the way through the
// year and utc seconds into the day.
func sunOver(year, utc float64) place {
	a := 2 * math.Pi * year
	lat := -23.44 * math.Pi / 180 * math.Cos(a+2*math.Pi*10/365)
	// the sun runs up to a quarter of an hour fast or slow
	b := a - 2*math.Pi*81/365
	late := (9.87*math.Sin(2*b) - 7.53*math.Cos(b) - 1.5*math.Sin(b)) * 60
	return place{lat, math.Pi - (utc+late)/86400*2*math.Pi}
}

// atan2q is near enough atan2, within a hundredth of a degree or so.
func atan2q(y, x float32) float32 {
	ax, ay := abs32(x), abs32(y)
	lo, hi := min(ax, ay), max(ax, ay, 1e-12)
	a := lo / hi
	s := a * a
	r := ((((0.0208351*s-0.085133)*s+0.180141)*s-0.3302995)*s + 0.999866) * a
	if ay > ax {
		r = math.Pi/2 - r
	}
	if x < 0 {
		r = math.Pi - r
	}
	if y < 0 {
		return -r
	}
	return r
}

func (c *globe) paint(px []colorful.Color, m moment) {
	// it starts each day over you, as far as the time zone tells, and goes
	// round in six minutes; a dismissed card spins it once round
	home := math.Mod(m.hour-m.t/3600+36, 24) - 12
	lon := home*15 + math.Mod(m.t, 360) + 360*smooth(0, 2.6, m.nudge)
	here := m.hand.here()
	dt := max(0, min(0.12, m.t-c.was))
	if c.was < 0 {
		dt = 0
	}
	c.was = m.t
	c.lon += (here*(m.hand.x-c.cx)*55 - c.lon) * min(1, dt*2.5)
	c.lat += (here*(0.5-m.hand.y)*80 - c.lat) * min(1, dt*2.5)
	lat0, lon0 := (16+c.lat)*math.Pi/180, (lon+c.lon)*math.Pi/180
	eye := towards(lat0, lon0)
	east := vec{float32(-math.Sin(lon0)), float32(math.Cos(lon0)), 0}
	north := towards(lat0+math.Pi/2, lon0)
	at := sunOver(m.year, m.t)
	v := &view{eye: eye, east: east, north: north, sun: towards(at.lat, at.lon), sky: weatherNow(), t: float32(math.Mod(m.t, 20000)), flare: float32(swell(m.cheer, 0.8, 8))}
	half := vec{v.sun[0] + eye[0], v.sun[1] + eye[1], v.sun[2] + eye[2]}
	n := 1 / sqrt32(max(1e-6, half.dot(half)))
	v.half = vec{half[0] * n, half[1] * n, half[2] * n}

	for i := range c.light {
		c.light[i] = rgb{0.0010, 0.0014, 0.0030}
	}
	c.shine(c.stars, m.t)
	for _, h := range c.rim {
		p := v.place(h.x, h.y, 0)
		f := p.dot(v.sun)
		day := smooth32(-0.28, 0.35, f)
		low := exp32(-abs32(f+0.02) * 9) // sunset, seen edge on
		c.light[h.k] = c.light[h.k].times(1 - 0.8*h.air).add(rgb{0.16, 0.42, 1.10}.times(h.air * day * 1.1)).add(rgb{1.2, 0.42, 0.10}.times(h.air * h.air * low * 0.7))
	}
	const chunk = 256
	parallel((len(c.disc)+chunk-1)/chunk, func(b int) {
		for _, s := range c.disc[b*chunk : min(len(c.disc), (b+1)*chunk)] {
			c.over(s.k, s.cov, c.surface(&s, v))
		}
	})
	c.storm(m, v)
	c.station(m, v)
	c.bloom(0.85, 26)
	c.expose(px, 0.38)
}

// view is how it's all facing this frame.
type view struct {
	eye, east, north vec
	sun, half        vec
	sky              *weather
	t, flare         float32
}

// place is where on the Earth a direction on screen is.
func (v *view) place(x, y, z float32) vec {
	return vec{
		v.east[0]*x + v.north[0]*y + v.eye[0]*z,
		v.east[1]*x + v.north[1]*y + v.eye[1]*z,
		v.north[2]*y + v.eye[2]*z,
	}
}

// onMap is where a place is on a map, 0–1 across and down.
func onMap(p vec) (u, v float32) {
	return atan2q(p[1], p[0])/(2*math.Pi) + 0.5, 0.5 - atan2q(p[2], sqrt32(max(0, 1-p[2]*p[2])))/math.Pi
}

// surface is the light from a spot: land or sea, the clouds over it, and
// the air over them.
func (c *globe) surface(s *spot, v *view) rgb {
	p := v.place(s.x, s.y, s.z)
	u, w := onMap(p)
	face := p.dot(v.sun)
	day := smooth32(-0.12, 0.10, face)
	sunset := exp32(-abs32(face-0.03) * 11)
	sun := mix(rgb{2.3, 2.15, 1.95}, rgb{2.2, 0.95, 0.42}, sunset).times(max(0, face+0.03))

	cloud := v.sky.clouds.at(u*skyW, w*skyH)
	mx, my := u*float32(c.lw), w*float32(c.lh)
	col, sea := c.ground(mx, my)
	out := col.mul(sun).times(1.55)
	if day > 0 {
		// clouds stand a little off the ground: their shadows fall away
		// from the sun, and the side facing it is the brighter
		q := vec{p[0] + v.sun[0]*0.016, p[1] + v.sun[1]*0.016, p[2] + v.sun[2]*0.016}
		n := 1 / sqrt32(q.dot(q))
		su, sw := onMap(vec{q[0] * n, q[1] * n, q[2] * n})
		near := v.sky.clouds.at(su*skyW, sw*skyH)
		out = out.times(1 - 0.55*near)
		if glint := max(0, p.dot(v.half)); sea > 0 && glint > 0.9 { // the sun on the sea
			g := glint * glint
			g *= g
			g *= g
			g *= g
			g *= g
			out = out.add(sun.times(sea * (g*0.035 + g*g*g*0.30)))
		}
		white := sun.times(0.46 * max(0.55, 1+0.7*(cloud-near)))
		out = mix(out, white, cloud*0.94)
	}
	if day < 1 {
		night := 1 - day
		l := c.lights.at(mx, my)
		out = out.add(rgb{3.2, 1.95, 0.80}.times(min(1.2, l*5.5) * night * (1 - 0.65*cloud)))
		// by starlight, hardly anything
		out = out.add(col.times(0.075 * (1 - 0.8*sea)).add(rgb{0.006, 0.010, 0.020}.times(0.45 + 2.2*cloud)).times(night))
		if p[2] > 0.6 || p[2] < -0.6 {
			out = out.add(v.aurora(p).times(night))
		}
	}
	// the air: blue by day, more of it towards the edge
	air := rgb{0.10, 0.26, 0.66}.times((0.045 + 0.34*s.deep + 0.55*s.edge) * smooth32(-0.20, 0.55, face))
	out = mix(out, rgb{}, 0.35*s.edge).add(air)
	return out.add(rgb{0.95, 0.34, 0.09}.times(s.edge * sunset * 0.30))
}

// ground is the colour of the land at a place on its map, and how much of
// it is sea.
func (c *globe) ground(x, y float32) (rgb, float32) {
	xi, fx := floor32(x - 0.5)
	yi, fy := floor32(max(0.5, y) - 0.5)
	x0, x1 := (xi+c.lw)%c.lw, (xi+1+c.lw)%c.lw
	r0, r1 := min(c.lh-1, yi)*c.lw, min(c.lh-1, yi+1)*c.lw
	col := mix(mix(c.land[r0+x0], c.land[r0+x1], fx), mix(c.land[r1+x0], c.land[r1+x1], fx), fy)
	return col, lerp(lerp(c.sea[r0+x0], c.sea[r0+x1], fx), lerp(c.sea[r1+x0], c.sea[r1+x1], fx), fy)
}

// The magnetic poles that aurorae ring, which aren't where the others are.
var magnetic = towards(80.7*math.Pi/180, -72.7*math.Pi/180)

// aurora is the light of one over a place: green, in an oval about 22° from
// the magnetic pole, wider and brighter in a storm.
func (v *view) aurora(p vec) rgb {
	d := p.dot(magnetic)
	if d < 0 {
		d = -d
	}
	out := sqrt32(max(0, 1-d*d)) // the sine of how far from the pole
	ring := (out - 0.36 - 0.07*v.flare) / (0.035 + 0.035*v.flare)
	if ring*ring > 9 {
		return rgb{}
	}
	round := atan2q(p[1], p[0]) * 8
	wave := noise2(round+v.t*0.10, out*22) * (0.5 + noise2(round*3-v.t*0.3, 5))
	l := exp32(-ring*ring) * wave * (0.16 + 1.1*v.flare)
	return rgb{0.12, 1.0, 0.42}.times(l).add(rgb{0.55, 0.08, 0.50}.times(l * 0.35 * clamp01(-ring)))
}

// seen is where a place is on screen, and whether it's on this side.
func (c *globe) seen(p vec, v *view) (x, y float64, ok bool) {
	x, y = float64(p.dot(v.east)), float64(p.dot(v.north))
	return (c.cx + x*c.r) * float64(c.ph), (c.cy - y*c.r) * float64(c.ph), p.dot(v.eye) > 0.05
}

// storm is lightning, where there are storms and it's dark enough to see.
func (c *globe) storm(m moment, v *view) {
	if len(v.sky.storms) == 0 {
		return
	}
	for n := range 48 {
		f := float64(n)
		cycle := m.t/(1.1+1.7*frac(f*0.618)) + f*0.37
		turn, since := math.Floor(cycle), frac(cycle)
		on := math.Exp(-since*16) + 0.6*math.Exp(-math.Abs(since-0.16)*40) // it flickers
		if on < 0.04 {
			continue
		}
		s := v.sky.storms[int(frac(turn*0.7549+f*0.5698)*float64(len(v.sky.storms)))]
		p := towards(s.lat, s.lon)
		x, y, ok := c.seen(p, v)
		dark := 1 - smooth32(-0.15, 0.08, p.dot(v.sun))
		if !ok || dark <= 0 {
			continue
		}
		l := rgb{1.5, 1.7, 2.6}.times(float32(on*(0.3+frac(turn*0.271+f*0.43))) * dark)
		c.dot(x, y, l)
		for k := range 6 {
			a := float64(k) * math.Pi / 3
			c.dot(x+1.3*math.Cos(a), y+1.3*math.Sin(a), l.times(0.22))
		}
	}
}

// station is good news: the space station goes over, catching the sun,
// while the aurorae flare.
func (c *globe) station(m moment, v *view) {
	const takes = 14
	if m.cheer > takes {
		return
	}
	size := float64(c.ph)
	a := (m.cheer/takes - 0.5) * 2.6
	x := c.cx + c.r*1.07*math.Sin(a)
	y := c.cy - c.r*(0.42*math.Cos(a)+0.30*math.Sin(a))
	k := rgb{2.2, 2.1, 1.9}.times(float32(0.75 + 0.5*math.Pow(max(0, math.Sin(a*2+1.2)), 6)))
	for n := range 7 { // its panels, then the modules across
		d := (float64(n) - 3) * size * 0.0065
		c.dot(x*size+d*0.8, y*size-d*0.6, k.times(0.65))
		if n > 1 && n < 5 {
			c.dot(x*size+d*0.6, y*size+d*0.8, k.times(0.8))
		}
	}
	for n := range 2 {
		d := float64(n*2-1) * size * 0.018
		for e := -2.0; e <= 2; e++ {
			q := e * size * 0.005
			c.dot(x*size+d*0.8+q*0.6, y*size-d*0.6+q*0.8, rgb{1.5, 0.95, 0.40}.times(0.6))
		}
	}
}

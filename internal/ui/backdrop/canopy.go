package backdrop

import (
	"math"
	"math/rand/v2"

	"github.com/lucasb-eyer/go-colorful"
)

// The canopy: lying under a tree on a summer's day, looking up at the sun.
//
// Every leaf is drawn, farthest first, as a shape with a midrib, held up
// to the light. What makes it look real is the light rather than the
// leaves: a leaf glows with the sun that gets through it, so it's a bright
// yellow-green where nothing is above it and a deep green where others
// shade it, and their shadows fall across it with their shapes. The sky
// behind is far brighter than any of them, so it's worked out in linear
// light with no upper limit, spills over the edges of the gaps (bloom),
// streams from the sun in shafts past whatever blocks it, and only then is
// exposed like a photograph. Leaves nearer or farther than the focus blur.
//
// Gusts cross the tree: limbs hardly move, twigs bend, and leaves flutter,
// turning edge-on and letting the sun through. The idea of shading by the
// layers above, and of gusts that travel, is from HawChon's "Light Through
// the Leaves" (github.com/HawChon/forest_light_v4).
//
// Places are in screen heights: y from 0 at the top to 1, x from 0 to the
// screen's aspect ratio.
type canopy struct {
	canvas
	sunX  float64
	sunY  float64
	nodes []node
	items []item // farthest first

	moved  []node3 // this frame's nodes
	shapes []shape // this frame's items, in pixels
	above  []float32
	blue   []rgb     // the sky behind it, which never changes
	gap    []float32 // how much sky each pixel sees
	shaft  []float32 // the shafts of light, at half size
}

// node is a point of the tree that the wind moves as one: flex is how
// far, 0 where it's held to 1 at the tips.
type node struct {
	x, y, flex, phase float64
}

type node3 struct{ x, y, gust float64 }

// item is a leaf, or with leaf false a length of branch between two nodes.
type item struct {
	leaf     bool
	at, to   int     // its node; a branch's other end
	dx, dy   float64 // a leaf's stem, from its node
	angle    float64
	long     float64 // a leaf's length
	wide     float64 // and half width; a branch's radius at each end
	wide2    float64
	tilt     float64 // how far it's turned edge-on, at rest
	phase    float64
	rate     float64
	blur     float64 // out of focus by, in heights
	haze     float32 // how much of the bright air is in front
	dim      float32
	col      rgb // the light that gets through it
	fluttery float64
}

// shape is an item where it is this frame, in pixels.
type shape struct {
	leaf           bool
	x, y, ax, ay   float32 // base, and unit direction
	long, wide, w2 float32
	soft           float32 // the width of its edge
	top, bot       int32
	left, right    int32
	col            rgb
	face           float32 // how squarely it faces the sun
	haze           float32
}

func newCanopy(pw, ph int) painter {
	c := &canopy{canvas: newCanvas(pw, ph)}
	c.sunX, c.sunY = c.aspect*0.7, 0.17
	c.grow(rand.New(rand.NewPCG(7, 21)))
	n := pw * ph
	c.moved, c.shapes = make([]node3, len(c.nodes)), make([]shape, len(c.items))
	c.above, c.gap = make([]float32, n), make([]float32, n)
	c.shaft = make([]float32, ((pw+1)/2)*((ph+1)/2))
	c.blue = make([]rgb, n)
	c.sky()
	return c
}

// ---- the tree ----

// grow makes the tree, the same every time for a size of screen.
func (c *canopy) grow(r *rand.Rand) {
	between := func(a, b float64) float64 { return a + (b-a)*r.Float64() }
	// open is how little grows at a place: the sky shows around the sun,
	// and in a few holes
	ox, oy := between(0, 9), between(0, 9)
	open := func(x, y float64) float64 {
		d := math.Hypot(x-c.sunX, y-c.sunY)
		hole := smooth(0.5, 0.72, noise(x*3.1+ox, y*3.1+oy))
		return max(min(1, 1.6*math.Exp(-d*d/0.011)), 0.85*hole)
	}
	leaf := func(at int, dx, dy, angle, long float64, it item) {
		// keep the middle of the leaf off the sun, so it peeks past the tips
		n := c.nodes[at]
		if math.Hypot(n.x+dx+math.Cos(angle)*long/2-c.sunX, n.y+dy+math.Sin(angle)*long/2-c.sunY) < 0.035+long/2 {
			return
		}
		it.leaf, it.at, it.dx, it.dy, it.angle, it.long = true, at, dx, dy, angle, long
		it.wide = long * between(0.21, 0.29)
		it.tilt, it.phase, it.rate = between(-0.9, 0.9), between(0, 2*math.Pi), between(2.2, 4.6)
		it.fluttery = between(0.5, 1.2)
		old := float32(r.Float64()) // from fresh yellow-green to a fuller green
		it.col = rgb{0.50 - 0.28*old, 0.74 - 0.20*old, 0.055 + 0.02*old}
		c.items = append(c.items, it)
	}
	// sprays are leaves on twigs too far off to see
	sprays := func(n int, long, spread float64, per int, it item) {
		for range n {
			x, y := between(-0.1, c.aspect+0.1), between(-0.1, 1.1)
			if r.Float64() < open(x, y) {
				continue
			}
			at := len(c.nodes)
			c.nodes = append(c.nodes, node{x, y, between(0.5, 1), between(0, 2*math.Pi)})
			way := between(0, 2*math.Pi)
			for range per {
				a := between(0, 2*math.Pi)
				d := spread * math.Sqrt(r.Float64())
				leaf(at, d*math.Cos(a), d*math.Sin(a), way+between(-1.1, 1.1), long*between(0.7, 1.25), it)
			}
		}
	}
	sprays(int(95*c.aspect), 0.06, 0.085, 9, item{blur: 0.011, haze: 0.2, dim: 0.95})
	sprays(int(50*c.aspect), 0.085, 0.1, 7, item{blur: 0.004, haze: 0.07, dim: 0.9})

	// limbs reach in from the edges, forking down to twigs with leaves
	var limb func(from int, angle, length, radius, flex float64, deep int)
	limb = func(from int, angle, length, radius, flex float64, deep int) {
		const step = 0.055
		steps := max(2, int(length/step))
		turn := between(-0.05, 0.05)
		for s := range steps {
			p := c.nodes[from]
			f := float64(s+1) / float64(steps)
			angle += turn + between(-0.2, 0.2)
			at := len(c.nodes)
			bend := flex + f*0.16*float64(deep+1)
			c.nodes = append(c.nodes, node{p.x + step*math.Cos(angle), p.y + step*math.Sin(angle), min(1, bend), p.phase + 0.12})
			wide, next := radius*(1-0.65*f+0.65/float64(steps)), radius*(1-0.65*f)
			c.items = append(c.items, item{at: from, to: at, wide: wide, wide2: next, haze: 0.02})
			side := 1.0
			if r.IntN(2) == 0 {
				side = -1
			}
			if deep < 3 && s > 0 && r.Float64() < 0.62 {
				limb(at, angle+side*between(0.5, 1.0), min(0.75, length)*between(0.35, 0.6), next*0.6, min(1, bend), deep+1)
			}
			if deep >= 1 {
				q := c.nodes[at]
				for _, sd := range []float64{-1, 1} {
					if r.Float64() < 0.62*(1-open(q.x, q.y)) {
						leaf(at, 0, 0, angle+sd*between(0.45, 1.15), between(0.085, 0.135), item{haze: 0, dim: 0.85})
					}
				}
			}
			from = at
		}
		if deep >= 1 {
			leaf(from, 0, 0, angle, between(0.1, 0.14), item{dim: 0.85})
		}
	}
	root := func(x, y, angle, length, radius float64) {
		c.nodes = append(c.nodes, node{x, y, 0, between(0, 2*math.Pi)})
		limb(len(c.nodes)-1, angle, length, radius, 0, 0)
	}
	a := c.aspect
	root(a+0.05, 0.42, math.Pi+0.12, a*0.62, 0.042)
	root(-0.05, 0.16, 0.2, a*0.36, 0.026)
	root(a*0.2, 1.06, -math.Pi/2+0.5, 0.6, 0.024)
	root(a*0.42, -0.06, math.Pi/2+0.35, 0.45, 0.016)

	// and a few leaves close to the eye, well out of focus
	for _, p := range [][2]float64{{0.02, 0.95}, {0.97, 0.9}, {0.05, 0.02}, {0.55, 1.02}} {
		at := len(c.nodes)
		c.nodes = append(c.nodes, node{a * p[0], p[1], 1, between(0, 2*math.Pi)})
		for range 5 {
			leaf(at, between(-0.12, 0.12), between(-0.08, 0.08), between(0, 2*math.Pi), between(0.2, 0.3), item{blur: 0.035, dim: 0.6})
		}
	}
}

// ---- the wind ----

// gust is how hard the wind blows at a place: swells that cross the tree
// from the left, so one side bends before the other.
func gust(x, y, t float64) float64 {
	s := x + 0.35*y
	g := 0.42 + 0.30*sinq(0.53*t-1.9*s) + 0.22*sinq(0.31*t-1.1*s+1.7) + 0.14*sinq(1.27*t-4.3*s+0.6)
	return max(0.06, g)
}

// blow moves everything to where the wind has it at t.
func (c *canopy) blow(m moment) {
	t := m.t
	puff := 0.9 * swell(m.nudge, 0.5, 3.5) // a card went: a gust of its own
	for i, n := range c.nodes {
		g := gust(n.x, n.y, t) + puff
		// pushed over, and rocking about where it's pushed to
		push := n.flex * n.flex * (0.032*g + 0.011*g*sinq(1.9*t+n.phase) + 0.004*sinq(3.3*t+2*n.phase))
		c.moved[i] = node3{n.x + push, n.y + push*0.45 + n.flex*0.006*g*sinq(1.5*t+n.phase*1.3), g}
	}
	ph := float64(c.ph)
	for i := range c.items {
		it, s := &c.items[i], &c.shapes[i]
		n := c.moved[it.at]
		s.leaf, s.haze = it.leaf, it.haze
		x, y := n.x+it.dx, n.y+it.dy
		if it.leaf {
			beat := t*it.rate + it.phase
			wave := n.gust * it.fluttery
			angle := it.angle + wave*(0.16*sinq(beat)+0.07*sinq(2.3*beat+1)) + 0.12*n.gust
			turned := cosq(it.tilt + wave*(0.5*sinq(beat*0.83+2)+0.2*sinq(1.9*beat)))
			sin, cos := sinq(angle), cosq(angle)
			s.ax, s.ay = float32(cos), float32(sin)
			s.long = float32(it.long * ph)
			s.wide = float32(it.wide * ph * (0.22 + 0.78*math.Abs(turned)))
			s.face = float32(0.35+0.8*math.Abs(turned)) * it.dim
			s.col = it.col
			// thinner, and shining through, towards the sun
			d := math.Sqrt((x-c.sunX)*(x-c.sunX) + (y-c.sunY)*(y-c.sunY))
			s.face *= 0.75 + 1.5*exp32(float32(-d*d/0.16))
		} else {
			to := c.moved[it.to]
			dx, dy := to.x-x, to.y-y
			l := max(1e-6, math.Hypot(dx, dy))
			s.ax, s.ay = float32(dx/l), float32(dy/l)
			s.long, s.wide, s.w2 = float32(l*ph), float32(it.wide*ph), float32(it.wide2*ph)
		}
		s.x, s.y = float32(x*ph), float32(y*ph)
		s.soft = max(1, float32(it.blur*ph*2))
		// the box it's in
		x0, x1 := s.x, s.x+s.ax*s.long
		y0, y1 := s.y, s.y+s.ay*s.long
		pad := s.wide + s.soft + 1
		s.left, s.right = int32(max(0, min(x0, x1)-pad)), int32(min(float32(c.pw-1), max(x0, x1)+pad))
		s.top, s.bot = int32(max(0, min(y0, y1)-pad)), int32(min(float32(c.ph-1), max(y0, y1)+pad))
	}
}

// ---- the light ----

// leafWide is half a leaf's width along it, from stem to tip: round near
// the stem, drawn out to a point.
var leafWide = func() (t [257]float32) {
	top := 0.0
	var v [257]float64
	for i := range v {
		u := float64(i) / 256
		v[i] = math.Pow(u, 0.62) * math.Pow(1-u, 0.95)
		top = max(top, v[i])
	}
	for i := range v {
		t[i] = float32(v[i] / top)
	}
	return
}()

// paint is the tree at t. It's always a summer's noon there.
func (c *canopy) paint(px []colorful.Color, m moment) {
	c.blow(m)
	const band = 8
	parallel((c.ph+band-1)/band, func(b int) {
		top, bot := b*band, min(c.ph, (b+1)*band)-1
		copy(c.light[top*c.pw:(bot+1)*c.pw], c.blue[top*c.pw:])
		for k := top * c.pw; k < (bot+1)*c.pw; k++ {
			c.above[k], c.gap[k] = 1, 1
		}
		for i := range c.shapes {
			if s := &c.shapes[i]; int(s.bot) >= top && int(s.top) <= bot {
				c.draw(s, max(top, int(s.top)), min(bot, int(s.bot)))
			}
		}
	})
	c.bloom(0.9, 34)
	c.shafts()
	c.expose(px, m)
}

// sky is what's behind it all: blue, whiter and far brighter to the sun.
func (c *canopy) sky() {
	ph := float32(c.ph)
	sx, sy := float32(c.sunX), float32(c.sunY)
	for j := range c.ph {
		for i := range c.pw {
			k := j*c.pw + i
			dx, dy := (float32(i)+0.5)/ph-sx, (float32(j)+0.5)/ph-sy
			d2 := dx*dx + dy*dy
			near := 1 / (1 + d2*18)
			l := rgb{0.30 + 2.9*near, 0.62 + 2.3*near, 1.25 + 1.2*near}
			if d2 < 0.0032 { // the sun itself
				f := min(1, (0.0032-d2)*1200)
				l.r, l.g, l.b = l.r+42*f, l.g+36*f, l.b+24*f
			}
			c.blue[k] = l
		}
	}
}

// draw puts an item over rows top to bot of what's behind it.
func (c *canopy) draw(s *shape, top, bot int) {
	inv := 1 / s.soft
	reach := max(s.wide, s.w2) + s.soft + 1
	for j := top; j <= bot; j++ {
		dy := float32(j) + 0.5 - s.y
		row := j * c.pw
		// where this row crosses it: most of the box round a slanting leaf
		// is empty
		from, to := float32(s.left), float32(s.right)
		if s.ay > 0.05 || s.ay < -0.05 {
			a, b := (dy*s.ax-reach)/s.ay, (dy*s.ax+reach)/s.ay
			from, to = max(from, s.x+min(a, b)-1), min(to, s.x+max(a, b)+1)
		}
		if s.ax > 0.05 || s.ax < -0.05 {
			a, b := (-reach-dy*s.ay)/s.ax, (s.long+reach-dy*s.ay)/s.ax
			from, to = max(from, s.x+min(a, b)-1), min(to, s.x+max(a, b)+1)
		}
		for i := int(from); i <= int(to); i++ {
			dx := float32(i) + 0.5 - s.x
			along, across := dx*s.ax+dy*s.ay, dy*s.ax-dx*s.ay
			side := across
			if side < 0 {
				side = -side
			}
			u := along / s.long
			k := row + i
			if !s.leaf {
				u = max(0, min(1, u))
				wide := max(0.45, s.wide+(s.w2-s.wide)*u)
				ex, ey := dx-s.ax*s.long*u, dy-s.ay*s.long*u
				d := float32(math.Sqrt(float64(ex*ex + ey*ey)))
				cov := min(1, wide-d+0.5)
				if cov <= 0 {
					continue
				}
				// bark, dark against the sky, with a little green light off
				// the leaves below and a rim where the sun catches the top
				rim := max(0, -across*s.ax/wide) * c.above[k]
				c.cover(k, cov, rgb{0.030 + 0.10*rim, 0.026 + 0.085*rim, 0.014 + 0.03*rim})
				c.above[k] *= 1 - cov*0.8
				continue
			}
			var cov float32
			if s.soft > 3 { // far out of focus, only an oval is left of it
				v := side / s.wide
				cov = (1-float32(math.Sqrt(float64((2*u-1)*(2*u-1)+v*v))))*s.wide*inv + 0.5
			} else if u > 0 && u < 1 {
				cov = (s.wide*leafWide[int(u*256)]-side)*inv + 0.5
			}
			if cov <= 0 {
				continue
			}
			if s.soft > 1 && cov < 1 {
				cov = cov * cov * (3 - 2*cov)
			}
			cov = min(1, cov)
			// the sun through it, less the shade of what's above; a leaf is
			// folded a little along its rib, so one half is the brighter
			sun := s.face * (0.14 + 0.86*c.above[k])
			if across > 0 {
				sun *= 0.8
			}
			if s.soft <= 1 && side < 0.5 && s.wide > 1.6 {
				sun *= 1.22 // the rib is paler
			}
			l := rgb{s.col.r*sun + 0.012, s.col.g*sun + 0.024, s.col.b*sun + 0.016}
			if s.haze > 0 {
				l.r, l.g, l.b = l.r+s.haze*(0.62-l.r), l.g+s.haze*(0.80-l.g), l.b+s.haze*(0.42-l.b)
			}
			c.cover(k, cov, l)
			c.above[k] *= 1 - cov*0.52
		}
	}
}

// shafts are the sun in the air: from each pixel towards the sun, how
// much of the way is clear.
func (c *canopy) shafts() {
	const steps = 28
	hw, hh := (c.pw+1)/2, (c.ph+1)/2
	ph := float32(c.ph)
	sx, sy := float32(c.sunX)*ph, float32(c.sunY)*ph
	parallel(hh, func(j int) {
		for i := range hw {
			x, y := float32(i*2)+1, float32(j*2)+1
			dx, dy := (sx-x)/steps, (sy-y)/steps
			// start each a little differently, or the steps show as rings
			jit := float32((i*7+j*13)%16) / 16
			x, y = x+dx*jit, y+dy*jit
			var sum float32
			for s := range steps {
				xi, yi := int(x), int(y)
				if xi >= 0 && xi < c.pw && yi >= 0 && yi < c.ph {
					w := float32(s+1) / steps // nearer the sun counts more
					sum += c.gap[yi*c.pw+xi] * w * w
				}
				x, y = x+dx, y+dy
			}
			c.shaft[j*hw+i] = sum * (3.0 / steps)
		}
	})
}

// cover covers cov of pixel k with l, and of the sky there.
func (c *canopy) cover(k int, cov float32, l rgb) {
	c.over(k, cov, l)
	c.gap[k] *= 1 - cov
}

// expose puts the light together and develops it like film.
func (c *canopy) expose(px []colorful.Color, m moment) {
	hw, hh := (c.pw+1)/2, (c.ph+1)/2
	ph := float32(c.ph)
	star := 4 * c.showing()
	flare := 1 + 1.6*float32(swell(m.cheer, 0.6, 4))
	star *= flare
	parallel(c.ph, func(j int) {
		for i := range c.pw {
			k := j*c.pw + i
			l := c.light[k]
			g := c.glowAt(i, j)
			// the shafts, softened over their neighbours
			si, sj := i/2, j/2
			sh := 0.4*c.shaft[sj*hw+si] + 0.15*(c.shaft[sj*hw+max(0, si-1)]+c.shaft[sj*hw+min(hw-1, si+1)]+c.shaft[max(0, sj-1)*hw+si]+c.shaft[min(hh-1, sj+1)*hw+si])
			dx, dy := (float32(i)+0.5)/ph-float32(c.sunX), (float32(j)+0.5)/ph-float32(c.sunY)
			sh *= 0.65 * flare / (1 + 7*(dx*dx+dy*dy))
			// the points a lens draws round the sun, as far as it's showing
			if far := dx*dx + dy*dy; far < 0.12 {
				var pts float32
				for _, a := range starAxes {
					off := dx*a[1] - dy*a[0]
					pts += 1 / (1 + off*off*ph*ph*1.6)
				}
				sh += pts * star * (0.12 - far) * (0.12 - far) / (far + 0.004)
			}
			l.r += 0.34*g.r + sh
			l.g += 0.32*g.g + sh*0.84
			l.b += 0.24*g.b + sh*0.36
			px[k] = develop(l)
		}
	})
}

// starAxes are the directions of the sun's points.
var starAxes = func() (t [3][2]float32) {
	for i := range t {
		s, c := math.Sincos(0.28 + float64(i)*math.Pi/3)
		t[i] = [2]float32{float32(c), float32(s)}
	}
	return
}()

// showing is how much of the sun is clear of leaves, 0–1.
func (c *canopy) showing() float32 {
	var sum, n float32
	x, y, r := c.sunX*float64(c.ph), c.sunY*float64(c.ph), 0.05*float64(c.ph)
	for j := max(0, int(y-r)); j <= min(c.ph-1, int(y+r)); j++ {
		for i := max(0, int(x-r)); i <= min(c.pw-1, int(x+r)); i++ {
			sum, n = sum+c.gap[j*c.pw+i], n+1
		}
	}
	return sum / max(1, n)
}

package backdrop

import (
	"math"
	"math/rand/v2"

	"github.com/lucasb-eyer/go-colorful"
)

// The rain: a city at night through a wet window.
//
// The eye is focused on the glass, so every lamp in the street is a disc
// of light. The glass is misted, which blurs the city more; a drop that
// runs down wipes it clear, and leaves beads behind. A drop is a lens that
// shows the whole street upside down, dark round its edge where it bends
// light in from nowhere near.
type rain struct {
	canvas
	city  []rgb // what never changes: sky and buildings, out of focus
	lamps []lamp
	beads []bead
	runs  []run

	street []rgb     // this frame's city
	small  []rgb     // and a small copy of it, for drops to shrink
	clear  []float32 // how far the mist is wiped off
	drops  []drop
}

type lamp struct {
	x, y, r, rate, phase float64
	col                  rgb
	speed                float64 // a car's, in heights a second
}

type bead struct{ x, y, r, life, phase float64 }

// run is a place drops run down from, again and again.
type run struct {
	r, every, phase float64
	seed            uint64
}

type drop struct{ x, y, r, tall float32 }

func newRain(pw, ph int) painter {
	c := &rain{canvas: newCanvas(pw, ph)}
	n := pw * ph
	c.street, c.clear, c.small = make([]rgb, n), make([]float32, n), make([]rgb, c.qw*c.qh)
	r := rand.New(rand.NewPCG(11, 4))
	between := func(a, b float64) float64 { return a + (b-a)*r.Float64() }
	c.build(r)
	neon := []rgb{{1.5, 0.72, 0.22}, {1.5, 0.80, 0.30}, {1.4, 1.05, 0.65}, {1.1, 1.15, 1.2}, {1.5, 0.85, 0.4}, {1.6, 0.10, 0.06}, {0.12, 1.1, 0.75}, {0.2, 0.5, 1.5}, {1.2, 0.15, 0.6}}
	for range int(34 * c.aspect) {
		// more of them, and smaller, towards the far end of the street
		far := r.Float64()
		kind := min(len(neon)-1, int(math.Pow(r.Float64(), 1.3)*float64(len(neon))))
		c.lamps = append(c.lamps, lamp{x: between(0, c.aspect), y: 0.72 - 0.42*math.Pow(r.Float64(), 1.6) + 0.08*far, r: between(0.018, 0.05),
			rate: between(0.3, 2), phase: between(0, 6.3), col: neon[kind].times(float32(between(0.25, 0.9)))})
	}
	for i := range int(9 * c.aspect) { // cars: white coming, red going
		l := lamp{x: between(0, c.aspect), y: between(0.76, 0.84), r: between(0.028, 0.05), phase: between(0, 6.3), col: rgb{1.3, 1.2, 1.0}, speed: between(0.02, 0.05)}
		if i%2 == 0 {
			l.col, l.speed, l.y = rgb{1.5, 0.07, 0.04}, -l.speed, l.y+0.03
		}
		c.lamps = append(c.lamps, l)
	}
	for range int(230 * c.aspect) {
		c.beads = append(c.beads, bead{between(0, c.aspect), between(0, 1), 0.007 + 0.024*math.Pow(r.Float64(), 3.5), between(14, 40), r.Float64()})
	}
	for range int(10 * c.aspect) {
		c.runs = append(c.runs, run{between(0.026, 0.046), between(7, 16), r.Float64(), r.Uint64()})
	}
	return c
}

// build draws the sky and the buildings, and puts them out of focus.
func (c *rain) build(r *rand.Rand) {
	ph := float64(c.ph)
	for j := range c.ph {
		y := (float32(j) + 0.5) / float32(c.ph)
		// the city's own light on the clouds
		l := mix(rgb{0.012, 0.017, 0.040}, rgb{0.115, 0.070, 0.060}, smooth32(-0.1, 0.65, y))
		if y > 0.8 { // wet road
			l = rgb{0.022, 0.020, 0.026}
		}
		for i := range c.pw {
			c.light[j*c.pw+i] = l.times(0.8 + 0.4*fbm(float32(i)/float32(c.ph)*3, y*5, 3))
		}
	}
	for depth := range 3 {
		d := float64(depth)
		for x := -0.1; x < c.aspect; {
			wide := 0.07 + 0.11*r.Float64() + 0.03*d
			top := 0.18 + 0.12*d + 0.34*math.Pow(r.Float64(), 0.8)
			wall := mix(rgb{0.045, 0.034, 0.044}, rgb{0.006, 0.007, 0.013}, float32(d/2))
			for j := max(0, int(top*ph)); j < int(0.82*ph); j++ {
				for i := max(0, int(x*ph)); i < min(c.pw, int((x+wide)*ph)); i++ {
					c.light[j*c.pw+i] = wall
				}
			}
			for y := top + 0.025; y < 0.78; y += 0.034 {
				for u := x + 0.012; u < x+wide-0.012; u += 0.021 {
					if r.Float64() > 0.3 {
						continue
					}
					col := mix(rgb{1.0, 0.62, 0.26}, rgb{0.75, 0.9, 1.1}, float32(math.Pow(r.Float64(), 3))).times(0.25 + 0.9*float32(r.Float64()))
					i, j := int(u*ph), int(y*ph)
					if i >= 0 && i < c.pw && j >= 0 && j < c.ph {
						c.light[j*c.pw+i] = col
					}
				}
			}
			x += wide + 0.02*r.Float64()
		}
	}
	tmp := make([]rgb, len(c.light))
	for range 2 {
		blur(tmp, c.light, c.pw, c.ph, max(1, c.ph/80))
		blur(c.light, tmp, c.ph, c.pw, max(1, c.ph/80))
	}
	c.city = append([]rgb(nil), c.light...)
}

// disc adds a point of light as the lens sees it, out of focus: an even
// disc, a little brighter round the rim.
func (c *rain) disc(x, y, r float64, col rgb) {
	ph := float64(c.ph)
	cx, cy, cr := float32(x*ph), float32(y*ph), float32(max(0.8, r*ph))
	for j := max(0, int(cy-cr-1)); j <= min(c.ph-1, int(cy+cr+1)); j++ {
		for i := max(0, int(cx-cr-1)); i <= min(c.pw-1, int(cx+cr+1)); i++ {
			dx, dy := float32(i)+0.5-cx, float32(j)+0.5-cy
			d := sqrt32(dx*dx + dy*dy)
			if cov := clamp01(cr - d + 0.5); cov > 0 {
				rim := d / cr
				k := j*c.pw + i
				c.light[k] = c.light[k].add(col.times(cov * (0.75 + 0.4*rim*rim*rim)))
			}
		}
	}
}

func (c *rain) paint(px []colorful.Color, m moment) {
	t := m.t
	copy(c.light, c.city)
	c.lit(t)
	c.fireworks(m.cheer)
	// a card went: lightning, twice in quick succession
	if m.nudge < 2 {
		flash := float32(math.Exp(-9*m.nudge) + 0.8*math.Exp(-7*math.Abs(m.nudge-0.28)))
		for j := range c.ph {
			y := float32(j) / float32(c.ph)
			l := rgb{0.35, 0.42, 0.62}.times(flash * (1.1 - y) * 0.9)
			for k := j * c.pw; k < (j+1)*c.pw; k++ {
				c.light[k] = c.light[k].add(l)
			}
		}
	}
	copy(c.street, c.light)
	c.bloom(0, 30) // the city through mist
	for j := range c.qh {
		for i := range c.qw {
			var sum rgb
			n := float32(0)
			for y := j * 4; y < min(c.ph, j*4+4); y++ {
				for x := i * 4; x < min(c.pw, i*4+4); x++ {
					sum, n = sum.add(c.street[y*c.pw+x]), n+1
				}
			}
			c.small[j*c.qw+i] = sum.times(1 / n)
		}
	}
	blur(c.glow[1], c.small, c.qw, c.qh, 1)
	blur(c.small, c.glow[1], c.qh, c.qw, 1)
	c.fall(t)
	const band = 8
	parallel((c.ph+band-1)/band, func(b int) {
		top, bot := b*band, min(c.ph, (b+1)*band)-1
		for j := top; j <= bot; j++ {
			for i := range c.pw {
				k := j*c.pw + i
				fog := c.glowAt(i, j).times(0.88).add(rgb{0.010, 0.012, 0.016})
				c.light[k] = mix(fog, c.street[k], 0.5+0.5*c.clear[k])
			}
		}
		for i := range c.drops {
			c.lens(&c.drops[i], top, bot)
		}
	})
	c.bloom(0.6, 40)
	c.expose(px, 0.5)
}

// lit adds the street's lamps, and their reflections down the wet road.
func (c *rain) lit(t float64) {
	ph := float64(c.ph)
	for _, l := range c.lamps {
		x, col := l.x, l.col
		if l.speed != 0 {
			x = math.Mod(l.x+l.speed*t, c.aspect+0.4)
			if x < 0 {
				x += c.aspect + 0.4
			}
			x -= 0.2
		} else {
			col = col.times(float32(0.88 + 0.12*math.Sin(t*l.rate+l.phase)))
		}
		c.disc(x, l.y, l.r, col)
		for j := int(0.82 * ph); j < c.ph; j++ {
			y := (float64(j) + 0.5) / ph
			sway := 0.006 * math.Sin(y*90+t*1.5+l.phase)
			f := 0.22 * math.Exp(-(y-0.82)*(y-0.82)/0.0196) * (0.6 + 0.4*math.Sin(y*140-t*2+l.phase))
			for i := max(0, int((x+sway-l.r)*ph)); i <= min(c.pw-1, int((x+sway+l.r)*ph)); i++ {
				d := ((float64(i)+0.5)/ph - x - sway) / l.r
				c.light[j*c.pw+i] = c.light[j*c.pw+i].add(col.times(float32(f * max(0, 1-d*d))))
			}
		}
	}
}

// fireworks go up over the city, out of focus like the rest of it.
func (c *rain) fireworks(since float64) {
	if since > 8 {
		return
	}
	cols := []rgb{{2.2, 1.2, 0.35}, {2.0, 0.25, 0.5}, {0.3, 1.2, 2.2}, {0.6, 2.0, 0.6}, {1.6, 0.6, 2.2}}
	for n := range 5 {
		age := since - 0.75*float64(n)
		if age < 0 || age > 3 {
			continue
		}
		cx, cy := c.aspect*(0.18+0.66*frac(float64(n)*0.618+0.1)), 0.13+0.12*frac(float64(n)*0.37)
		fade := float32(math.Exp(-1.5*age) * 1.3)
		c.disc(cx, cy, 0.05, cols[n].times(2*float32(math.Exp(-7*age))))
		for s := range 28 { // each spark with a tail of where it's just been
			a := float64(s)*2*math.Pi/28 + 0.3*frac(float64(s)*0.618)
			reach := 0.12 + 0.11*frac(float64(s)*0.7549)
			for back := range 5 {
				was := max(0, age-0.07*float64(back))
				out := reach * (1 - math.Exp(-2.4*was))
				c.disc(cx+out*math.Cos(a), cy+out*math.Sin(a)+0.035*was*was, 0.009, cols[n].times(fade*(1-0.18*float32(back))))
			}
		}
	}
}

func frac(x float64) float64 { return x - math.Floor(x) }

// fall works out where every drop is at t, and what they've wiped clear.
func (c *rain) fall(t float64) {
	clear(c.clear)
	c.drops = c.drops[:0]
	ph := float64(c.ph)
	for _, w := range c.runs {
		cycle := t/w.every + w.phase
		p := frac(cycle)
		r := rand.New(rand.NewPCG(w.seed, uint64(int64(math.Floor(cycle))))) // a new way down each time
		x0, from, length := r.Float64()*c.aspect, r.Float64()*0.6-0.12, 0.45+0.7*r.Float64()
		wob := r.Float64() * 6.3
		// it sticks, then slips, two or three times on the way
		went := 0.45*smooth(0.12, 0.34, p) + 0.2*smooth(0.4, 0.5, p) + 0.35*smooth(0.56, 0.8, p)
		end := smooth(0.86, 1, p)
		at := func(y float64) float64 { return x0 + 0.014*math.Sin(y*9+wob) + 0.005*math.Sin(y*31+2*wob) }
		y := from + length*went
		size := w.r * smooth(0, 0.1, p) * (1 - 0.25*went) * (1 - end)
		for j := max(0, int(from*ph)); j <= min(c.ph-1, int(y*ph)); j++ {
			v := (float64(j) + 0.5) / ph
			wet := math.Exp(-(y-v)/0.45) * (1 - end) * smooth(from, from+0.03, v)
			cx, wide := at(v)*ph, w.r*0.72*ph
			for i := max(0, int(cx-wide-1)); i <= min(c.pw-1, int(cx+wide+1)); i++ {
				cov := wet * max(0, min(1, wide-math.Abs(float64(i)+0.5-cx)+0.5))
				k := j*c.pw + i
				c.clear[k] = max(c.clear[k], float32(cov))
			}
		}
		for s := from + 0.05; s < y-w.r*2; s += 0.03 + 0.05*r.Float64() { // what it leaves behind
			if br := w.r * (0.18 + 0.3*r.Float64()) * (1 - end); br*ph > 0.35 {
				c.drops = append(c.drops, drop{float32((at(s) + 0.006*(r.Float64()-0.5)) * ph), float32(s * ph), float32(br * ph), 1})
			}
		}
		if size*ph > 0.5 {
			slip := smooth(0.12, 0.2, p) * (1 - smooth(0.7, 0.8, p))
			c.drops = append(c.drops, drop{float32(at(y) * ph), float32(y * ph), float32(size * ph), float32(1.15 + 0.45*slip)})
		}
	}
	for _, b := range c.beads {
		cycle := t/b.life + b.phase
		n, p := math.Floor(cycle), frac(cycle)
		x, y := frac(b.x/c.aspect+n*0.618)*c.aspect, frac(b.y+n*0.7549)
		k := min(c.ph-1, int(y*ph))*c.pw + min(c.pw-1, int(x*ph))
		r := b.r * math.Sqrt(smooth(0, 0.5, p)) * (1 - smooth(0.94, 1, p)) * float64(1-smooth32(0.1, 0.5, c.clear[k]))
		if r*ph > 0.4 {
			c.drops = append(c.drops, drop{float32(x * ph), float32(y * ph), float32(r * ph), 1.08})
		}
	}
}

// lens draws a drop over rows top to bot.
func (c *rain) lens(d *drop, top, bot int) {
	up := d.r * d.tall
	if int(d.y-up-1) > bot || int(d.y+d.r+1) < top {
		return
	}
	ph := float32(c.ph)
	for j := max(top, int(d.y-up-1)); j <= min(bot, int(d.y+d.r+1)); j++ {
		ny := (float32(j) + 0.5 - d.y) / d.r
		narrow := float32(1)
		if ny < 0 { // drawn out above, where it's come from
			ny /= d.tall
			narrow = 1 + (d.tall-1)*ny*ny*1.4
		}
		for i := max(0, int(d.x-d.r-1)); i <= min(c.pw-1, int(d.x+d.r+1)); i++ {
			nx := (float32(i) + 0.5 - d.x) / d.r * narrow
			q := nx*nx + ny*ny
			cov := clamp01((1-sqrt32(q))*d.r + 0.5)
			if cov <= 0 {
				continue
			}
			q = min(1, q)
			// the street upside down, squeezed harder towards the edge
			bend := 0.6 + 0.8*q
			sx, sy := d.x/ph-nx*0.22*bend, 0.50-ny*0.34*bend
			si, sj := max(0, min(c.pw-1, int(sx*ph))), max(0, min(c.ph-1, int(sy*ph)))
			l := c.small[sj/4*c.qw+si/4]
			if d.r < 2.2 { // too small to make anything out in
				l = mix(c.glowAt(si, sj), l, 0.35)
			}
			l = l.times(1.45 * (1 - 0.85*q*q))
			if hx, hy := nx+0.35, ny+0.42; d.r > 1.4 && hx*hx+hy*hy < 0.10 {
				l = l.add(rgb{0.20, 0.22, 0.27}) // the sky, caught on its shoulder
			}
			c.over(j*c.pw+i, cov*min(1, d.r/0.9), l)
		}
	}
}

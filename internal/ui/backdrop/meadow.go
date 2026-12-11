package backdrop

import (
	"math"
	"math/rand/v2"

	"github.com/lucasb-eyer/go-colorful"
)

// The meadow: long grass and wild flowers, with woods beyond, under the
// sky of the hour.
//
// Grass is thin enough to see the sun through, so it's brightest towards
// the sun and at its tips, and dark down among the stems. The wind crosses
// it in gusts you can see coming.
//
// By day there are butterflies. From dusk there are fireflies, flashing as
// the Big Dipper firefly does: for 0.7 of a second every five to seven,
// swooping in the shape of a J. Each lights the grass around it. Both
// gather round the mouse.
type meadow struct {
	canvas
	stars  []star
	blades []blade
	far    []lump // the woods and the lone tree, which don't move
	things []fly
	lamp   []float32 // how lit by fireflies it is, at a quarter size
	was    float64   // when the last frame was
}

// blade is a stem of grass, or of a flower.
type blade struct {
	x, foot, tall, wide float64 // in heights of the screen
	lean, phase         float64
	near                float32 // 0 at the horizon, 1 at your feet
	col                 rgb
	head                int // what's at the top
	bloom               rgb
}

const (
	bare = iota
	seeds
	flower
	spike
)

// fly is a firefly by night and a butterfly by day.
type fly struct {
	homeX, homeY, x, y, vx, vy float64
	size, every, phase         float64
	col                        rgb
}

const meadowLine = 0.50 // the horizon

func newMeadow(pw, ph int) painter {
	c := &meadow{canvas: newCanvas(pw, ph), far: make([]lump, pw*ph)}
	c.lamp = make([]float32, c.qw*c.qh)
	r := rand.New(rand.NewPCG(9, 41))
	between := func(a, b float64) float64 { return a + (b-a)*r.Float64() }
	c.stars = c.starry(r, meadowLine)
	c.woods(r)
	n := int(1500 * min(6, c.aspect))
	for i := range n {
		near := math.Pow((float64(i)+r.Float64())/float64(n), 1.25) // far to near
		size := 0.10 + 0.90*near
		dry := float32(r.Float64())
		b := blade{
			x: between(-0.1, c.aspect+0.1), foot: meadowLine + 0.035 + 0.66*near*near,
			tall: size * between(0.16, 0.40), wide: size * between(0.004, 0.0085),
			lean: between(-0.4, 0.4), phase: between(0, 6.3), near: float32(near),
			col: mix(rgb{0.085, 0.23, 0.035}, rgb{0.42, 0.38, 0.12}, dry*dry*dry).times(float32(between(0.7, 1.3))),
		}
		// flowers grow in drifts
		drift := noise2(float32(b.x*3+near*2), float32(near*7))
		switch k := r.Float64(); {
		case k < 0.13:
			b.head, b.tall, b.wide, b.lean = seeds, b.tall*1.22, b.wide*0.6, b.lean*0.6
			b.bloom = rgb{0.52, 0.40, 0.20}
		case k < 0.13+0.26*float64(smooth32(0.50, 0.80, drift)):
			b.head, b.wide, b.lean = flower, b.wide*0.55, b.lean*0.5
			b.bloom = [4]rgb{{0.90, 0.055, 0.025}, {0.90, 0.88, 0.80}, {0.95, 0.60, 0.05}, {0.90, 0.10, 0.04}}[r.IntN(4)]
		case k > 1-0.16*float64(smooth32(0.55, 0.85, 1-drift)):
			b.head, b.wide, b.lean = spike, b.wide*0.6, b.lean*0.4
			b.bloom = [2]rgb{{0.26, 0.15, 0.42}, {0.17, 0.19, 0.46}}[r.IntN(2)]
		}
		c.blades = append(c.blades, b)
	}
	for range int(min(260, 105*c.aspect)) {
		x, y := between(0, c.aspect), between(meadowLine-0.06, 0.94)
		c.things = append(c.things, fly{homeX: x, homeY: y, x: x, y: y, size: 0.45 + 0.75*(y-meadowLine+0.06)/0.5, every: between(5, 7), phase: between(0, 7),
			col: [4]rgb{{0.95, 0.92, 0.80}, {0.95, 0.42, 0.04}, {0.95, 0.80, 0.18}, {0.20, 0.38, 0.95}}[r.IntN(4)]})
	}
	return c
}

// woods is the far tree line and an oak on its own, as what colour they
// are and how they face the light.
func (c *meadow) woods(r *rand.Rand) {
	ph := float64(c.ph)
	oakX, oakY := c.aspect*0.21, meadowLine-0.155
	type puff struct{ x, y, r float64 }
	var puffs []puff
	for range 46 { // the crown, a heap of puffs of leaves
		a, d := r.Float64()*2*math.Pi, math.Sqrt(r.Float64())
		puffs = append(puffs, puff{oakX + 0.135*d*math.Cos(a), oakY + 0.085*d*math.Sin(a), 0.022 + 0.024*r.Float64()})
	}
	parallel(c.ph, func(j int) {
		y := (float64(j) + 0.5) / ph
		if y > meadowLine {
			return
		}
		for i := range c.pw {
			x := (float64(i) + 0.5) / ph
			k := j*c.pw + i
			rough := float64(fbm(float32(x*30), float32(y*34), 3))
			for layer, far := range []float32{0.75, 0.45} {
				l := float64(layer)
				top := meadowLine - 0.052 + 0.030*l - (0.055-0.015*l)*float64(fbm(float32(x*2.3+l*31), 3, 2)) - 0.026*float64(fbm(float32(x*17+l*9), 8, 2))
				if y > top {
					lit := clamp01(1 - float32((y-top)/0.045))
					c.far[k] = lump{col: rgb{0.060, 0.13, 0.035}.times(0.5 + float32(rough)), ny: lit, back: far, there: clamp01(float32((y-top)*ph) + 0.2)}
				}
			}
			// the trunk, and two limbs
			up := meadowLine + 0.025 - y
			wide := 0.0085 + 0.010*math.Exp(-up*60)
			if d := math.Abs(x - oakX); up > 0 && up < 0.17 {
				d = min(d, math.Abs(math.Abs(x-oakX)-max(0, up-0.055)*0.7)+0.004)
				if cov := float32((wide-d)*ph + 0.5); cov > 0 {
					c.far[k] = lump{col: rgb{0.060, 0.045, 0.030}, ny: 0.3, back: 0.08, there: max(c.far[k].there, clamp01(cov))}
				}
			}
			var in, lit float64
			for _, p := range puffs {
				dx, dy := (x-p.x)/p.r, (y-p.y)/p.r
				if d := 1 - dx*dx - dy*dy + (rough-0.5)*1.1; d > 0 {
					in = max(in, d)
					lit = max(lit, 0.45-0.45*dy+0.9*(oakY+0.02-y)/0.1)
				}
			}
			if in > 0 {
				leaf := 0.55 + 0.9*rough
				c.far[k] = lump{col: rgb{0.070, 0.16, 0.030}.times(float32(leaf)), ny: clamp01(float32(lit)), back: 0.07, there: max(c.far[k].there, clamp01(float32(in)*3.5))}
			}
		}
	})
}

func (c *meadow) paint(px []colorful.Color, m moment) {
	a := airAt(m.hour)
	t := float32(math.Mod(m.t, 20000))
	ph := float32(c.ph)
	sunX, sunRise := float32(c.aspect)*0.70, float32(a.high)
	dark := a.night
	flare := 1 + 0.5*float32(swell(m.cheer, 0.6, 5))
	glow := smooth32(0.15, 0.75, dark) // how much the fireflies are out
	c.roam(m, float64(glow))

	// mist lies in the low ground when it's cool
	mist := 0.10 + 0.55*smooth32(0.02, 0.5, dark) + 0.5*float32(1-smooth(0.5, 2.5, math.Abs(m.hour-6)))
	haze := a.horizon.times(0.85).add(a.shade.times(0.25))
	grass := a.sun.times(0.30 * flare).add(a.shade.times(0.9))
	parallel(c.ph, func(j int) {
		y := (float32(j) + 0.5) / ph
		rise := meadowLine - y
		for i := range c.pw {
			k := j*c.pw + i
			x := (float32(i) + 0.5) / ph
			s := &c.far[k]
			toSun := exp32(-(x - sunX) * (x - sunX) * 1.6)
			var l rgb
			if rise > -0.01 && s.there < 1 {
				l = a.sky(x, rise, sunX, sunRise, ph, t, flare)
			}
			if rise <= 0 { // the ground between the stems, in drifts of light and dark
				deep := 0.035 / (0.035 - rise)
				n := noise2(x*9*deep+3, y*60) * (0.5 + 0.5*noise2(x*40, y*110))
				wave := noise2(x*2.2*deep-t*0.35, 3/(0.06-rise)*0.3+t*0.05)
				g := mix(rgb{0.10, 0.20, 0.035}, rgb{0.34, 0.33, 0.11}, 0.6*n+0.3*deep).mul(grass).times((0.45 + 0.5*wave) * (0.35 + 0.65*deep) * (0.8 + 1.1*toSun))
				l = mix(g, haze, deep*deep*0.45)
			}
			if s.there > 0 {
				f := s.col.mul(a.sun.times((0.12 + 0.85*s.ny) * (0.45 + 0.8*toSun) * flare).add(a.shade.times(0.8)))
				l = mix(l, mix(f, haze, s.back*(1-0.3*dark)), s.there)
			}
			if d := abs32(rise + 0.012); d < 0.14 {
				l = mix(l, haze, clamp01(mist*exp32(-d*30)*(0.35+1.1*noise2(x*3-t*0.03, y*22))))
			}
			c.light[k] = l
		}
	})
	if dark > 0.05 {
		for _, s := range c.stars {
			if c.far[s.k].there < 0.5 {
				c.light[s.k] = c.light[s.k].add(s.col.times(dark * float32(0.75+0.25*math.Sin(m.t*s.rate+s.phase))))
			}
		}
		if dark > 0.5 {
			c.shoot(m.cheer, c.aspect*0.9, 0.03)
			c.shoot(m.cheer-1.1, c.aspect*0.55, 0.06)
		}
	}
	bands := min(16, c.ph)
	gust := 0.75 + 1.8*swell(m.nudge, 0.5, 2.5)
	here := m.hand.here()
	// how each is bent this frame, then draw them a band of rows at a time
	parallel(bands, func(b int) {
		top, bot := b*c.ph/bands, (b+1)*c.ph/bands
		for n := range c.blades {
			b := &c.blades[n]
			if (b.foot-b.tall*1.1)*float64(ph) > float64(bot) || b.foot*float64(ph) < float64(top) {
				continue
			}
			wave := float64(noise2(float32(b.x*1.7)-t*0.55, b.near*3+t*0.07))
			bend := b.lean + (wave*wave*1.5-0.15)*gust + 0.07*sinq(m.t*2.6+b.phase)
			if here > 0 { // brushed aside by the mouse
				dx, dy := b.x-m.hand.x, b.foot-b.tall*0.7-m.hand.y
				if d := dx*dx*60 + dy*dy*40; d < 6 {
					bend += math.Copysign(0.7*here*math.Exp(-d), dx)
				}
			}
			toSun := exp32(-float32((b.x-float64(sunX))*(b.x-float64(sunX))) * 1.6)
			light := a.sun.times((0.22 + 0.62*toSun) * flare).add(a.shade.times(0.95))
			c.stem(b, bend, light, haze, toSun, dark, top, bot)
		}
	})
	if glow > 0 {
		c.shineOn(m, float64(glow))
	}
	if glow < 1 {
		c.motes(m, &a, 1-glow, sunX)
	}
	c.bloom(0.80, 18)
	c.expose(px, 0.42)
}

// stem draws the rows of a blade from top to bot.
func (c *meadow) stem(b *blade, bend float64, light, haze rgb, toSun, dark float32, top, bot int) {
	ph := float64(c.ph)
	tall := b.tall * (1 - 0.22*min(1, bend*bend))
	from, to := max(top, int((b.foot-tall)*ph)), min(bot, int(b.foot*ph)+1)
	far := (1 - b.near) * (1 - b.near)
	far *= far * 0.6
	lit := b.col.mul(light)
	for j := from; j < to; j++ {
		u := (b.foot - (float64(j)+0.5)/ph) / tall
		if u < 0 || u > 1 {
			continue
		}
		x := (b.x + bend*b.tall*0.55*u*u) * ph
		w := b.wide * ph * (1 - u*u*0.85)
		if b.head != bare {
			w = b.wide * ph
		}
		// dark among the stems, bright where the sun gets at it
		v := float32(u)
		col := lit.times((0.10 + 0.90*v*v) * (1 + 0.5*toSun*v))
		if g := c.lampAt(x, j); g > 0 {
			col = col.add(b.col.add(rgb{0.03, 0.03, 0.01}).mul(rgb{1.5, 1.7, 0.45}).times(g * (0.25 + 0.75*v)))
		}
		if b.head == seeds && u > 0.74 { // a feathery plume
			q := (u - 0.74) / 0.26
			w = ph * b.wide * (1 + 1.5*math.Sin(math.Pi*min(1, q*0.9+0.12)))
			col = mix(col, b.bloom.mul(light).times((0.55+0.8*toSun)*(0.75+0.5*float32(j&1))), 0.75)
		}
		c.span(j, x, w, mix(col, haze, far))
	}
	if b.head != flower && b.head != spike {
		return
	}
	light = light.times(1 - 0.55*dark) // colours go first as it gets dark
	x, y := (b.x+bend*b.tall*0.55)*ph, (b.foot-tall)*ph
	size := max(0.55, ph*(0.005+0.012*float64(b.near)))
	high := size * 0.75
	if b.head == spike {
		high, size = size*2.6, size*0.6
		y += high * 0.6
	}
	for j := max(top, int(y-high)); j < min(bot, int(y+high)+1); j++ {
		v := (float64(j) + 0.5 - y) / high
		if v*v >= 1 {
			continue
		}
		l := b.bloom.mul(light).times(float32(1.25-0.5*v) * (1 + 0.5*toSun))
		if b.head == spike && j&1 == 0 {
			l = l.times(0.6)
		}
		if g := c.lampAt(x, j); g > 0 {
			l = l.add(b.bloom.mul(rgb{1.3, 1.5, 0.4}).times(g))
		}
		c.span(j, x, size*math.Sqrt(1-v*v), mix(l, haze, far))
		if b.head == flower && math.Abs(v) < 0.45 && size > 1.1 { // its heart
			c.span(j, x, size*0.35, rgb{0.30, 0.18, 0.02}.mul(light))
		}
	}
}

// lampAt is how lit by fireflies a pixel is, smoothly between the lamp's own.
func (c *meadow) lampAt(x float64, j int) float32 {
	fx, fy := max(0, float32(x)/4-0.5), max(0, (float32(j)+0.5)/4-0.5)
	x0, y0 := min(c.qw-1, int(fx)), min(c.qh-1, int(fy))
	x1, y1 := min(c.qw-1, x0+1), min(c.qh-1, y0+1)
	fx, fy = min(1, fx-float32(x0)), fy-float32(y0)
	top := lerp(c.lamp[y0*c.qw+x0], c.lamp[y0*c.qw+x1], fx)
	l := lerp(top, lerp(c.lamp[y1*c.qw+x0], c.lamp[y1*c.qw+x1], fx), fy)
	return l / (1 + 1.3*l) // many together dazzle, but don't burn out
}

// flash is how bright a firefly is, and how far through its J, at a time.
func (f *fly) flash(m moment, keen float64) (on, j float64) {
	const lasts = 0.75
	at := math.Mod(m.t+f.phase, f.every*(1-0.5*keen))
	if m.cheer < 6 { // all together, as some kinds do
		at = math.Mod(m.cheer, 1.0)
	}
	if at > lasts {
		return 0, 0
	}
	p := at / lasts
	return math.Sin(math.Pi*math.Pow(p, 0.6)) * 1.1, p
}

// roam moves the flies on, and works out what they light.
func (c *meadow) roam(m moment, glow float64) {
	dt := max(0, min(0.12, m.t-c.was))
	c.was = m.t
	for i := range c.lamp {
		c.lamp[i] = 0
	}
	here := m.hand.here()
	for n := range c.things {
		f := &c.things[n]
		k := float64(n)
		// its own wandering, round home or round the mouse
		wx := 0.055*math.Sin(m.t*0.43+f.phase*3) + 0.03*math.Sin(m.t*0.97+k)
		wy := 0.030*math.Sin(m.t*0.61+f.phase*5) + 0.015*math.Sin(m.t*1.31+k)
		tx, ty := f.homeX+wx, f.homeY+wy
		if dx, dy := f.homeX-m.hand.x, f.homeY-m.hand.y; here > 0 && (dx*dx+dy*dy < 0.55 || n%3 == 0) {
			a, d := k*2.4+m.t*(0.5+0.4*frac(k*0.37)), 0.035+0.15*math.Sqrt(frac(k*0.618))
			tx += (m.hand.x + d*math.Cos(a) + 0.4*wx - tx) * here
			ty += (m.hand.y + d*0.8*math.Sin(a) + 0.4*wy - ty) * here
		}
		pull := 2.2 + 1.5*frac(k*0.271)
		f.vx += ((tx-f.x)*pull - f.vx*2.4) * dt
		f.vy += ((ty-f.y)*pull - f.vy*2.4) * dt
		if m.cheer < 0.3 || m.nudge < 0.2 { // startled up
			f.vy -= dt * 1.2
		}
		f.x, f.y = f.x+f.vx*dt, f.y+f.vy*dt
		on, _ := f.flash(m, here)
		if on *= glow * f.size; on < 0.02 {
			continue
		}
		// what it lights, near it
		qx, qy := f.x*float64(c.ph)/4, f.y*float64(c.ph)/4
		reach := max(1.5, 0.10*f.size*float64(c.qh))
		for j := max(0, int(qy-2.2*reach)); j < min(c.qh, int(qy+2.2*reach)+1); j++ {
			for i := max(0, int(qx-2.2*reach)); i < min(c.qw, int(qx+2.2*reach)+1); i++ {
				dx, dy := (float64(i)+0.5-qx)/reach, (float64(j)+0.5-qy)/reach
				c.lamp[j*c.qw+i] += float32(on) * 0.30 * exp32(-float32(dx*dx+dy*dy)*1.1)
			}
		}
	}
}

// shineOn draws the fireflies themselves, over the grass.
func (c *meadow) shineOn(m moment, glow float64) {
	ph, here := float64(c.ph), m.hand.here()
	for n := range c.things {
		f := &c.things[n]
		on, p := f.flash(m, here)
		if on *= glow; on < 0.02 {
			continue
		}
		// down, round and up: the J, with what it's just drawn still fading
		for tail := range 5 {
			q := p - 0.09*float64(tail)
			if q < 0 {
				break
			}
			x := f.x + 0.018*f.size*q*q
			y := f.y + 0.030*f.size*(math.Sin(math.Pi*min(1, q*1.15))-0.9*q*q)
			l := rgb{2.3, 2.9, 0.55}.times(float32(on * (0.5 + 0.8*f.size) / (1 + 1.3*float64(tail))))
			c.dot(x*ph, y*ph, l)
		}
	}
}

// motes are what's in the air by day: butterflies, and seeds that catch
// the sun.
func (c *meadow) motes(m moment, a *air, day, sunX float32) {
	ph := float64(c.ph)
	light := a.sun.times(0.55).add(a.shade.times(0.6))
	for n := range c.things {
		f := &c.things[n]
		k := float64(n)
		if n%6 != 0 { // a seed
			x := frac((f.homeX+m.t*(0.012+0.01*f.size))/(c.aspect+0.1))*(c.aspect+0.1) - 0.05
			y := 0.30 + 0.55*frac(k*0.618) + 0.03*math.Sin(m.t*0.5+k)
			near := exp32(-float32(x-float64(sunX)) * float32(x-float64(sunX)) * 2)
			twinkle := float32(0.6 + 0.4*math.Sin(m.t*1.7+k*2))
			c.dot(x*ph, y*ph, a.sun.times(0.30*day*twinkle*(0.15+near)))
			continue
		}
		// wings, open and shut, with a dark edge and body
		open := math.Abs(math.Sin(m.t*(7+2*frac(k*0.37)) + k))
		size := ph * 0.016 * (0.6 + 0.6*f.size)
		tilt := 0.5 * math.Sin(m.t*0.8+k)
		x0, y0 := f.x*ph, f.y*ph
		for j := max(0, int(y0-size)); j < min(c.ph, int(y0+size)+1); j++ {
			v := (float64(j) + 0.5 - y0) / size
			if v*v >= 1 {
				continue
			}
			// the fore wings are the bigger
			w := size * (0.25 + 0.95*open) * math.Sqrt(1-v*v) * (1 - 0.30*v)
			x := x0 + tilt*v*size*0.5
			c.span(j, x, w, mix(c.light[j*c.pw+max(0, min(c.pw-1, int(x)))], f.col.mul(light).times(0.25), day))
			c.span(j, x, w*0.78, mix(c.light[j*c.pw+max(0, min(c.pw-1, int(x)))], f.col.mul(light).times(float32(1.15-0.3*open)), day))
			c.span(j, x, 0.28, rgb{0.02, 0.015, 0.01})
		}
	}
}

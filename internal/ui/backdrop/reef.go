package backdrop

import (
	"math"
	"math/rand/v2"

	"github.com/lucasb-eyer/go-colorful"
)

// The reef: a few metres down on a sunny day.
//
// Water is what makes it look real. It takes the red out of light first,
// then the green, by the amounts measured for pure water (Pope & Fry 1997),
// and puts its own blue in between, so coral close by has its colours and
// the rest fades to blue. The waves overhead are lenses: they throw a net
// of bright lines (caustics) over everything below and break the sun into
// shafts.
//
// What doesn't move, the sand, rock and coral, is drawn once, as what
// colour it is, which way it faces and how far off; each frame only lights
// it. The weed and the fish go over it.
type reef struct {
	canvas
	solid []matter
	water []rgb     // each pixel with nothing in it
	near  []float32 // how near each is to the sun
	a, b  []rgb     // what's solid there is a × its light + b
	beams []float32 // the shafts, at half size
	weeds []weed
	fish  []fish
}

// matter is what's at a pixel that doesn't move.
type matter struct {
	col  rgb
	up   float32 // how squarely it faces the surface
	far  float32 // metres
	x, z float32 // where, for the light to play on
}

type weed struct {
	x, foot, tall, phase float64
	far                  float32
}

type fish struct {
	kind                     int
	x, y, size, speed, phase float64
	far                      float32
	dx, dy                   float64 // its place in the school
	ahead                    float64
}

const seabed = 0.70 // where the sand meets the water, in heights

// water is what's lost to a metre of it, by colour, and what it scatters in.
var (
	waterLoss = rgb{0.264, 0.0565, 0.0101}
	waterBlue = rgb{0.010, 0.185, 0.340}
)

// through is light l seen through far metres of water.
func through(l rgb, far, deep float32) rgb {
	murk := exp32(-far * 0.085)
	l = l.mul(rgb{exp32(-far * 0.6 * waterLoss.r), exp32(-far * waterLoss.g), exp32(-far * waterLoss.b)})
	return mix(waterBlue.times(1.15-0.75*deep), l, murk)
}

func newReef(pw, ph int) painter {
	c := &reef{canvas: newCanvas(pw, ph), solid: make([]matter, pw*ph)}
	r := rand.New(rand.NewPCG(8, 15))
	between := func(a, b float64) float64 { return a + (b-a)*r.Float64() }
	c.sand()
	c.coral(r)
	c.still()
	for i := range 7 {
		x := between(-0.02, 0.22) * c.aspect
		if i%2 == 0 {
			x = c.aspect - x*0.8
		}
		c.weeds = append(c.weeds, weed{x, between(0.95, 1.05), between(0.6, 1.0), between(0, 6.3), float32(between(3, 7))})
	}
	for s := range max(2, int(2.6*c.aspect)) { // schools
		kind := s % 4
		n := []int{13, 9, 3, 11}[kind]
		x, y, speed := between(0, 2), between(0.24, 0.66), between(0.014, 0.03)
		if s%3 == 1 {
			speed = -speed
		}
		far := float32(between(2.5, 8))
		if kind == 2 {
			far, y = 2, between(0.68, 0.8)
		}
		size := []float64{0.034, 0.045, 0.062, 0.030}[kind] * 3.6 / (1.6 + float64(far)*0.45)
		for range n {
			c.fish = append(c.fish, fish{kind: kind, x: x, y: y, size: size * between(0.85, 1.15), speed: speed, phase: between(0, 6.3), far: far,
				dx: between(-1, 1) * size * math.Sqrt(float64(n)) * 1.1, dy: between(-1, 1) * size * math.Sqrt(float64(n)) * 0.55, ahead: between(0, 6.3)})
		}
	}
	return c
}

// still works out what each pixel looks like but for the light on it.
func (c *reef) still() {
	n := c.pw * c.ph
	c.water, c.a, c.b, c.near = make([]rgb, n), make([]rgb, n), make([]rgb, n), make([]float32, n)
	c.beams = make([]float32, ((c.pw+1)/2)*((c.ph+1)/2))
	sunX := float32(c.aspect) * 0.62
	for k := range n {
		x, y := (float32(k%c.pw)+0.5)/float32(c.ph), (float32(k/c.pw)+0.5)/float32(c.ph)
		dx := x - sunX
		c.near[k] = exp32(-(dx*dx*1.5 + y*y*3.2))
		// pale where the sun comes in, deep blue below
		c.water[k] = mix(waterBlue.times(1.15-0.75*clamp01(y*0.95)), rgb{0.16, 0.95, 1.10}, c.near[k]*0.85)
		if s := &c.solid[k]; s.far > 0 {
			lost := smooth32(18, 50, s.far)
			b := through(rgb{}, s.far, clamp01(y*0.8))
			a := through(s.col, s.far, clamp01(y*0.8))
			c.a[k] = rgb{a.r - b.r, a.g - b.g, a.b - b.b}.times(1 - lost)
			c.b[k] = mix(b, c.water[k], lost)
		}
	}
}

// sand is the floor, rippled, running off into the blue.
func (c *reef) sand() {
	for j := range c.ph {
		y := (float32(j) + 0.5) / float32(c.ph)
		for i := range c.pw {
			m := &c.solid[j*c.pw+i]
			u := (float32(i)+0.5)/float32(c.ph) - float32(c.aspect)/2
			low := float32(seabed) + 0.03*(fbm(u*1.5+3, 1, 3)-0.5)
			if y <= low {
				m.far = -1 // open water
				continue
			}
			m.far = min(60, 0.85/(y-low+0.012))
			m.x, m.z = u*m.far*0.9, m.far
			ripple := sin32(m.z*7+3*fbm(m.x*0.8, m.z*0.8, 2)*4) * clamp01(3/m.far)
			m.up = 0.86 + 0.14*ripple
			m.col = mix(rgb{0.62, 0.54, 0.40}, rgb{0.80, 0.74, 0.58}, fbm(m.x*2, m.z*2, 3))
		}
	}
}

// put sets pixel i, j to something standing on the floor, unless what's
// there is nearer.
func (c *reef) put(i, j int, m matter) {
	if i < 0 || i >= c.pw || j < 0 || j >= c.ph {
		return
	}
	if at := &c.solid[j*c.pw+i]; at.far < 0 || m.far <= at.far+0.6 {
		*at = m
	}
}

// coral covers rock at the sides, sparser towards the middle.
func (c *reef) coral(r *rand.Rand) {
	between := func(a, b float64) float64 { return a + (b-a)*r.Float64() }
	hues := []rgb{{0.75, 0.42, 0.20}, {0.80, 0.30, 0.34}, {0.62, 0.55, 0.20}, {0.52, 0.24, 0.55}, {0.85, 0.62, 0.30}, {0.35, 0.50, 0.28}}
	const rows = 7
	for row := range rows { // farthest first
		near := float64(row) / (rows - 1)
		foot := seabed + 0.035 + 0.33*math.Pow(near, 1.3)
		far := float32(9 - 7.2*near)
		size := 0.045 + 0.085*near
		for range int((5 + 3*(1-near)) * c.aspect) {
			u := r.Float64()*2 - 1
			side := math.Abs(u)
			if r.Float64() > 0.12+1.1*side*side {
				continue
			}
			x, y := (u+1)/2*c.aspect, foot+between(-0.02, 0.03)
			s := size * between(0.7, 1.4) * (0.7 + 0.7*side)
			hue := hues[r.IntN(len(hues))]
			c.dome(x, y, s*1.5, s*1.0, far+0.1, rgb{0.26, 0.21, 0.22}, 0, r.Float64()*50) // the rock it grows on
			y -= s * 0.75
			switch kind := r.IntN(5); kind {
			case 0:
				c.dome(x, y+s*0.3, s*0.8, s*0.75, far, hue, 1, r.Float64()*50)
			case 1, 2:
				for b := range 5 {
					c.stag(x+s*0.12*float64(b-2), y+s*0.3, -math.Pi/2+0.34*float64(b-2)+between(-0.15, 0.15), s*0.62, s*0.085, far, hue, 3, r)
				}
			case 3:
				c.fan(x, y+s*0.3, s*1.05, far, mix(hue, rgb{0.62, 0.12, 0.60}, 0.6), r.Float64()*50)
			default:
				for b := range 4 {
					h := s * between(0.5, 1.1)
					c.tube(x+s*0.24*(float64(b)-1.5), y+s*0.35, h, s*0.11, far-0.01*float32(b), mix(hue, rgb{0.90, 0.60, 0.12}, 0.5))
				}
			}
		}
	}
}

func (c *reef) each(x0, y0, x1, y1 float64, f func(i, j int, x, y float64)) {
	ph := float64(c.ph)
	for j := max(0, int(y0*ph)); j <= min(c.ph-1, int(y1*ph)); j++ {
		for i := max(0, int(x0*ph)); i <= min(c.pw-1, int(x1*ph)); i++ {
			f(i, j, (float64(i)+0.5)/ph, (float64(j)+0.5)/ph)
		}
	}
}

// dome is a boulder, or with folds a brain coral.
func (c *reef) dome(x, y, wide, tall float64, far float32, col rgb, folds, seed float64) {
	c.each(x-wide, y-tall, x+wide, y+tall*0.25, func(i, j int, px, py float64) {
		u, v := (px-x)/wide, (py-y)/tall
		lump := 0.22 * float64(fbm(float32(u*2.5+seed), float32(v*2.5), 3)-0.5) * 2
		d := u*u + v*v
		if d > 1+lump {
			return
		}
		up := float32(max(0, 0.25-0.85*v+0.5*lump))
		tex := fbm(float32(px*55+seed), float32(py*55), 3)
		shade := col.times(0.55 + 0.9*tex)
		if folds > 0 {
			shade = col.times(0.5 + 0.75*float32(math.Abs(math.Sin(9*float64(fbm(float32(u*2.6+seed), float32(v*2.6), 2))*2))))
		} else if tex > 0.56 { // crusts of pink algae
			shade = mix(shade, rgb{0.62, 0.28, 0.42}, 0.6)
		}
		c.put(i, j, matter{shade, up, far, float32(px) * far, float32(py) * far})
	})
}

// stag is a branch of staghorn coral, forking, paler at its tips.
func (c *reef) stag(x, y, angle, long, wide float64, far float32, col rgb, forks int, r *rand.Rand) {
	sin, cos := math.Sincos(angle)
	x1, y1 := x+cos*long, y+sin*long
	wide = max(wide, 0.55/float64(c.ph))
	c.each(min(x, x1)-wide, min(y, y1)-wide, max(x, x1)+wide, max(y, y1)+wide, func(i, j int, px, py float64) {
		u := max(0, min(1, ((px-x)*cos+(py-y)*sin)/long))
		off := (py-y)*cos - (px-x)*sin
		if math.Hypot(px-x-cos*long*u, py-y-sin*long*u) > wide {
			return
		}
		tip := float32(u) * 0.4
		if forks > 0 {
			tip = 0
		}
		c.put(i, j, matter{mix(col, rgb{0.95, 0.90, 0.80}, tip), float32(0.45 - 0.4*off/wide*cos + 0.2*u), far, float32(px) * far, float32(py) * far})
	})
	if forks > 0 {
		for _, side := range []float64{-1, 1} {
			c.stag(x1, y1, angle+side*(0.25+0.4*r.Float64()), long*(0.55+0.25*r.Float64()), wide*0.8, far, col, forks-1, r)
		}
	}
}

// fan is a sea fan: a flat net of fine branches.
func (c *reef) fan(x, y, size float64, far float32, col rgb, seed float64) {
	c.each(x-size, y-size, x+size, y, func(i, j int, px, py float64) {
		u, v := (px-x)/size, (y-py)/size
		d, a := math.Hypot(u, v), math.Atan2(u, v)
		edge := 0.85 + 0.2*float64(noise2(float32(a*4+seed), 1))
		if d > edge || math.Abs(a) > 1.25 {
			return
		}
		vein := math.Abs(math.Sin(a*13 + 2.5*float64(noise2(float32(d*6+seed), float32(a*3)))))
		if vein < 0.28 && d > 0.25 {
			return // you can see through it
		}
		c.put(i, j, matter{col.times(float32(0.6 + 0.6*vein)), 0.55, far, float32(px) * far, float32(py) * far})
	})
}

// tube is a sponge: a column, dark inside its mouth.
func (c *reef) tube(x, y, tall, wide float64, far float32, col rgb) {
	c.each(x-wide, y-tall-wide, x+wide, y, func(i, j int, px, py float64) {
		u, top := (px-x)/wide, y-tall
		if py < top-wide*0.45*math.Sqrt(max(0, 1-u*u)) {
			return
		}
		m := matter{col.times(float32(1.05 - 0.6*u*u)), 0.5, far, float32(px) * far, float32(py) * far}
		if mouth := (py - top) / (wide * 0.4); u*u*1.6+mouth*mouth < 1 {
			m.col = col.times(0.12)
		}
		c.put(i, j, m)
	})
}

// caustic is the net of light the waves throw at a place: bright where
// two sets of wandering lines run together.
func caustic(x, z, t float32) float32 {
	x, z = x+0.5*noise2(z*1.3, t*0.35), z+0.5*noise2(x*1.3+7, t*0.35)
	a := 1 - abs32(2*noise2(x*2.1+t*0.22, z*2.1+t*0.10)-1)
	b := 1 - abs32(2*noise2(x*2.7-t*0.17+5, z*2.7+t*0.16)-1)
	n := a * b
	n *= n
	return 0.42 + 2.6*n*n*n
}

func abs32(x float32) float32 { return max(x, -x) }

func (c *reef) paint(px []colorful.Color, m moment) {
	t := float32(math.Mod(m.t, 20000))
	ph := float32(c.ph)
	sunX := float32(c.aspect) * 0.62
	flare := 1 + float32(swell(m.cheer, 0.6, 5))*0.8
	parallel(c.ph, func(j int) {
		y := (float32(j) + 0.5) / ph
		for i := range c.pw {
			x := (float32(i) + 0.5) / ph
			k := j*c.pw + i
			s := &c.solid[k]
			near, l := c.near[k], c.water[k]
			if roof := 0.20 - y; roof > 0 { // the surface, from below
				d := 0.2 / (roof + 0.02)
				w := fbm(x*d*1.3-t*0.12, d*2.2+t*0.35, 3)
				glint := smooth32(0.5, 0.74, w)
				l = mix(l, rgb{0.75, 1.9, 2.1}.times(0.35+1.9*near*flare), glint*smooth32(0, 0.12, roof)*0.9)
			}
			if s.far > 0 {
				light := rgb{1.05, 1.25, 1.25}.times(s.up * caustic(s.x, s.z, t) * 1.15 * flare).add(rgb{0.16, 0.34, 0.46})
				l = c.a[k].mul(light).add(c.b[k])
			}
			c.light[k] = l
		}
	})
	c.grass(m)
	for i := range c.fish {
		c.swim(&c.fish[i], m)
	}
	c.visitors(m)
	c.bubbles(m)
	hw := (c.pw + 1) / 2
	parallel((c.ph+1)/2, func(j int) { // shafts, fanning out from over the surface
		y := (float32(j*2) + 1) / ph
		for i := range hw {
			a := ((float32(i*2)+1)/ph - sunX) / (y + 0.45)
			s := noise2(a*9+t*0.16, t*0.12) * noise2(a*21-t*0.13, 4+t*0.17)
			c.beams[j*hw+i] = smooth32(0.22, 0.75, s) * exp32(-y*1.7) * exp32(-a*a*1.1) * 0.85 * flare
		}
	})
	parallel(c.ph, func(j int) {
		r0 := j / 2 * hw
		r1 := min((c.ph+1)/2-1, (j+1)/2) * hw
		for i := range c.pw {
			i1 := min(hw-1, (i+1)/2)
			s := 0.25 * (c.beams[r0+i/2] + c.beams[r0+i1] + c.beams[r1+i/2] + c.beams[r1+i1])
			k := j*c.pw + i
			c.light[k] = c.light[k].add(rgb{0.32, 0.85, 0.88}.times(s))
		}
	})
	c.bloom(0.8, 24)
	c.expose(px, 0.4)
}

// grass is tall weed, swaying from the foot up.
func (c *reef) grass(m moment) {
	push := 0.05 * swell(m.nudge, 0.6, 4)
	for _, w := range c.weeds {
		const joints = 24
		x, y := w.x, w.foot
		step := w.tall / joints
		for s := range joints {
			f := float64(s) / joints
			lean := (0.16*math.Sin(m.t*0.55+w.phase-f*2.6)+0.07*math.Sin(m.t*1.1+2*w.phase-f*5))*f + push*f*4
			nx, ny := x+step*math.Sin(lean*1.6), y-step*math.Cos(lean)
			col := mix(rgb{0.10, 0.13, 0.03}, rgb{0.42, 0.44, 0.08}, float32(f))
			lit := col.mul(rgb{1.1, 1.3, 1.1}.times(0.35 + 0.75*float32(f)))
			c.blade(x, y, nx-x, ny-y, 0.004, through(lit, w.far, 0.4), false)
			side := float64(1 - 2*(s%2))
			flap := 0.25 * math.Sin(m.t*0.9+w.phase+float64(s)*0.8)
			a := -math.Pi/2 + lean + side*(0.75+flap)
			long := 0.075 * (1 - 0.45*f)
			c.blade(x, y, long*math.Cos(a), long*math.Sin(a), 0.011, through(lit.times(1.25+0.3*float32(flap)), w.far, 0.4), true)
			x, y = nx, ny
		}
	}
}

// blade draws a stem from x, y along dx, dy, or a leaf.
func (c *reef) blade(x, y, dx, dy, wide float64, col rgb, leaf bool) {
	ph := float64(c.ph)
	long := math.Hypot(dx, dy)
	if long == 0 {
		return
	}
	ax, ay := dx/long, dy/long
	c.each(min(x, x+dx)-wide-0.01, min(y, y+dy)-wide-0.01, max(x, x+dx)+wide+0.01, max(y, y+dy)+wide+0.01, func(i, j int, px, py float64) {
		u := ((px-x)*ax + (py-y)*ay) / long
		if u < 0 || u > 1 {
			return
		}
		w := wide
		if leaf {
			w *= float64(leafWide[int(u*256)])
		}
		off := math.Abs((py-y)*ax - (px-x)*ay)
		if cov := min(1, (w-off)*ph+0.5); cov > 0 {
			c.over(j*c.pw+i, float32(cov), col)
		}
	})
}

// swim draws a fish where it's got to.
func (c *reef) swim(f *fish, m moment) {
	lap := c.aspect + 0.8
	// a card went: they bolt, then drift back
	bolt := 0.10 * swell(m.nudge, 0.35, 5) * math.Copysign(1, f.speed)
	x := math.Mod(f.x*lap+f.speed*m.t, lap)
	if x < 0 {
		x += lap
	}
	x += f.dx - 0.4 + 0.012*math.Sin(m.t*0.5+f.ahead) + bolt*(1+0.5*math.Sin(f.ahead))
	y := f.y + f.dy + 0.016*math.Sin(m.t*0.37+f.phase) + 0.006*math.Sin(m.t*0.9+f.ahead)
	tilt := 0.12 * math.Cos(m.t*0.37+f.phase)
	c.body(f.kind, x, y, f.size, math.Copysign(1, f.speed), tilt, m.t*7+f.phase, f.far)
}

// body draws a fish of a kind, size long, facing way (±1).
func (c *reef) body(kind int, x, y, size, way, tilt, beat float64, far float32) {
	ph := float64(c.ph)
	half := size / 2
	tall := []float64{0.62, 0.36, 0.46, 0.34, 0.26}[kind] * half
	c.each(x-half*1.3, y-half, x+half*1.3, y+half, func(i, j int, px, py float64) {
		dx, dy := (px-x)*way, py-y-tilt*(px-x)*way
		u := dx / half // 1 at the nose, -1 at the tail's root
		dy += 0.10 * half * math.Sin(beat+u*2) * max(0, 0.3-u)
		v := dy / tall
		var edge float64
		if u > -0.72 {
			edge = math.Pow(max(0, 1-math.Pow(math.Abs((u+0.02)/1.0), 2.2)), 0.62)
		} else if u > -1.25 { // the tail, forked
			edge = 0.28 + (-0.72-u)*1.25
			if u < -1.05 && math.Abs(v) < 0.35 {
				return
			}
		}
		cov := float32(min(1, (edge-math.Abs(v))*tall*ph+0.5))
		if cov <= 0 || edge == 0 {
			return
		}
		var col rgb
		switch kind {
		case 0: // yellow tang
			col = rgb{1.05, 0.78, 0.05}
		case 1: // blue tang, yellow at the tail
			col = rgb{0.06, 0.22, 0.95}
			if u < -0.72 {
				col = rgb{1.0, 0.80, 0.08}
			} else if v > -0.5 && v < 0.1 && u < 0.35 {
				col = rgb{0.02, 0.03, 0.12}
			}
		case 2: // clownfish
			col = rgb{1.15, 0.34, 0.03}
			if a := math.Abs(u - 0.48); a < 0.12 || math.Abs(u+0.08) < 0.14 || math.Abs(u+0.66) < 0.08 {
				col = rgb{1.1, 1.1, 1.05}
			}
		case 3: // anthias
			col = mix(rgb{1.0, 0.36, 0.30}, rgb{0.75, 0.28, 0.80}, float32(max(0, min(1, 0.5+v*0.6))))
		default: // silver
			col = rgb{0.70, 0.85, 0.95}
		}
		// lit from above, and shaded along the belly
		lit := float32(1.05 - 0.55*v)
		if v > 0.2 && kind == 4 {
			lit = 1.2
		}
		if eu, ev := (u-0.66)*half*ph, (v+0.12)*tall*ph; size*ph > 6 && eu*eu+ev*ev < 0.4 {
			lit = 0.06 // its eye
		}
		k := j*c.pw + i
		c.over(k, cov, through(col.mul(rgb{0.95, 1.1, 1.1}).times(lit), far, 0.35))
	})
}

// visitors are good news: a shoal of silver fish streams past.
func (c *reef) visitors(m moment) {
	if m.cheer > 9 {
		return
	}
	for n := range 60 {
		f := float64(n)
		a, b := frac(f*0.618), frac(f*0.7549+0.2)
		x := -0.9*a - 0.1 + m.cheer*(c.aspect+1.4)/6.5
		y := 0.40 + 0.22*(b-0.5) + 0.07*math.Sin(x*3+m.cheer*0.8)
		c.body(4, x, y, 0.045+0.02*b, 1, 0.2*math.Cos(x*3+m.cheer*0.8), m.t*11+f, float32(2.5+3*a))
	}
}

// bubbles rise in threes and fours now and then, and all at once when a
// card goes.
func (c *reef) bubbles(m moment) {
	ph := float64(c.ph)
	draw := func(x, y, r float64) {
		c.each(x-r-0.01, y-r-0.01, x+r+0.01, y+r+0.01, func(i, j int, px, py float64) {
			d := math.Hypot(px-x, py-y) * ph
			if cov := min(1, r*ph-d+0.5); cov > 0 {
				k := j*c.pw + i
				shine := float32(0.25 + 0.6*d/(r*ph+0.1))
				if py < y {
					shine *= 1.5
				}
				c.light[k] = c.light[k].add(rgb{0.35, 0.75, 0.85}.times(float32(cov) * shine * 0.7))
			}
		})
	}
	for n := range 14 {
		f := float64(n)
		at := []float64{0.17, 0.83, 0.5}[n%3]
		p := frac(m.t/9 + float64(n%3)*0.37 + 0.012*f)
		y := 0.95 - 1.1*p
		draw(c.aspect*at+0.012*math.Sin(y*25+f)+0.01*math.Sin(f*9), y, 0.005+0.004*frac(f*0.618))
	}
	if m.nudge < 5 {
		for n := range 40 {
			f := float64(n)
			y := 1.02 - m.nudge*(0.22+0.16*frac(f*0.618))
			draw(c.aspect*frac(f*0.7549)+0.015*math.Sin(y*22+f), y, 0.004+0.010*frac(f*0.271))
		}
	}
}

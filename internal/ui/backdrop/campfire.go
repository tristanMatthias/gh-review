package backdrop

import (
	"math"
	"math/rand/v2"

	"github.com/lucasb-eyer/go-colorful"
)

// The campfire: a clearing in the woods at night.
//
// The fire is the only light, so everything else is how it falls: less
// with the square of the distance, only on the sides of the trunks and
// stones that face it, and never quite still. Flame is soot glowing with
// heat, so its colour is its temperature: white-yellow at the heart, then
// orange, then a dull red where it cools.
//
// What doesn't move is drawn once, as what colour it is and which way it
// faces; each frame lights it.
type campfire struct {
	canvas
	stars       []star
	solid       []lump
	night       []rgb // the sky, which never changes
	fireX       float64
	sparks      []spark
	left, right int // the columns flames can reach
}

// lump is what's at a pixel that doesn't move: nothing where it's sky.
type lump struct {
	col        rgb
	nx, ny, nz float32 // which way it faces: right, down, to the eye
	back       float32 // how far behind the fire, in heights
	there      float32
	ember      float32 // how hot it is itself
}

type spark struct{ phase, every, side, drift, size float64 }

const hearth = 0.87 // where the fire stands, in heights

func newCampfire(pw, ph int) painter {
	c := &campfire{canvas: newCanvas(pw, ph), solid: make([]lump, pw*ph)}
	c.fireX = c.aspect * 0.5
	r := rand.New(rand.NewPCG(6, 28))
	c.stars = c.starry(r, 0.62)
	c.left, c.right = max(0, int((c.fireX-0.36)*float64(ph))), min(pw, int((c.fireX+0.36)*float64(ph)))
	c.night = make([]rgb, pw*ph)
	parallel(c.ph, func(j int) {
		y := (float32(j) + 0.5) / float32(ph)
		sky := mix(rgb{0.004, 0.007, 0.020}, rgb{0.016, 0.022, 0.040}, smooth32(0, 0.6, y))
		for i := range c.pw {
			x := (float32(i) + 0.5) / float32(ph)
			c.night[j*c.pw+i] = sky.add(rgb{0.012, 0.012, 0.018}.times(smooth32(0.5, 0.8, fbm(x*1.6-y*2, y*1.8+x, 3))))
		}
	})
	c.woods(r)
	for range 70 {
		c.sparks = append(c.sparks, spark{r.Float64(), 2.2 + 3*r.Float64(), r.Float64()*2 - 1, r.Float64() * 6.3, r.Float64()})
	}
	return c
}

// woods is the ground, the trees, the ring of stones and the logs.
func (c *campfire) woods(r *rand.Rand) {
	ph := float64(c.ph)
	between := func(a, b float64) float64 { return a + (b-a)*r.Float64() }
	ground := 0.71
	for j := range c.ph {
		y := (float64(j) + 0.5) / ph
		for i := range c.pw {
			x := (float64(i) + 0.5) / ph
			// the far trees, one dark mass against the sky
			edge := 0.46 - 0.20*float64(fbm(float32(x*2.1), 4, 2)) + 0.10*float64(fbm(float32(x*16), 7, 3)) - 0.10*math.Pow(math.Abs(x/c.aspect-0.5)*2, 2)
			l := &c.solid[j*c.pw+i]
			if y > edge {
				*l = lump{col: rgb{0.050, 0.060, 0.030}.times(0.5 + fbm(float32(x*26), float32(y*26), 3)), nz: 0.6, ny: -0.2, back: 1.5, there: float32(max(0, min(1, (y-edge)*ph*0.5+0.3)))}
			}
			if y > ground {
				deep := (hearth - y) * 2.4 // how far behind the fire
				// litter: leaves, twigs and earth
				n := fbm(float32(x*34), float32(y*70), 3)
				leaf := smooth32(0.55, 0.75, noise2(float32(x*60), float32(y*110)))
				*l = lump{col: mix(rgb{0.12, 0.085, 0.050}, rgb{0.34, 0.19, 0.08}, leaf).times(0.45 + 1.1*n), ny: -0.8, nx: (n - 0.5) * 0.9, nz: 0.5, back: float32(deep), there: 1}
			}
		}
	}
	// trunks, farthest first
	for n := range int(13 * c.aspect) {
		near := float64(n) / (13 * c.aspect)
		x := r.Float64() * c.aspect
		if math.Abs(x-c.fireX) < 0.10+0.42*near { // the clearing
			continue
		}
		wide, foot := 0.010+0.040*near*near+0.006*r.Float64(), ground+0.01+0.10*near*near
		c.trunk(x, wide, foot, between(-0.05, 0.05), float32(1.1-1.0*near), r)
	}
	for _, at := range []float64{-0.24, -0.17, -0.09, 0, 0.09, 0.17, 0.24} { // stones round the back, then the front
		c.stone(c.fireX+at, hearth-0.035*math.Sqrt(1-at*at/0.07), between(0.024, 0.034), 0.06, r)
	}
	c.log(c.fireX-0.17, hearth+0.015, c.fireX+0.10, hearth-0.055, 0.019)
	c.log(c.fireX+0.18, hearth+0.010, c.fireX-0.09, hearth-0.060, 0.021)
	c.log(c.fireX-0.10, hearth+0.030, c.fireX+0.15, hearth+0.020, 0.018)
	for _, at := range []float64{-0.25, -0.18, -0.10, -0.01, 0.08, 0.17, 0.25} {
		c.stone(c.fireX+at+between(-0.01, 0.01), hearth+0.02+0.045*math.Sqrt(1-at*at/0.07), between(0.028, 0.040), -0.07, r)
	}
}

func (c *campfire) set(i, j int, cov float64, l lump) {
	if i < 0 || i >= c.pw || j < 0 || j >= c.ph || cov <= 0 {
		return
	}
	at := &c.solid[j*c.pw+i]
	f := float32(min(1, cov))
	if at.there == 0 {
		l.there = f
		*at = l
		return
	}
	l.there = max(at.there, f)
	l.col, l.ember = mix(at.col, l.col, f), l.ember*f
	if f < 0.5 {
		l.nx, l.ny, l.nz, l.back = at.nx, at.ny, at.nz, at.back
	}
	*at = l
}

func (c *campfire) trunk(x, wide, foot, lean float64, back float32, r *rand.Rand) {
	ph := float64(c.ph)
	seed := r.Float64() * 90
	for j := range min(c.ph, int(foot*ph)+1) {
		y := (float64(j) + 0.5) / ph
		w := wide * (0.75 + 0.25*y/foot + 0.5*math.Exp(-(foot-y)*28))
		cx := x + lean*(foot-y) + 0.006*math.Sin(y*7+seed)
		for i := int((cx-w)*ph - 1); i <= int((cx+w)*ph+1); i++ {
			u := ((float64(i)+0.5)/ph - cx) / w
			cov := (1-math.Abs(u))*w*ph + 0.5
			u = max(-0.98, min(0.98, u))
			// bark, in long plates with cracks between
			bark := fbm(float32(u*3.2+seed), float32(y*11), 3)
			col := mix(rgb{0.085, 0.060, 0.042}, rgb{0.36, 0.26, 0.18}, smooth32(0.35, 0.7, bark))
			c.set(i, j, cov, lump{col: col, nx: float32(u) + (bark-0.5)*0.5, nz: float32(math.Sqrt(1 - u*u)), back: back})
		}
	}
}

func (c *campfire) stone(x, y, size float64, back float32, r *rand.Rand) {
	ph := float64(c.ph)
	seed, tall := float32(r.Float64()*90), size*(0.65+0.2*r.Float64())
	grey := rgb{0.30, 0.27, 0.25}.times(0.7 + 0.6*float32(r.Float64()))
	for j := int((y-tall)*ph - 1); j <= int((y+tall*0.6)*ph+1); j++ {
		for i := int((x-size)*ph - 1); i <= int((x+size)*ph+1); i++ {
			u, v := ((float64(i)+0.5)/ph-x)/size, ((float64(j)+0.5)/ph-y)/tall
			d := math.Pow(math.Abs(u), 2.4) + math.Pow(math.Abs(v), 2.4)
			n := fbm(float32(u*2)+seed, float32(v*2), 3)
			c.set(i, j, (1-d)*size*ph*0.6+0.5, lump{col: grey.times(0.6 + 0.8*n), nx: float32(u), ny: float32(v) * 0.9, nz: float32(math.Sqrt(max(0, 1-d))), back: back})
		}
	}
}

// log is a charred length of wood, glowing in its cracks.
func (c *campfire) log(x0, y0, x1, y1, wide float64) {
	ph := float64(c.ph)
	long := math.Hypot(x1-x0, y1-y0)
	ax, ay := (x1-x0)/long, (y1-y0)/long
	for j := int((min(y0, y1)-wide)*ph - 1); j <= int((max(y0, y1)+wide)*ph+1); j++ {
		for i := int((min(x0, x1)-wide)*ph - 1); i <= int((max(x0, x1)+wide)*ph+1); i++ {
			dx, dy := (float64(i)+0.5)/ph-x0, (float64(j)+0.5)/ph-y0
			u := max(0, min(long, dx*ax+dy*ay))
			d := math.Hypot(dx-ax*u, dy-ay*u)
			off := (dy*ax - dx*ay) / wide
			crack := fbm(float32(u*48+x0*9), float32(off*1.6), 3)
			burnt := math.Exp(-(dx + x0 - c.fireX) * (dx + x0 - c.fireX) / 0.0072)
			hot := smooth32(0.46, 0.64, crack) * float32(burnt)
			col := mix(rgb{0.22, 0.14, 0.08}, rgb{0.020, 0.016, 0.014}, float32(burnt))
			c.set(i, j, (wide-d)*ph+0.5, lump{col: col.times(0.6 + 0.8*crack), nx: float32(-ay * off), ny: float32(ax * off), nz: float32(math.Sqrt(max(0, 1-off*off))), ember: hot})
		}
	}
}

// heatCol is the light of soot at a heat of 0–1, about 1000 to 2100 K:
// the hotter, the paler and far the brighter.
func heatCol(h float32) rgb {
	h = clamp01(h)
	bright := 0.10 + 3.6*h*h*h
	return rgb{1.15, 0.17 + 0.56*h, 0.010 + 0.26*h*h*h}.times(bright)
}

func (c *campfire) paint(px []colorful.Color, m moment) {
	t := float32(math.Mod(m.t, 5000))
	ph := float32(c.ph)
	// never quite steady, and the light moves as the flames do
	stir := float32(swell(m.nudge, 0.15, 2.5))
	flick := 0.80 + 0.42*noise2(t*5.5, 1)*noise2(t*2.3, 7)*1.6 + 0.10*noise2(t*13, 3) + 0.5*stir
	lx := float32(c.fireX) + 0.05*(noise2(t*3.1, 11)-0.5)
	ly := float32(hearth) - 0.13 - 0.05*noise2(t*4.2, 13)
	copy(c.light, c.night)
	c.shine(c.stars, m.t)
	c.shoot(m.cheer, c.aspect*0.85, 0.05)
	c.shoot(m.cheer-0.7, c.aspect*0.5, 0.08)
	parallel(c.ph, func(j int) {
		y := (float32(j) + 0.5) / ph
		for i := range c.pw {
			k := j*c.pw + i
			s := &c.solid[k]
			if s.there > 0 {
				x := (float32(i) + 0.5) / ph
				dx, dy, dz := lx-x, ly-y, s.back
				d2 := dx*dx + dy*dy + dz*dz
				d := sqrt32(d2) + 1e-3
				// back is away from the eye, so what's behind is lit in front
				face := max(0, (s.nx*dx+s.ny*dy+s.nz*dz)/d)
				fall := flick * 0.30 / (d2 + 0.022)
				l := s.col.mul(rgb{1.5, 0.62, 0.20}.times(fall * (face + 0.06))).add(s.col.mul(rgb{0.05, 0.08, 0.14}))
				if s.ember > 0 {
					breath := 0.55 + 0.6*noise2(x*30+t*0.7, y*30-t*0.4) + 0.5*stir
					l = l.add(heatCol(s.ember * breath).times(0.9))
				}
				c.over(k, s.there, l)
			}
			if i >= c.left && i < c.right {
				c.light[k] = c.flame(c.light[k], (float32(i)+0.5)/ph-float32(c.fireX), float32(hearth)-y, t, stir)
			}
		}
	})
	c.fly(m)
	c.bloom(0.55, 15)
	c.expose(px, 0.5)
}

// flame is the fire over what's behind it, at x across and up from the
// hearth.
func (c *campfire) flame(behind rgb, x, up, t, stir float32) rgb {
	if up < -0.04 || up > 0.66 {
		return behind
	}
	tall := 0.40 + 0.10*noise2(t*1.4, 21) + 0.10*stir
	u := (up + 0.03) / tall
	// pulled about as it rises, more the higher it is
	sway := (noise2(up*4.5-t*2.1, t*0.5)-0.5)*0.16 + (noise2(x*9+3, up*9-t*3.6)-0.5)*0.085
	x += sway * clamp01(u*1.5)
	// tongues: each its own height and place, licking up
	var body float32
	for n, at := range [5]float32{-0.100, -0.048, 0.004, 0.056, 0.104} {
		f := float32(n)
		h := (0.55 + 0.75*noise2(t*(1.5+0.2*f)+f*9, f*5)) * (1 - 2.4*abs32(at))
		v := u / max(0.1, h)
		if v >= 1.05 {
			continue
		}
		wide := 0.058 * sqrt32(max(0, 1.05-v)) * (0.75 + 0.6*clamp01(v*5)*(1-v))
		d := (x - at*(1-0.45*clamp01(v))) / max(0.004, wide)
		body += max(0, 1-d*d) * (1.12 - 0.55*v)
	}
	if body <= 0 {
		return behind
	}
	lick := fbm(x*15, up*9-t*3.3, 4)
	lick = 0.5 + (lick-0.5)*1.5
	heat := 0.95*min(1, body) + (lick-0.55)*(1.1+1.2*u) - 0.30*u
	heat -= 1.6 * max(0, 0.06-up) / 0.1 * (x * x / 0.004) // rounded off at the foot
	if heat <= 0.05 {
		return behind
	}
	edge := smooth32(0.05, 0.30, heat)
	l := heatCol(0.20 + 0.60*heat*(1-0.40*u))
	return behind.times(1 - 0.6*edge).add(l.times(edge * 1.05))
}

// fly sends the sparks up, cooling as they go.
func (c *campfire) fly(m moment) {
	ph := float64(c.ph)
	one := func(age, life, side, drift, size, kick float64) {
		p := age / life
		if p < 0 || p > 1 {
			return
		}
		y := hearth - 0.08 - (0.85+0.5*kick)*math.Pow(p, 0.8)*(0.55+0.45*size)
		wander := 0.05*math.Sin(age*2.3+drift) + 0.025*math.Sin(age*5.1+2*drift)
		x := c.fireX + side*(0.06+0.22*p*(1+1.2*kick)) + wander*p*1.8
		i, j := int(x*ph), int(y*ph)
		if i < 0 || i >= c.pw || j < 0 || j >= c.ph {
			return
		}
		on := float32((1 - p) * (0.65 + 0.35*math.Sin(age*17+drift)))
		c.light[j*c.pw+i] = c.light[j*c.pw+i].add(heatCol(0.85 - 0.5*float32(p)).times(on * float32(1.1+0.9*size)))
	}
	for _, s := range c.sparks {
		cycle := m.t/s.every + s.phase
		if n := math.Floor(cycle); frac(n*0.618+s.drift) < 0.6 { // not every time
			one(frac(cycle)*s.every, s.every, s.side, s.drift+n, s.size, 0)
		}
	}
	for _, since := range []float64{m.nudge, m.cheer} { // a log shifts: up they all go
		if since < 5 {
			for n := range 110 {
				f := float64(n)
				one(since-0.25*frac(f*0.31), 1.6+2.4*frac(f*0.618), 2*frac(f*0.7549)-1, f, frac(f*0.271), 1)
			}
		}
	}
}

package backdrop

import (
	"math"
	"math/rand/v2"
	"slices"
	"sync"

	"github.com/lucasb-eyer/go-colorful"
)

// The Amazon in flood: drifting between the trees of the igapó, the forest
// the river stands in for half the year, under its canopy.
//
// Only a twentieth of the light gets down here. What does has come through
// leaves, so it's green, and it's in shafts and flecks; the wet air glows
// with it, so each row of trees is paler than the last. The water's black
// as tea, and so still that everything's in it twice.
//
// Trees and plants are flat, each at its own distance, sorted and drawn
// from the farthest; what's below the waterline is drawn as its own
// reflection. Leaves are drawn once, big, and scaled.
type jungle struct {
	canvas
	things []thing // by distance, as they are at the start
	order  []placed
	plants *[plantKinds]*sprite
}

// thing is something standing in the water or hanging over it.
type thing struct {
	x, y, z   float64 // across, up to its foot (or for a vine, its top), and ahead
	size      float64 // a trunk's radius, or how tall a plant is
	kind      int
	flip      bool
	seed      float32
	lean      float64
	tint      float32
	overgrown bool
}

const (
	palm = iota
	broad
	fern
	vine
	bough
	plantKinds
	trunk
)

// placed is a thing where it is this frame: in pixels, dist ahead.
type placed struct {
	*thing
	sx, scale, dist float64
	fog, there      float32 // there: things right by you fade as you pass
}

const (
	jungleLine = 0.56 // the horizon
	jungleLoop = 32.0 // how far before the trees come round again
	eyeUp      = 0.42 // over the water
	roof       = 3.4  // the canopy's height over the eye
)

// sprite is a plant: how much of each place it covers, and how light its
// leaves are there; with smaller copies, for farther off.
type sprite struct {
	size int
	px   [][2]float32
	ends [][2]int // the first and last of each row that cover anything
	less *sprite
}

const spriteSize = 256

// leaf draws a leaf from x, y (0–1) along an angle, curving by curl,
// lightest along its rib and towards its tip.
func (s *sprite) leaf(x, y, angle, long, wide, curl float64, light float32) {
	n := float64(s.size)
	steps := int(long*n*1.5) + 2
	for k := range steps {
		u := float64(k) / float64(steps-1)
		a := angle + curl*u
		x, y = x+math.Cos(a)*long/float64(steps), y+math.Sin(a)*long/float64(steps)
		w := wide * math.Sqrt(math.Sin(math.Pi*min(1, 0.06+0.94*u))) * n
		nx, ny := -math.Sin(a), math.Cos(a)
		for v := -w - 0.5; v <= w+0.5; v += 0.5 {
			i, j := int(x*n+nx*v), int(y*n+ny*v)
			if i < 0 || j < 0 || i >= s.size || j >= s.size {
				continue
			}
			p := &s.px[j*s.size+i]
			cov := clamp01(float32(w-math.Abs(v)) + 0.6)
			side := float32(v / (w + 0.5))
			// one half of a leaf tilts to the light, the other away
			l := light * (0.72 + 0.28*float32(u) + 0.22*side + 0.30*max(0, 1-6*abs32(side)))
			if w > 2 { // veins, off the rib
				l *= 0.90 + 0.20*float32(sinq((u*long*1.1-math.Abs(v)/n*0.8)*190))
			}
			p[1] += (l - p[1]) * cov
			p[0] = max(p[0], cov)
		}
	}
}

// frond is a rib with leaflets down both sides.
func (s *sprite) frond(x, y, angle, long, curl, leaflet float64, light float32) {
	const n = 26
	for k := range n {
		u := float64(k) / n
		a := angle + curl*u
		x, y = x+math.Cos(a)*long/n, y+math.Sin(a)*long/n
		if u < 0.10 {
			s.leaf(x, y, a, long/n*2, 0.004, 0, light*0.8)
			continue
		}
		l := leaflet * math.Sin(math.Pi*(0.12+0.85*u))
		for _, side := range []float64{-1, 1} {
			s.leaf(x, y, a+side*(1.15-0.5*u), l, 0.0016+l*0.026, -side*0.3+0.35*math.Cos(a), light*(0.9+0.2*float32(side)))
		}
	}
}

var bakePlants = sync.OnceValue(func() *[plantKinds]*sprite {
	var out [plantKinds]*sprite
	parallel(plantKinds, func(kind int) {
		s := &sprite{size: spriteSize, px: make([][2]float32, spriteSize*spriteSize)}
		r := rand.New(rand.NewPCG(uint64(kind), 77))
		between := func(a, b float64) float64 { return a + (b-a)*r.Float64() }
		switch kind {
		case palm: // fronds arching out of one crown
			s.leaf(0.5, 1.0, -math.Pi/2, 0.50, 0.011, 0.05, 0.35)
			for n := range 15 {
				a := -math.Pi/2 + (float64((n*7)%15)/14-0.5)*3.7
				side := math.Copysign(1, math.Cos(a))
				s.frond(0.5, 0.50, a, between(0.40, 0.50), side*between(0.9, 1.5), between(0.11, 0.15), float32(0.45+0.6*float64(n)/15))
			}
		case broad: // big paddles on long stems, like heliconia
			for n := range 26 {
				a := -math.Pi/2 + between(-0.85, 0.85)
				up := between(0.25, 0.55)
				x, y := 0.5+between(-0.08, 0.08), 1.0
				s.leaf(x, y, a, up, 0.006, 0, 0.35)
				s.leaf(x+math.Cos(a)*up, y+math.Sin(a)*up, a+between(-0.2, 0.2), between(0.26, 0.42), between(0.022, 0.038), math.Copysign(between(0.4, 1.2), math.Cos(a)), float32(0.35+0.70*float64(n)/26))
			}
		case fern: // a low burst
			for n := range 19 {
				a := -math.Pi/2 + (float64((n*8)%19)/18-0.5)*2.9
				s.frond(0.5, 1.0, a, between(0.50, 0.74), math.Copysign(between(0.4, 1.1), math.Cos(a)), between(0.07, 0.10), float32(0.40+0.65*float64(n)/19))
			}
		case vine: // ropes with leaves all the way down
			for n := range 7 {
				x, end := between(0.22, 0.78), between(0.35, 0.98)
				sway := between(0, 6)
				for y := 0.0; y < end; y += 0.012 {
					at := x + 0.030*math.Sin(y*7+sway)
					s.leaf(at, y, math.Pi/2, 0.016, 0.0035, 0, 0.30)
					if n%3 != 0 && r.Float64() < 0.55 {
						s.leaf(at, y, math.Pi/2+between(-1.3, 1.3), between(0.03, 0.06), between(0.008, 0.014), 0, float32(between(0.4, 1.05)))
					}
				}
			}
		case bough: // a branch's worth of leaves, for over your head
			for range 420 {
				a, d := between(0, 2*math.Pi), math.Sqrt(r.Float64())
				x, y := 0.5+0.43*d*math.Cos(a), 0.45+0.34*d*math.Sin(a)
				s.leaf(x, y, between(0.2, 2.9), between(0.05, 0.09), between(0.009, 0.016), between(-0.4, 0.4), float32(between(0.35, 1.1)))
			}
		}
		for at := s; at != nil; at = at.less {
			if at.trim(); at.size > 8 {
				at.less = at.half()
			}
		}
		out[kind] = s
	})
	return &out
})

// trim finds where each row starts and ends, with a pixel to spare: most of
// a sprite is nothing.
func (s *sprite) trim() {
	s.ends = make([][2]int, s.size)
	for j := range s.ends {
		s.ends[j] = [2]int{s.size, -1}
		for i := range s.size {
			for row := max(0, j-1); row <= min(s.size-1, j+1); row++ {
				if s.px[row*s.size+i][0] > 0 {
					s.ends[j] = [2]int{min(s.ends[j][0], i-1), max(s.ends[j][1], i+2)}
				}
			}
		}
	}
}

// half is a sprite at half the size.
func (s *sprite) half() *sprite {
	h := &sprite{size: s.size / 2, px: make([][2]float32, s.size*s.size/4)}
	for j := range h.size {
		for i := range h.size {
			var cov, lit float32
			for n := range 4 {
				p := s.px[(j*2+n>>1)*s.size+i*2+n&1]
				cov, lit = cov+p[0], lit+p[0]*p[1]
			}
			if cov > 0 {
				h.px[j*h.size+i] = [2]float32{cov / 4, lit / cov}
			}
		}
	}
	return h
}

// at is how covered, and how light, u, v (0–1) is.
func (s *sprite) at(u, v float32) (cov, lit float32) {
	x, fx := floor32(u*float32(s.size) - 0.5)
	y, fy := floor32(v*float32(s.size) - 0.5)
	for n := range 4 {
		i, j := x+n&1, y+n>>1
		if i < 0 || j < 0 || i >= s.size || j >= s.size {
			continue
		}
		p := s.px[j*s.size+i]
		w := abs32(float32(1-n&1)-fx) * abs32(float32(1-n>>1)-fy) * p[0]
		cov, lit = cov+w, lit+w*p[1]
	}
	if cov > 0 {
		lit /= cov
	}
	return
}

func newJungle(pw, ph int) painter {
	c := &jungle{canvas: newCanvas(pw, ph), plants: bakePlants()}
	r := rand.New(rand.NewPCG(8, 19))
	between := func(a, b float64) float64 { return a + (b-a)*r.Float64() }
	side := func() float64 { return float64(r.IntN(2)*2 - 1) }
	add := func(t thing) {
		t.seed, t.flip, t.tint = float32(between(0, 90)), r.IntN(2) == 0, float32(between(0.7, 1.25))
		c.things = append(c.things, t)
	}
	for n := range 54 { // trees, with a way between them
		z := (float64(n) + r.Float64()) * jungleLoop / 54
		x := side() * (1.15 + 9*math.Pow(r.Float64(), 1.3))
		big := between(0.07, 0.20)
		if n%5 == 0 {
			big = between(0.28, 0.46)
			x += math.Copysign(0.5, x)
		}
		add(thing{x: x, z: z, size: big, kind: trunk, lean: between(-0.05, 0.05), overgrown: n%3 != 0})
		if n%2 == 0 { // things grow round its foot
			add(thing{x: x + between(-0.3, 0.3), z: z - 0.05, y: -0.05, size: between(0.5, 1.2), kind: []int{broad, fern}[r.IntN(2)]})
		}
		if n%3 == 0 { // and on it
			add(thing{x: x + big*0.6*side(), z: z - 0.04, y: between(0.7, 2.6), size: between(0.35, 0.7), kind: fern})
		}
	}
	for n := range 60 {
		z := (float64(n) + r.Float64()) * jungleLoop / 60
		switch n % 4 {
		case 0:
			add(thing{x: side() * between(1.3, 6), z: z, y: -0.05, size: between(1.5, 3.2), kind: palm})
		case 1:
			add(thing{x: side() * between(1.2, 5), z: z, y: -0.08, size: between(0.6, 1.3), kind: broad})
		case 2:
			add(thing{x: side() * between(0.25, 4.5), z: z, y: between(2.8, 3.9), size: between(1.5, 2.9), kind: vine})
		case 3:
			add(thing{x: side() * between(0.2, 5), z: z, y: between(1.7, 2.7), size: between(0.9, 1.7), kind: bough})
		}
	}
	slices.SortFunc(c.things, func(a, b thing) int {
		if a.z > b.z {
			return -1
		}
		return 1
	})
	return c
}

// shade is the light down here at an hour.
type shade struct {
	fog   rgb // the air's own glow, far off
	amb   rgb // on everything
	sun   rgb // what gets through the gaps
	deep  rgb // the water's own colour
	night float32
	t     float32
	x, z  float32 // where you are
	rain  float32
}

func (c *jungle) paint(px []colorful.Color, m moment) {
	a := airAt(m.hour)
	t := float32(math.Mod(m.t, 20000))
	ph := float64(c.ph)
	z := math.Mod(m.t*0.30, 256) // 8 times round the trees
	x := 0.22*math.Sin(m.t*0.083) + 0.10*math.Sin(m.t*0.19)
	day := a.sun.times(0.5).add(a.horizon.times(0.5))
	grey := 0.3*day.r + 0.6*day.g + 0.1*day.b // leaves even out the colours of the sky
	day = mix(day, rgb{grey, grey, grey}, 0.45)
	s := shade{night: a.night, t: t, x: float32(x), z: float32(z)}
	s.sun = a.sun.times(1 + 0.6*float32(swell(m.cheer, 0.6, 5)))
	s.fog = day.mul(rgb{0.34, 0.50, 0.20}).add(rgb{0.010, 0.028, 0.034}.times(a.night))
	s.amb = day.mul(rgb{0.20, 0.29, 0.15}).add(rgb{0.012, 0.026, 0.036}.times(a.night))
	s.deep = s.amb.mul(rgb{0.035, 0.030, 0.014})
	s.rain = float32(swell(m.nudge, 0.4, 3.5))

	// where everything is, farthest first: the order only ever goes round
	c.order = c.order[:0]
	first := 0
	at := math.Mod(z, jungleLoop)
	for first < len(c.things) && c.things[first].z >= at {
		first++
	}
	for n := range c.things {
		k := &c.things[(first+n)%len(c.things)]
		d := k.z - at
		if d < 0 {
			d += jungleLoop
		}
		if d < 0.55 || d > 24 {
			continue
		}
		sway := 0.012 * math.Sin(m.t*0.9+float64(k.seed)) * float64(1+2*s.rain)
		if k.kind == trunk {
			sway = 0
		}
		c.order = append(c.order, placed{k, (c.aspect/2 + (k.x-x+sway)/d) * ph, ph / d, d, 1 - exp32(-float32(max(0, d-1.5))*0.105), smooth32(0.55, 0.95, float32(d))})
	}
	bands := min(16, c.ph)
	parallel(bands, func(b int) {
		top, bot := b*c.ph/bands, (b+1)*c.ph/bands
		for j := top; j < bot; j++ {
			c.behind(j, &s)
		}
		for n := range c.order {
			if p := &c.order[n]; p.kind == trunk {
				c.tree(p, top, bot, &s)
			} else {
				c.plant(p, top, bot, &s)
			}
		}
		for j := top; j < bot; j++ {
			c.shafts(j, &s)
		}
	})
	if s.rain > 0.02 {
		c.shower(m, &s)
	}
	c.alive(m, &s)
	c.bloom(0.62, 15)
	c.expose(px, 0.55)
}

// roofAt is the light from the canopy along a ray that rises by up for
// each step ahead.
func (c *jungle) roofAt(x, up float32, s *shade, fine bool) rgb {
	far := roof / max(up, 0.01)
	fog := 1 - exp32(-far*0.085)
	glow := s.fog.times(0.42 + 0.85*exp32(-(x*x*1.1+up*up*7)))
	if fog > 0.985 {
		return glow
	}
	wx, wz := x*far+s.x, far+s.z
	n := 0.62*noise2(wx, wz) + 0.38*noise2(wx*3+7, wz*3)
	leaf := float32(0.5)
	if fine {
		leaf = noise2(wx*9, wz*9)
		n += 0.42 * (leaf - 0.5) * (1 - fog)
	}
	gap := smooth32(0.63, 0.82, n)
	// leaves with the sun on their backs glow
	l := s.amb.mul(rgb{0.30, 0.42, 0.12}).times(0.35 + 0.9*leaf).add(s.sun.mul(rgb{0.10, 0.20, 0.020}).times(smooth32(0.38, 0.62, n) * (0.4 + 0.9*leaf)))
	l = mix(l, s.sun.times(0.70).add(s.fog), gap)
	return mix(l, glow, fog)
}

// behind draws row j of what's beyond the trees: canopy over the horizon,
// and below it the water, which has the canopy in it.
func (c *jungle) behind(j int, s *shade) {
	ph := float32(c.ph)
	rise := jungleLine - (float32(j)+0.5)/ph
	mid := float32(c.aspect) / 2
	for i := range c.pw {
		x := (float32(i)+0.5)/ph - mid
		k := j*c.pw + i
		if rise >= 0 {
			c.light[k] = c.roofAt(x, rise, s, true)
			continue
		}
		far := eyeUp / -rise
		rip := c.ripple(x*far+s.x, far+s.z, s)
		up := max(0.004, -rise+rip*0.10)
		l := c.roofAt(x+rip*0.07, up, s, far < 2)
		c.light[k] = l.times(sheen(-rise)).add(s.deep)
		// flecks of sun
		if rip > 0.30 {
			c.light[k] = c.light[k].add(s.sun.times((rip - 0.30) * 0.5))
		}
	}
}

// ripple is the slope of the water at a place, about -0.5 to 0.5.
func (c *jungle) ripple(x, z float32, s *shade) float32 {
	r := (noise2(x*2+s.t*0.10, z*7-s.t*0.25) - 0.5) * 0.45
	return r + (noise2(x*9, z*16+s.t*1.6)-0.5)*(0.10+0.9*s.rain)
}

// sheen is how much water reflects, looking down at it by down.
func sheen(down float32) float32 { return 0.30 + 0.55*exp32(-down*5.5) }

// tree draws the rows of a trunk from top to bot: up into the canopy, and
// spreading into buttresses at the water, with its reflection below.
func (c *jungle) tree(p *placed, top, bot int, s *shade) {
	ph := float64(c.ph)
	moss := rgb{0.10, 0.19, 0.035}
	for j := top; j < bot; j++ {
		y := eyeUp - ((float64(j)+0.5)/ph-jungleLine)*p.dist // over the water
		in := y < 0
		shift := 0.0
		if in {
			y = -y
			shift = float64(c.ripple(float32(p.x), float32(p.dist)+s.z-float32(y)*0.3, s)) * 0.5 * p.size * min(1, y*4)
		}
		if y > roof+eyeUp+0.6 {
			continue
		}
		flare := math.Exp(-y * 1.5 / (0.35 + p.size))
		w := p.size * (1 + 1.0*flare*flare*flare + 0.45*flare - 0.04*y)
		mid := p.sx + (p.lean*y+shift)*p.scale
		wide := w * p.scale
		if mid+wide < 0 || mid-wide > float64(c.pw) {
			continue
		}
		fog := p.fog
		for i := max(0, int(mid-wide)); i <= min(c.pw-1, int(mid+wide)); i++ {
			u := (float64(i) + 0.5 - mid) / wide
			cov := clamp01(float32((1-math.Abs(u))*wide+0.5)) * p.there
			if cov <= 0 {
				continue
			}
			f := float32(max(-1, min(1, u)))
			bark := 0.6*noise2(f*float32(2+p.size*9)+p.seed, float32(y)*5) + 0.4*noise2(f*9+p.seed, float32(y)*17)
			col := mix(rgb{0.115, 0.085, 0.060}, rgb{0.33, 0.27, 0.20}, smooth32(0.25, 0.8, bark))
			if p.overgrown {
				col = mix(col, moss, 0.8*smooth32(0.42, 0.66, noise2(f*1.6+p.seed, float32(y)*1.7)))
			}
			// the glow of the air comes round both sides; the buttresses
			// stand out like fins
			round := 0.30 + 0.70*f*f
			fins := float32(flare) * 0.55 * (0.5 + 0.5*sin32(f*8+p.seed))
			wet := 0.35 + 0.65*smooth32(0, 0.16, float32(y))
			l := col.mul(s.amb).times((round - fins*round) * 1.5 * p.tint * wet)
			if sun := smooth32(0.62, 0.80, noise2(float32(p.x)*3+f*float32(w)*3, float32(y)*1.4+p.seed)); sun > 0 {
				l = l.add(col.mul(s.sun).times(sun * (0.5 + 0.5*f) * 0.75))
			}
			if s.night > 0.1 && p.overgrown { // foxfire: fungus that glows
				if spot := smooth32(0.80, 0.90, noise2(f*5+p.seed*3, float32(y)*9)); spot > 0 && y < 1.3 {
					l = l.add(rgb{0.05, 0.42, 0.20}.times(spot * s.night * 0.7))
				}
			}
			l = mix(l, s.fog.times(0.72), fog)
			if in {
				l = l.times(sheen((float32(j)+0.5)/float32(ph) - jungleLine)).add(s.deep)
				cov *= 0.92
			}
			c.over(j*c.pw+i, cov, l)
		}
	}
}

var greens = [plantKinds]rgb{
	palm: {0.13, 0.27, 0.050}, broad: {0.10, 0.30, 0.055}, fern: {0.14, 0.33, 0.060}, vine: {0.11, 0.24, 0.050}, bough: {0.10, 0.25, 0.040},
}

// plant draws the rows of a plant from top to bot, and its reflection.
func (c *jungle) plant(p *placed, top, bot int, s *shade) {
	ph := float64(c.ph)
	tall := p.size * p.scale // in pixels
	sp := c.plants[p.kind]
	for sp.less != nil && float64(sp.less.size) > tall*0.9 {
		sp = sp.less
	}
	left, right := max(0, int(p.sx-tall/2)), min(c.pw-1, int(p.sx+tall/2))
	if left > right {
		return
	}
	high, low := p.y+p.size, p.y // over the water
	if p.kind == vine || p.kind == bough {
		high, low = p.y, p.y-p.size
	}
	col := greens[p.kind].times(p.tint)
	amb, sun := col.mul(s.amb).times(1.9), col.mul(s.sun).mul(rgb{1.3, 1.1, 0.6})
	for j := top; j < bot; j++ {
		y := eyeUp - ((float64(j)+0.5)/ph-jungleLine)*p.dist
		in := y < 0
		shift := float32(0)
		if in {
			y = -y
			shift = c.ripple(float32(p.x), float32(p.dist)+s.z-float32(y)*0.3, s) * 0.12
		}
		if y > high || y < low {
			continue
		}
		v := float32((high - y) / p.size)
		ends := sp.ends[max(0, min(sp.size-1, int(v*float32(sp.size))))]
		u0, u1 := float64(ends[0])/float64(sp.size), float64(ends[1])/float64(sp.size)
		if p.flip {
			u0, u1 = 1-u1, 1-u0
		}
		from := max(left, int(p.sx+(u0-0.5-float64(shift))*tall))
		to := min(right, int(p.sx+(u1-0.5-float64(shift))*tall)+1)
		for i := from; i <= to; i++ {
			u := float32((float64(i)+0.5-p.sx)/tall+0.5) + shift
			if p.flip {
				u = 1 - u
			}
			cov, lit := sp.at(u, v)
			cov *= p.there
			if cov < 0.02 {
				continue
			}
			// flecks of sun on some of it, glowing through
			fleck := smooth32(0.50, 0.72, noise2(float32(p.x)*2+u*float32(p.size)*2.2, float32(y)*2.2+p.seed))
			l := amb.times(lit * (1.15 - 0.55*v)).add(sun.times(lit * lit * fleck * 0.80))
			l = mix(l, s.fog.times(0.72), p.fog)
			if in {
				l = l.times(sheen((float32(j)+0.5)/float32(ph) - jungleLine)).add(s.deep)
				cov *= 0.92
			}
			c.over(j*c.pw+i, cov, l)
		}
	}
}

// shafts adds the sun in the wet air to row j, slanting from the gaps.
func (c *jungle) shafts(j int, s *shade) {
	ph := float32(c.ph)
	y := (float32(j) + 0.5) / ph
	fade := smooth32(jungleLine+0.08, 0.10, y)
	if fade <= 0 {
		return
	}
	l := s.sun.mul(rgb{0.95, 1.0, 0.62}).times(0.17 * fade)
	for i := range c.pw {
		x := (float32(i) + 0.5) / ph
		a := x - float32(c.aspect)*0.62
		across := a/(0.9+0.75*y) - s.x*0.25 // they spread from above
		b := smooth32(0.56, 0.86, noise2(across*7+20, s.t*0.05+s.z*0.35)) + 0.5*smooth32(0.55, 0.85, noise2(across*17+50, s.t*0.07+s.z*0.5))
		if b > 0 {
			b *= 0.55 + 0.9*noise2(x*5-s.t*0.05, y*6+s.t*0.04)
			k := j*c.pw + i
			c.light[k] = c.light[k].add(l.times(b))
		}
	}
}

// shower is a burst of rain: streaks, and rings on the water.
func (c *jungle) shower(m moment, s *shade) {
	ph := float64(c.ph)
	l := s.fog.times(0.9).add(rgb{0.03, 0.04, 0.05})
	for n := range int(150 * c.aspect) {
		f := float64(n)
		if frac(f*0.618) > float64(s.rain) {
			continue
		}
		near := 0.4 + 0.6*frac(f*0.271)
		cycle := m.t*(2.2+1.2*near) + frac(f*0.7549)
		fall, drop := frac(cycle), math.Floor(cycle)
		x, y := frac(f*0.5698+drop*0.383)*c.aspect, fall*1.15-0.1
		for k := range int(2 + ph*0.045*near) {
			c.dot((x-0.0016*float64(k))*ph, y*ph-float64(k), l.times(float32(0.30*near)))
		}
	}
	for n := range int(40 * c.aspect) {
		f := float64(n)
		if frac(f*0.618) > float64(s.rain) {
			continue
		}
		cycle := m.t*1.6 + frac(f*0.7549)
		p, drop := frac(cycle), math.Floor(cycle)
		down := 0.03 + 0.42*math.Pow(frac(f*0.271+drop*0.57), 1.4)
		x, y := frac(f*0.5698+drop*0.383)*c.aspect, jungleLine+down
		wide := p * down * 0.22
		for k := range 14 {
			a := float64(k) / 14 * 2 * math.Pi
			c.dot((x+wide*math.Cos(a))*ph, (y+wide*0.28*math.Sin(a))*ph, l.times(float32(0.5*(1-p))))
		}
	}
}

// alive is what moves among the trees: a morpho butterfly by day,
// fireflies by night, and for good news a pair of macaws.
func (c *jungle) alive(m moment, s *shade) {
	ph := float64(c.ph)
	if s.night > 0.2 {
		for n := range int(26 * c.aspect) {
			f := float64(n)
			on := math.Sin(m.t*(0.8+0.6*frac(f*0.37)) + f*2.4)
			if on < 0.3 {
				continue
			}
			x := frac(f*0.618+0.02*math.Sin(m.t*0.23+f))*c.aspect + 0.03*math.Sin(m.t*0.6+f)
			y := 0.28 + 0.34*frac(f*0.7549) + 0.02*math.Sin(m.t*0.8+f*3)
			l := rgb{1.5, 2.1, 0.40}.times(s.night * float32((on-0.3)*(0.5+0.9*frac(f*0.271))))
			c.dot(x*ph, y*ph, l)
			c.dot(x*ph, (2*jungleLine-y+0.10)*ph, l.times(0.22))
		}
	} else if p := frac(m.t / 23); p < 0.62 {
		p /= 0.62
		way := math.Floor(m.t / 23)
		x := c.aspect * (-0.05 + 1.1*p)
		if int(way)%2 == 1 {
			x = c.aspect - x
		}
		y := 0.50 + 0.10*math.Sin(p*9+way) + 0.03*math.Sin(m.t*3.1)
		open := math.Abs(math.Sin(m.t * 6))
		blue := mix(rgb{0.10, 0.07, 0.04}, rgb{0.05, 0.42, 1.5}, float32(open)).mul(s.sun.add(s.amb)).times(0.8)
		for j := max(0, int(y*ph-2.5)); j < min(c.ph, int(y*ph+3)); j++ {
			v := (float64(j) + 0.5 - y*ph) / (0.020 * ph)
			if v*v < 1 {
				c.span(j, x*ph, ph*0.026*(0.2+0.8*open)*math.Sqrt(1-v*v), blue)
			}
		}
	}
	for n := range 2 {
		since := m.cheer - 0.7*float64(n)
		if since < 0 || since > 8 {
			continue
		}
		p := since / 8
		lit := s.amb.times(1.6).add(s.sun.times(0.45)).add(rgb{0.04, 0.05, 0.06}.times(s.night))
		c.fly(bird{
			x: c.aspect*(-0.1+1.15*p) + 0.03*math.Sin(since*1.3), y: 0.40 - 0.22*p + 0.10*float64(n) + 0.02*math.Sin(since*2.1),
			span: (0.36 - 0.17*p) * (1 - 0.15*float64(n)), flap: 0.75 * math.Sin(since*7.5+float64(n)), bank: -0.14, tail: 0.42,
			body: rgb{0.85, 0.045, 0.02}.mul(lit), wing: [3]rgb{rgb{0.85, 0.05, 0.02}.mul(lit), rgb{0.95, 0.62, 0.04}.mul(lit), rgb{0.03, 0.16, 0.75}.mul(lit)},
		})
	}
}

package backdrop

import (
	"math"
	"math/rand/v2"
	"slices"
	"sync"

	"github.com/lucasb-eyer/go-colorful"
)

// Sa Pa: flying up a valley of rice terraces that never ends, in the
// mountains of northern Vietnam, as the rice turns in September.
//
// A paddy has to be flat to hold water, so a hillside becomes a staircase.
// From the air what shows is the banks between: thin dark lines that run
// along the contours, so close that they draw the shape of every hill. The
// rice goes from deep green to gold in drifts, ripest where it's warmest.
// Streams come down in gullies full of trees, to a river in a bed of pale
// stones, and the mountains go up into the cloud.
//
// The shapes and colours are from photographs of Muong Hoa and Mu Cang
// Chai.
type terraces struct {
	canes *[3]*sprite
	crops *crops
	canvas
	stars      []star
	land       *relief
	open, dist []float32
	spots      []spotted
	near       []standing
}

const (
	valleyLine = 0.27
	step       = 0.040 // how high a terrace is
	highest    = 3.0   // about where the terraces stop and the forest starts
)

// river is how far across the valley's bottom is, z of the way round.
func river(z float32) float32 {
	return 0.5 + 0.12*(looped(z, 0.5, 2, 33)-0.5) + 0.17*(looped(z, 0.5, 5, 61)-0.5)
}

func valleyAt(x, z float32) float32 {
	far := abs32(x-river(z)) * reliefSpan
	// a broad floor, then hills, round as they are there, then mountains
	h := 0.03*far + 0.017*far*far
	round := func(n, seed int) float32 { // domes, with creases between
		v := looped(x, z, n, seed)
		return 1 - (1-v)*(1-v)*1.6
	}
	hills := 1.9*max(0, round(8, 80)) + 0.60*round(15, 17) + 0.12*looped(x, z, 29, 5)
	h += max(0, hills-0.35) * smooth32(0.05, 2.1, far) * (0.62 + 0.06*far)
	crag := 1 - abs32(2*looped(x, z, 6, 140)-1)
	return h + 2.4*crag*crag*smooth32(7, 13, far) + 0.5*looped(x, z, 31, 9)*smooth32(7, 11, far)
}

var bakeValley = sync.OnceValue(func() *relief { return bakeRelief(valleyAt, 2) })

// spotted is something standing on the land; standing, one in view.
type spotted struct {
	x, z, size float32
	kind       int
	seed       float32
}

type standing struct {
	*spotted
	sx, sy, scale, d, clear float32
}

const (
	tree = iota
	bamboo
	house
)

func newTerraces(pw, ph int) painter {
	c := &terraces{canvas: newCanvas(pw, ph), land: bakeValley(), open: make([]float32, pw*ph), dist: make([]float32, pw*ph)}
	r := rand.New(rand.NewPCG(22, 103))
	c.stars = c.starry(r, valleyLine)
	c.canes, c.crops = bakeBamboo(), bakeCrops()
	between := func(a, b float32) float32 { return a + (b-a)*r.Float32() }
	for n := 0; len(c.spots) < 800 && n < 40000; n++ {
		z := between(0, 1)
		s := spotted{x: (river(z) + between(-0.22, 0.22)) * reliefSpan, z: z * reliefSpan, seed: between(0, 99)}
		at := c.land.at(s.x, s.z)
		wood := woodland(s.x, s.z, at.h)
		switch {
		case at.h < 0.06 || grove(s.x, s.z) > 0.1:
			continue
		case wood > 0.6:
			s.kind, s.size = tree, between(0.12, 0.27)
		case at.h > 0.15 && at.h < 1.8 && n%4 == 0 && wood < 0.1 && noise2(s.x*0.6+9, s.z*0.6) > 0.71:
			s.kind, s.size = house, between(0.085, 0.12)
		default:
			continue
		}
		c.spots = append(c.spots, s)
	}
	for n, left := 0, 330; left > 0 && n < 60000; n++ {
		z := between(0, 1)
		s := spotted{x: (river(z) + between(-0.13, 0.13)) * reliefSpan, z: z * reliefSpan, seed: between(0, 99), kind: bamboo, size: between(0.62, 1.0)}
		if c.land.high(s.x, s.z) > 0.055 && grove(s.x, s.z) > 0.5 {
			c.spots = append(c.spots, s)
			left--
		}
	}
	return c
}

// woodland is how much trees have a place: along the gullies, in copses,
// and everywhere above the terraces.
func woodland(x, z, h float32) float32 {
	x, z = x/reliefSpan, z/reliefSpan
	gully := abs32(looped(x, z, 16, 31) - 0.5 + 0.10*(looped(x, z, 96, 7)-0.5))
	copse := looped(x, z, 24, 70)*0.8 + looped(x, z, 128, 9)*0.2
	return max(1-smooth32(0.010, 0.030, gully), smooth32(0.66, 0.71, copse), smooth32(highest-0.3, highest+0.3, h+1.3*(copse-0.5)))
}

// grove is how much of a bamboo forest there is. They come and go along the
// river, a few times a lap, with a few more up the hills.
func grove(x, z float32) float32 {
	x, z = x/reliefSpan, z/reliefSpan
	_, at := floor32(z)
	far := abs32(x-river(at)) * reliefSpan
	if far > 4.2 {
		return 0
	}
	ragged := looped(x, z, 40, 12) - 0.5
	stretch := looped(0.5, z, 9, 44)
	return max(smooth32(0.68, 0.72, stretch+0.10*ragged)*smooth32(2.5, 2.1, far+1.2*ragged), smooth32(0.79, 0.82, looped(x, z, 14, 58)+0.10*ragged))
}

// growth is what grows at a place: how much wood, how much of that is
// bamboo, and how ripe the rice is thereabouts.
type growth struct{ wood, canes, ripe float32 }

type crops [reliefN * reliefN]growth

var bakeCrops = sync.OnceValue(func() *crops {
	s, land := new(crops), bakeValley()
	parallel(reliefN, func(j int) {
		for i := range reliefN {
			u, v := float32(i)/reliefN, float32(j)/reliefN
			x, z := u*reliefSpan, v*reliefSpan
			canes := grove(x, z)
			s[j*reliefN+i] = growth{
				max(canes, woodland(x, z, land[j*reliefN+i].h)), canes,
				looped(u, v, 13, 20)*0.70 + looped(u, v, 42, 5)*0.30,
			}
		}
	})
	return s
})

// at is what grows at a place, smoothly between.
func (s *crops) at(x, z float32) growth {
	xi, fx := floor32(x * (reliefN / reliefSpan))
	zi, fz := floor32(z * (reliefN / reliefSpan))
	x0, x1 := xi&(reliefN-1), (xi+1)&(reliefN-1)
	r0, r1 := zi&(reliefN-1)*reliefN, (zi+1)&(reliefN-1)*reliefN
	a, b, c, d := &s[r0+x0], &s[r0+x1], &s[r1+x0], &s[r1+x1]
	p, q, u, v := (1-fx)*(1-fz), fx*(1-fz), (1-fx)*fz, fx*fz
	return growth{a.wood*p + b.wood*q + c.wood*u + d.wood*v, a.canes*p + b.canes*q + c.canes*u + d.canes*v, a.ripe*p + b.ripe*q + c.ripe*u + d.ripe*v}
}

// bakeBamboo draws a clump: canes fanning out of the ground, close and
// pale, that arch over at their tops under feathers of leaves.
var bakeBamboo = sync.OnceValue(func() *[3]*sprite {
	var out [3]*sprite
	parallel(len(out), func(kind int) {
		s := newSprite()
		r := rand.New(rand.NewPCG(uint64(kind), 41))
		between := func(a, b float64) float64 { return a + (b-a)*r.Float64() }
		const canes = 30
		for n := range canes {
			back := float64(n) / canes // the nearest are drawn last
			lean := between(-1, 1)
			x, y := 0.5+lean*0.10, 1.0
			a, long, curl := -math.Pi/2+lean*0.14, between(0.66, 0.90), lean*0.55+between(-0.15, 0.15)
			s.leaf(x, y, a, long, between(0.0035, 0.0055), curl, float32(0.80+0.75*back))
			const joints = 22
			for k := range joints {
				u := float64(k+1) / joints
				b := a + curl*u
				x, y = x+math.Cos(b)*long/joints, y+math.Sin(b)*long/joints
				if u < between(0.28, 0.55) {
					continue
				}
				for range 5 { // tufts that hang
					side := math.Copysign(1, between(-1, 1))
					s.leaf(x, y, math.Pi/2-side*between(0.35, 1.7), between(0.045, 0.095), between(0.004, 0.008), side*0.5, float32((0.25+0.75*back)*between(0.25, 1.25)*(0.35+0.80*u)))
				}
			}
		}
		s.finish()
		out[kind] = s
	})
	return &out
})

func (c *terraces) flight(t float64, a *air) flight {
	const pace = 0.36
	// along the river, but not round its every bend
	path := func(t float64) (x, dx float64) {
		at := func(t float64) float64 {
			var sum float32
			for n := range 9 {
				_, z := floor32(float32(math.Mod(t*pace, 256)+float64(n)*0.7-1) / reliefSpan)
				sum += river(z)
			}
			return float64(sum)/9*reliefSpan + 2.1*math.Sin(t*0.043)
		}
		return at(t), at(t+0.5) - at(t-0.5)
	}
	f := follow(path, t, pace, 0.75)
	// lower among the bamboo, so it goes by on either side
	var in float32
	for n := range 9 {
		d := float32(n)*0.45 - 0.6
		in += c.crops.at(f.x+f.fx*d+0.5, f.z+f.fz*d).canes/18 + c.crops.at(f.x+f.fx*d-0.5, f.z+f.fz*d).canes/18
	}
	f.y = f.above(c.land) + 1.25 - 0.40*in + 0.16*float32(math.Sin(t*0.13))
	f.line = valleyLine
	f.sunAt(c.aspect, min(0.20, a.high*0.5+0.06))
	return f
}

func (c *terraces) paint(px []colorful.Color, m moment) {
	a := airAt(m.hour)
	// it's mostly cloud over the mountains, and what's under it is soft
	a.zenith = mix(a.zenith, a.horizon.times(0.75).add(a.shade.times(0.2)), 0.60)
	f := c.flight(m.t, &a)
	t := float32(math.Mod(m.t, 20000))
	flare := 1 + 0.4*float32(swell(m.cheer, 0.6, 5))
	l := light{air: &a, t: t, gust: float32(0.22 + 1.1*swell(m.nudge, 0.4, 3)), slope: float32(a.high)*1.3 + 0.10}
	l.day = a.sun.times(0.80 * flare * (1 - 0.34*smooth32(0.10, 0.30, float32(a.high))*(1-a.night)))
	l.fill = a.shade.times(0.85).add(rgb{0.020, 0.030, 0.055}.times(a.night))
	l.sun = sunward(l.slope)
	// mist fills the valley in the cool of the morning, and at night
	mist := 0.16 + 0.60*float32(1-smooth(0.8, 3.5, math.Abs(m.hour-6.5))) + 0.22*a.night
	c.survey(&f, c.open, c.dist, func(x, z, _ float32) float32 { return c.land.high(x, z) }, func(x, z, far, dx, dz float32) rgb {
		return c.field(x, z, far, dx, dz, mist, &f, &l)
	})
	c.skyOver(&f, &a, c.open, t, flare)
	if a.night > 0.05 {
		for _, s := range c.stars {
			c.light[s.k] = c.light[s.k].add(s.col.times(a.night * c.open[s.k] * float32(0.75+0.25*math.Sin(m.t*s.rate+s.phase))))
		}
	}
	c.stand(&f, &l, mist)
	if a.night > 0.4 {
		c.lanterns(m, a.night)
	} else {
		c.egrets(m, &l)
	}
	c.bloom(0.90, 20)
	c.expose(px, 0.38)
}

// air adds what's between you and a place so far off and so high: haze,
// and the mist lying low in the valley and along the peaks.
func (c *terraces) air(col rgb, x, z, h, far, dx, dz, mist float32, l *light) rgb {
	toSun := max(0, dx*sunwardX+dz*sunwardZ)
	blue := mix(l.horizon, l.zenith, 0.30).times(0.62).add(l.day.times(0.12 * toSun * toSun * (1 - l.night)))
	white := l.horizon.times(0.55).add(l.day.times(0.20)).add(l.fill.times(0.35))
	var lying float32
	if low := mist * exp32(-max(0, h-0.1)*1.7) * 2.4 * clamp01(far*0.16); low > 0.01 {
		drift := noise2(x*0.5+l.t*0.02, z*0.5-l.t*0.015)*0.65 + noise2(x*2-l.t*0.03, z*2)*0.35
		lying = clamp01(low * smooth32(0.28, 0.75, drift))
	}
	// the ceiling of cloud that the mountains go up into
	if h > 3.4 {
		ragged := noise2(x*0.5+l.t*0.02+50, z*0.5)*0.65 + noise2(x*2+l.t*0.04, h*2+z*2)*0.35
		lying = max(lying, smooth32(4.2, 6.4, h+2.6*(ragged-0.5)))
	}
	col = mix(blue, col, exp32(-far*0.024))
	return mix(col, white, lying)
}

// field is the light from a place on the land.
func (c *terraces) field(x, z, far, dx, dz, mist float32, f *flight, l *light) rgb {
	s := c.land.at(x, z)
	n := 1 / sqrt32(1+s.dx*s.dx+s.dz*s.dz)
	lit := smooth32(-0.08, 0.10, l.slope-s.clear)
	hill := lit * max(0, (-s.dx*l.sun[0]+l.sun[1]-s.dz*l.sun[2])*n)
	fine := noise2(x*16, z*16)
	// what a pixel covers, along the ground and up the hill
	steep := sqrt32(s.dx*s.dx + s.dz*s.dz)
	wide := far * 0.0115 * max(0.70, min(1.2, far/(3*max(0.4, f.y-s.h))))

	if bed := s.h + 0.02*(fine-0.5); bed < 0.040 { // pale stones, and the river among them
		stones := mix(rgb{0.21, 0.19, 0.155}, rgb{0.50, 0.47, 0.41}, fine*0.6+0.4*noise2(x*31, z*31))
		col := stones.mul(l.day.times(0.45*lit + 0.10).add(l.fill))
		if water := smooth32(0.024, 0.014, bed); water > 0 {
			foam := smooth32(0.55, 0.85, noise2(x*14, z*7+l.t*1.2))
			w := mix(rgb{0.10, 0.13, 0.105}.mul(l.day.times(0.4).add(l.fill)).add(l.horizon.times(0.13)), l.day.times(0.25).add(l.fill.times(0.8)), foam*0.6)
			col = mix(col, w, water)
		}
		return c.air(col, x, z, s.h, far, dx, dz, mist, l)
	}
	grows := c.crops.at(x, z)
	wood := grows.wood
	var col rgb
	if wood < 1 {
		col = c.paddy(x, z, dx, dz, wide, grows.ripe, s, steep, hill, lit, fine, l)
	}
	if wood > 0 { // the tops of trees, lit from one side and dark between
		crown := fine*0.55 + 0.45*noise2(x*7+3, z*7)
		g := mix(rgb{0.012, 0.030, 0.010}, rgb{0.060, 0.115, 0.022}, smooth32(0.25, 0.75, crown))
		g = mix(g, g.mul(rgb{1.9, 1.35, 1.1}), grows.canes)
		col = mix(col, g.mul(l.day.times((hill*1.2+0.10*lit)*(0.4+crown)).add(l.fill.times(0.9))), wood)
	}
	return c.air(col, x, z, s.h, far, dx, dz, mist, l)
}

// ripening is the colours of rice, from well on to ready to cut.
var ripening = [5]rgb{{0.045, 0.110, 0.012}, {0.095, 0.180, 0.013}, {0.195, 0.255, 0.013}, {0.370, 0.320, 0.018}, {0.560, 0.390, 0.030}}

// paddy is the light from the rice, and the banks between the terraces.
func (c *terraces) paddy(x, z, dx, dz, wide, region float32, s lay, steep, hill, lit, fine float32, l *light) rgb {
	// farmers don't quite keep to the contours
	h := s.h + 0.035*(noise2(x*2+60, z*2)-0.5) + 0.010*(noise2(x*7, z*7)-0.5)
	// lines any closer than a few pixels would blur to nothing, so as they
	// get farther off only every other one is drawn, then every fourth
	size := float32(step)
	room := 3.4 * wide * max(0.06, steep)
	for size < room {
		size *= 2
	}
	fade := clamp01(2 - 2*room/size) // how far off it is from being the next size's
	if size == step {
		fade = 1
	}
	line := func(size float32) (level int, bank, lip float32) {
		level, up := floor32(h / size)
		edge := max(0.10, wide*max(0.06, steep)/size*0.9)
		return level, smooth32(1-2.4*edge, 1-1.2*edge, up), smooth32(1.6*edge, 0, up)
	}
	level, bank, lip := line(size)
	if fade < 1 {
		_, b, p := line(size * 2)
		bank, lip = lerp(b, bank, fade), lerp(p, lip, fade)
	}

	// ripe in drifts over the hills, with each family's terraces a little
	// ahead or behind
	own := noise2(float32(level)*0.73*size/step+x, float32(level)*1.9+z)
	ripe := clamp01((region-0.30)*1.75+0.34*(own-0.5)) * 3.999
	k := int(ripe)
	crop := mix(ripening[k], ripening[k+1], ripe-float32(k))
	crop = crop.times(0.80 + 0.40*fine)
	// wind crosses it in waves
	crop = crop.times(1 + l.gust*(noise2(x*2+l.t*0.5, z*2-l.t*0.9)-0.5)*1.1)
	crop = mix(crop, rgb{0.10, 0.12, 0.16}, 0.7*l.night) // no colours by moonlight

	// the sun shines through the leaves from ahead, and the hill shows its
	// shape in light and shade
	toSun := max(0, dx*sunwardX+dz*sunwardZ)
	shine := (0.20*lit + 1.05*hill) * (0.80 + 0.55*toSun*toSun)
	col := crop.mul(l.day).times(shine).add(crop.mul(l.fill).times(0.85))
	dark := rgb{0.020, 0.032, 0.010}.mul(l.day.times(0.5*hill + 0.08).add(l.fill))
	col = mix(col, dark, bank*0.80)
	return col.times(1 + 0.45*lip*lit)
}

// stand draws the trees and houses, farthest first, where the land doesn't
// hide them.
func (c *terraces) stand(f *flight, l *light, mist float32) {
	ph := float32(c.ph)
	c.near = c.near[:0]
	wrap := func(v float32) float32 { // the nearest of the land's repeats
		return v - reliefSpan*float32(math.Round(float64(v/reliefSpan)))
	}
	for n := range c.spots {
		s := &c.spots[n]
		x, z := wrap(s.x-f.x), wrap(s.z-f.z)
		d, across := x*f.fx+z*f.fz, x*f.fz-z*f.fx
		if d < 0.45 || d > 15 || abs32(across) > d*lens*float32(c.aspect)*0.6+0.5 {
			continue
		}
		at := c.land.at(s.x, s.z)
		sx := across / (d * lens)
		line := f.line + f.lean*sx
		c.near = append(c.near, standing{s, (sx + float32(c.aspect)/2) * ph, (line + (f.y-at.h)/(d*lens)) * ph, ph / (d * lens), d, smooth32(-0.06, 0.07, l.slope-at.clear)})
	}
	slices.SortFunc(c.near, func(a, b standing) int {
		if a.d > b.d {
			return -1
		}
		return 1
	})
	for n := range c.near {
		s := &c.near[n]
		h := f.y - (s.sy/ph-f.line)*s.d*lens
		fog := func(col rgb) rgb { return c.air(col, s.x, s.z, h, s.d, f.fx, f.fz, mist*0.45, l) }
		switch s.kind {
		case house:
			c.hut(s, l, fog)
		case bamboo:
			c.cane(s, l, fog)
		default:
			c.leafy(s, l, fog)
		}
	}
}

// put covers a pixel, if nothing nearer than d is in it.
func (c *terraces) put(i, j int, d, cov float32, l rgb) {
	if i < 0 || j < 0 || i >= c.pw || j >= c.ph || cov <= 0 {
		return
	}
	if k := j*c.pw + i; c.dist[k] > d*0.96-0.1 {
		c.over(k, min(1, cov), l)
	}
}

func (c *terraces) leafy(s *standing, l *light, fog func(rgb) rgb) {
	tall := s.size * s.scale
	wide := tall * 0.62
	green := rgb{0.040, 0.085, 0.018}
	sun, fill := green.mul(l.day).times(s.clear*0.75), green.mul(l.fill)
	lightest, darkest := fog(sun.times(1.3).add(fill)), fog(sun.times(0.10).add(fill.times(0.65)))
	for j := int(s.sy - tall); j <= int(s.sy); j++ {
		v := (s.sy - float32(j) - 0.5) / tall // up from the ground
		for i := int(s.sx - wide); i <= int(s.sx+wide); i++ {
			u := (float32(i) + 0.5 - s.sx) / wide
			lump := noise2(u*2.2+s.seed, v*4.4+s.seed*3)
			round := 1 - u*u - (v-0.42)*(v-0.42)*3.4
			cov := (round + (lump-0.5)*0.9) * 2.2
			// lit from over on the right
			c.put(i, j, s.d, cov, mix(darkest, lightest, clamp01(0.15+0.55*v+0.22*u+0.7*(lump-0.5))))
		}
	}
}

// cane draws a clump of bamboo, its top swaying in the wind.
func (c *terraces) cane(s *standing, l *light, fog func(rgb) rgb) {
	tall := s.size * s.scale
	sp := c.canes[int(s.seed)%len(c.canes)].fit(tall)
	green := rgb{0.115, 0.165, 0.030}
	sun, fill := green.mul(l.day).times(0.15+0.85*s.clear), green.mul(l.fill)
	darkest, lightest := fog(fill.times(0.40).add(sun.times(0.06))), fog(sun.times(1.25).add(fill.times(1.1)))
	sway := (0.018 + 0.05*l.gust) * float32(math.Sin(float64(l.t*1.1+s.seed+s.x)))
	near := smooth32(0.45, 1.0, s.d) // what you pass through isn't there
	for j := max(0, int(s.sy-tall)); j <= min(c.ph-1, int(s.sy)); j++ {
		v := 1 - (s.sy-float32(j)-0.5)/tall
		row := int(v * float32(sp.size))
		if row < 0 || row >= sp.size {
			continue
		}
		left := s.sx + (sway*(1-v)*(1-v)-0.5)*tall
		from, to := sp.ends[row][0], sp.ends[row][1]
		for i := max(0, int(left+float32(from)/float32(sp.size)*tall)); i <= min(c.pw-1, int(left+float32(to)/float32(sp.size)*tall)); i++ {
			if cov, lit := sp.at((float32(i)+0.5-left)/tall, v); cov > 0.02 {
				c.put(i, j, s.d, cov*near*min(1, (1-v)*14), mix(darkest, lightest, lit*(0.55+0.45*(1-v))))
			}
		}
	}
}

// hut is a wooden house under a big grey roof, with a lamp in it at
// night.
func (c *terraces) hut(s *standing, l *light, fog func(rgb) rgb) {
	tall := s.size * s.scale
	wide := tall * 0.95
	thatch, wood := rgb{0.24, 0.23, 0.22}, rgb{0.13, 0.085, 0.055}
	light := func(col rgb, face float32) rgb {
		return fog(col.mul(l.day).times(s.clear * face).add(col.mul(l.fill)))
	}
	bright, dark, wall := light(thatch, 0.85), light(thatch, 0.30), light(wood, 0.30)
	lamp := rgb{3.0, 1.5, 0.42}.times(clamp01(l.night*1.4-0.15) * exp32(-s.d*0.08))
	for j := int(s.sy - tall); j <= int(s.sy); j++ {
		v := (s.sy - float32(j) - 0.5) / tall
		for i := int(s.sx - wide); i <= int(s.sx+wide); i++ {
			u := (float32(i) + 0.5 - s.sx) / wide
			if v > 0.36 { // the roof: hipped, wide at its eaves
				half := lerp(1, 0.42, clamp01((v-0.36)/0.60))
				col := bright
				if u < -half+0.45*(1-(v-0.36)) {
					col = dark
				}
				c.put(i, j, s.d, (half-abs32(u))*wide+0.5, col)
			} else if abs32(u) < 0.74 {
				c.put(i, j, s.d, 1, wall)
			}
		}
	}
	if l.night > 0.1 {
		x, y := int(s.sx), int(s.sy-tall*0.2)
		if x >= 0 && y >= 0 && x < c.pw && y < c.ph && c.dist[y*c.pw+x] > s.d*0.96-0.1 {
			c.dot(float64(s.sx-wide*0.3), float64(s.sy-tall*0.2), lamp)
			c.dot(float64(s.sx+wide*0.3), float64(s.sy-tall*0.2), lamp.times(0.7))
		}
	}
}

// egrets are good news by day: a flock gets up from the paddies and goes
// off up the valley.
func (c *terraces) egrets(m moment, l *light) {
	const takes = 11
	if m.cheer > takes {
		return
	}
	lit := l.day.times(0.50).add(l.fill.times(0.8))
	for n := 12; n >= 0; n-- {
		k := float64(n)
		since := m.cheer - 0.16*k
		if since < 0 {
			continue
		}
		p := since / takes
		far := 1 - 0.72*p
		white := rgb{0.95, 0.94, 0.90}.mul(lit)
		c.fly(bird{
			x: c.aspect*(0.16+0.55*p) + (frac(k*0.618)-0.5)*0.75*far + 0.02*math.Sin(since*1.3+k), y: 0.92 - 0.72*math.Pow(p, 0.55) + (frac(k*0.7549)-0.5)*0.30*far + 0.012*math.Sin(since*1.9+k*2),
			span: (0.13 + 0.05*frac(k*0.271)) * far, flap: 0.85 * math.Sin(since*(8+frac(k*0.37))+k), bank: -0.08, tail: 0.10,
			body: white, wing: [3]rgb{white, white, white.times(0.85)},
		})
	}
}

// lanterns are good news by night: paper ones, let go from the villages,
// each lifted by its own flame.
func (c *terraces) lanterns(m moment, night float32) {
	const takes = 22
	if m.cheer > takes {
		return
	}
	ph := float64(c.ph)
	for n := range 46 {
		k := float64(n)
		since := m.cheer - 5*frac(k*0.618)
		if since < 0 {
			continue
		}
		near := 0.25 + 0.75*frac(k*0.7549)*frac(k*0.7549)
		x := frac(k*0.5698)*c.aspect + 0.05*math.Sin(since*0.35+k) + since*0.006
		y := valleyLine + 0.10 + 0.50*near - since*(0.030+0.032*near)
		fade := float32(smooth(0, 1, since) * (1 - smooth(takes-5, takes, m.cheer)))
		flick := float32(0.85 + 0.15*math.Sin(m.t*5+k*3))
		size := max(0.45, near*0.017*ph)
		for j := int(y*ph - size*1.3); j <= int(y*ph+size*1.3); j++ {
			v := (float64(j) + 0.5 - y*ph) / (size * 1.3)
			if j < 0 || j >= c.ph || v*v >= 1 {
				continue
			}
			// brightest at the foot, where the flame is
			col := mix(rgb{1.0, 0.34, 0.07}, rgb{2.4, 1.25, 0.36}, float32(v*0.5+0.5)).times(flick * night * 1.3)
			k := max(0, min(c.pw-1, int(x*ph)))
			c.span(j, x*ph, size*(0.80-0.18*v), mix(c.light[j*c.pw+k], col, fade))
		}
	}
}

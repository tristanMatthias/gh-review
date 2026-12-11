package backdrop

import (
	"math"
	"math/rand/v2"
	"sync"

	"github.com/lucasb-eyer/go-colorful"
)

// The Sahara: flying low over the dunes, towards the sun.
//
// Wind heaps sand up a long gentle slope to a sharp crest, and it slides
// down the far side at 33°, as steep as dry sand will stand. The low sun
// does the rest: it rakes the ripples and throws the slip faces into
// shadow lit only by the sky, which is why they're blue.
//
// The land is worked out once, with how high the sun must be to reach each
// place. The view is drawn a column at a time, from your feet to the
// horizon, so what a dune hides is never looked at.
//
// How sand glitters and shines near the sun follows "Sand Rendering in
// Journey" (John Edwards, GDC 2013).
type dunes struct {
	canvas
	stars []star
	land  *relief
	open  []float32 // how much of each pixel is sky
}

const dunesLine = 0.36

var bakeDunes = sync.OnceValue(func() *relief { return bakeRelief(duneAt, 2) })

// duneAt is the height of the land over 0–1 each way, meeting at the edges.
func duneAt(x, z float32) float32 {
	// one ridge: up gently with the wind, then over the crest
	ridge := func(p float32) float32 {
		_, p = floor32(p)
		if p < 0.72 {
			p /= 0.72
			return p * p * (1.9 - 0.9*p)
		}
		p = (1 - p) / 0.28
		return p * (0.75 + 0.25*p)
	}
	bend := 1.25*looped(x, z, 3, 7) + 0.42*looped(x, z, 7, 40)
	big := ridge(-3*x-z+bend) * (0.30 + 1.35*smooth32(0.15, 0.85, looped(x, z, 4, 90)))
	small := ridge(-6*x-3*z+1.7*bend+0.4*looped(x, z, 11, 14)) * (0.10 + 0.34*looped(x, z, 5, 120))
	return 1.30*big + 0.75*small*(1-0.5*big) + 0.35*looped(x, z, 2, 60)
}

func newDunes(pw, ph int) painter {
	c := &dunes{canvas: newCanvas(pw, ph), land: bakeDunes(), open: make([]float32, pw*ph)}
	c.stars = c.starry(rand.New(rand.NewPCG(4, 33)), dunesLine+0.04)
	return c
}

// flight wanders left and right over the dunes.
func (c *dunes) flight(t float64, a *air) flight {
	path := func(t float64) (x, dx float64) {
		return 3.0*math.Sin(t*0.047) + 1.1*math.Sin(t*0.113), 3.0*0.047*math.Cos(t*0.047) + 1.1*0.113*math.Cos(t*0.113)
	}
	f := follow(path, t, 0.42, 0.8)
	f.y = f.above(c.land) + 1.45 + 0.15*float32(math.Sin(t*0.21))
	f.line = dunesLine
	f.sunAt(c.aspect, min(0.26, a.high*0.85))
	return f
}

func (c *dunes) paint(px []colorful.Color, m moment) {
	a := airAt(m.hour)
	if a.night < 0.5 { // desert air is dusty: paler, and warm low down
		a.horizon = mix(a.horizon, rgb{1.0, 0.80, 0.58}.times(0.35*(a.sun.r+0.1)), 0.35)
	}
	f := c.flight(m.t, &a)
	t := float32(math.Mod(m.t, 20000))
	flare := 1 + 0.4*float32(swell(m.cheer, 0.6, 5))
	l := light{air: &a, t: t, gust: float32(0.12 + swell(m.nudge, 0.6, 3)), slope: float32(a.high)*1.25 + 0.015}
	// a camera stops down at midday
	l.day = a.sun.times(flare * (1 - 0.36*smooth32(0.10, 0.30, float32(a.high))*(1-a.night)))
	l.fill = a.shade.times(1.05).add(rgb{0.030, 0.042, 0.075}.times(a.night))
	l.sun = sunward(l.slope)
	c.survey(&f, c.open, nil, func(x, z, _ float32) float32 { return c.land.high(x, z) }, func(x, z, far, dx, dz float32) rgb {
		return c.grains(x, z, far, dx, dz, &f, &l)
	})
	c.skyOver(&f, &a, c.open, t, flare)
	if a.night > 0.05 {
		for _, s := range c.stars {
			c.light[s.k] = c.light[s.k].add(s.col.times(a.night * c.open[s.k] * float32(0.75+0.25*math.Sin(m.t*s.rate+s.phase))))
		}
		if a.night > 0.5 {
			c.shoot(m.cheer, c.aspect*0.85, 0.03)
			c.shoot(m.cheer-0.9, c.aspect*0.5, 0.05)
		}
	}
	if a.night < 0.6 {
		c.falcon(m.cheer, &a)
	}
	c.bloom(0.95, 20)
	c.expose(px, 0.36)
}

// light is what falls on the sand.
type light struct {
	*air
	day, fill rgb // from the sun and from the sky
	sun       [3]float32
	slope     float32 // the sun's, over the ground
	t, gust   float32
}

// grains is the light from the sand at a place, far away along dx, dz.
func (c *dunes) grains(x, z, far, dx, dz float32, f *flight, l *light) rgb {
	s := c.land.at(x, z)
	// ripples, across the wind, until they're too small to see
	wide := far * far * 0.011 / max(0.4, f.y-s.h) // what a pixel covers of the ground
	if fine := clamp01(1.15 - wide/0.085); fine > 0 {
		const kx, kz = 2 * math.Pi / reliefSpan * 150, -2 * math.Pi / reliefSpan * 225
		r := sin32(x*kx+z*kz+5*noise2(x*2, z*2)) * 0.36 * fine * (0.35 + noise2(x*1, z*1))
		s.dx, s.dz = s.dx+r*0.55, s.dz-r*0.83
	}
	n := 1 / sqrt32(1+s.dx*s.dx+s.dz*s.dz)
	nx, nz := -s.dx*n, -s.dz*n
	face := nx*l.sun[0] + n*l.sun[1] + nz*l.sun[2]
	lit := smooth32(-0.035, 0.045, l.slope-s.clear) * max(0, face)
	// looking into the sun, sand shines at a glance, and grains flash
	vy := (f.y - s.h) / far
	v := 1 / sqrt32(1+vy*vy)
	hx, hy, hz := l.sun[0]-dx*v, l.sun[1]+vy*v, l.sun[2]-dz*v
	half := max(0, nx*hx+n*hy+nz*hz) / sqrt32(hx*hx+hy*hy+hz*hz+1e-6)
	shine := half * half
	shine *= shine
	shine *= shine * shine * shine
	gold := mix(rgb{0.60, 0.25, 0.075}, rgb{0.74, 0.37, 0.135}, noise2(x*1+9, z*1))
	gold = mix(gold, rgb{0.36, 0.38, 0.46}, 0.75*l.night) // no colours by moonlight
	day := l.day
	out := gold.mul(day).times(lit * 1.45).add(day.times(lit * shine * 0.30))
	out = out.add(gold.mul(l.fill).times(0.5 + 0.5*n))           // the sky
	out = out.add(gold.mul(day).times(0.085 * (1.2 - n + 0.35))) // and from the sand all round
	if far < 5 && lit > 0.05 {
		gx, _ := floor32(x * 48)
		gz, _ := floor32(z * 48)
		g := grain[perm[int(perm[gx&255])+gz&255]]
		if g > 0.985 {
			out = out.add(day.times(shine * lit * 2.2 * (1 - far/5)))
		}
	}
	// sand on the wind, in long snakes over the ground
	if l.gust > 0.02 {
		snake := noise2((x*0.55+z*0.83)*1.2+l.t*0.35, (x*0.83-z*0.55)*7-l.t*0.9)
		out = mix(out, gold.mul(day.times(0.12+0.95*lit).add(l.fill)).times(0.9), clamp01(smooth32(0.55, 0.95, snake)*l.gust*(0.4+0.05*min(7, far))))
	}
	haze := l.horizon.times(0.80).add(day.times(0.10 * max(0, dx*sunwardX+dz*sunwardZ) * (1 - l.night)))
	return mix(haze, out, exp32(-far*0.034))
}

// falcon is good news: it draws level, looks you over, and peels away.
func (c *dunes) falcon(since float64, a *air) {
	const stays = 9
	if since > stays {
		return
	}
	p := since / stays
	in, out := smooth(0, 0.3, p), smooth(0.72, 1, p)
	dark := a.shade.times(0.25).add(a.sun.times(0.045))
	flap := 0.22 + 0.05*math.Sin(since*1.7)
	if beat := smooth(0.0, 0.12, p) * (1 - smooth(0.18, 0.3, p)); beat > 0 || out > 0 {
		flap += 0.7 * max(beat, out) * math.Sin(since*9)
	}
	c.fly(bird{
		x:    c.aspect*(0.30-0.5*(1-in)) + 0.05*math.Sin(since*0.8) + c.aspect*0.9*out*out,
		y:    0.30 + 0.25*(1-in) + 0.025*math.Sin(since*1.1) - 0.45*out,
		span: 0.34 * (1 - 0.6*out), flap: flap, bank: 0.12*math.Sin(since*0.8+0.8) - 0.5*(1-in) - 0.6*out*(1-out)*4, tail: 0.14,
		body: dark.mul(rgb{1.3, 1.0, 0.8}), wing: [3]rgb{dark.mul(rgb{1.7, 1.2, 0.8}), dark.mul(rgb{1.4, 1.0, 0.75}), dark.times(0.7)},
	})
}

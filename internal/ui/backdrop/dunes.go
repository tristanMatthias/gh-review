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
	land  *sands
	open  []float32 // how much of each pixel is sky
}

// sand is a place in the desert: its height, its slope, and the slope of
// the line from it to the sun when that just clears the dunes between.
type sand struct{ h, dx, dz, clear float32 }

type sands [sandN * sandN]sand

const (
	sandN     = 512
	sandSpan  = 32.0 // how wide the land is before it repeats
	dunesLine = 0.36
	sunwardX  = 0.50 // which way the sun is, along the ground
	sunwardZ  = 0.866
)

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

var bakeSands = sync.OnceValue(func() *sands {
	s := new(sands)
	parallel(sandN, func(j int) {
		for i := range sandN {
			s[j*sandN+i].h = duneAt(float32(i)/sandN, float32(j)/sandN)
		}
	})
	// wind rounds the very edge of a crest
	for range 2 {
		was := new(sands)
		*was = *s
		parallel(sandN, func(j int) {
			up, down := (j-1)&(sandN-1)*sandN, (j+1)&(sandN-1)*sandN
			for i := range sandN {
				l, r := (i-1)&(sandN-1), (i+1)&(sandN-1)
				s[j*sandN+i].h = was[j*sandN+i].h*0.36 + (was[j*sandN+l].h+was[j*sandN+r].h+was[up+i].h+was[down+i].h)*0.16
			}
		})
	}
	const cell = sandSpan / sandN
	parallel(sandN, func(j int) {
		for i := range sandN {
			at := func(a, b int) float32 { return s[(j+b)&(sandN-1)*sandN+(i+a)&(sandN-1)].h }
			p := &s[j*sandN+i]
			p.dx, p.dz = (at(1, 0)-at(-1, 0))/(2*cell), (at(0, 1)-at(0, -1))/(2*cell)
			p.clear = -1
			for d := float32(1.5); d < 130; d = d*1.13 + 0.4 {
				p.clear = max(p.clear, (at(int(d*sunwardX+0.5), int(d*sunwardZ+0.5))-p.h)/(d*cell))
			}
		}
	})
	return s
})

// at is the land at a place, smoothly between its own.
func (s *sands) at(x, z float32) sand {
	xi, fx := floor32(x * (sandN / sandSpan))
	zi, fz := floor32(z * (sandN / sandSpan))
	x0, x1 := xi&(sandN-1), (xi+1)&(sandN-1)
	r0, r1 := zi&(sandN-1)*sandN, (zi+1)&(sandN-1)*sandN
	a, b, c, d := &s[r0+x0], &s[r0+x1], &s[r1+x0], &s[r1+x1]
	p, q, u, v := (1-fx)*(1-fz), fx*(1-fz), (1-fx)*fz, fx*fz
	return sand{a.h*p + b.h*q + c.h*u + d.h*v, a.dx*p + b.dx*q + c.dx*u + d.dx*v, a.dz*p + b.dz*q + c.dz*u + d.dz*v, a.clear*p + b.clear*q + c.clear*u + d.clear*v}
}

// high is at's height alone.
func (s *sands) high(x, z float32) float32 {
	xi, fx := floor32(x * (sandN / sandSpan))
	zi, fz := floor32(z * (sandN / sandSpan))
	x0, x1 := xi&(sandN-1), (xi+1)&(sandN-1)
	r0, r1 := zi&(sandN-1)*sandN, (zi+1)&(sandN-1)*sandN
	a, c := s[r0+x0].h, s[r1+x0].h
	a += (s[r0+x1].h - a) * fx
	return a + (c+(s[r1+x1].h-c)*fx-a)*fz
}

func newDunes(pw, ph int) painter {
	c := &dunes{canvas: newCanvas(pw, ph), land: bakeSands(), open: make([]float32, pw*ph)}
	c.stars = c.starry(rand.New(rand.NewPCG(4, 33)), dunesLine+0.04)
	return c
}

// flight is where you are and which way you face: wandering left and
// right, and leaning into it, over the land as it rises and falls.
type flight struct {
	x, y, z    float32
	fx, fz     float32 // ahead, along the ground
	lean       float32
	sunX, rise float32 // where the sun is on screen
}

func (c *dunes) flight(t float64, a *air) flight {
	const pace = 0.42
	var f flight
	path := func(t float64) (x, dx float64) {
		return 3.0*math.Sin(t*0.047) + 1.1*math.Sin(t*0.113), 3.0*0.047*math.Cos(t*0.047) + 1.1*0.113*math.Cos(t*0.113)
	}
	x, dx := path(t)
	_, next := path(t + 1.5)
	f.x, f.z = float32(x), float32(math.Mod(t*pace, 256)) // 8 times round the land
	yaw := math.Atan2(dx, pace) * 0.8
	f.fx, f.fz = float32(math.Sin(yaw)), float32(math.Cos(yaw))
	f.lean = float32((next - dx) * 1.1)
	// over what's ahead, mostly the highest of it
	for n := range 36 {
		d := float32(n)*0.17 - 0.8
		h := max(0, c.land.high(f.x+f.fx*d, f.z+f.fz*d))
		f.y += h * h * h * h / 36
	}
	f.y = sqrt32(sqrt32(f.y)) + 1.45 + 0.15*float32(math.Sin(t*0.21))
	// the sun's fixed in the world, so it slides across as you turn
	across, ahead := sunwardX*f.fz-sunwardZ*f.fx, sunwardX*f.fx+sunwardZ*f.fz
	f.sunX = float32(c.aspect)/2 + across/max(0.3, ahead)*0.87
	f.rise = min(0.26, float32(a.high)*0.85)
	return f
}

func (c *dunes) paint(px []colorful.Color, m moment) {
	a := airAt(m.hour)
	if a.night < 0.5 { // desert air is dusty: paler, and warm low down
		a.horizon = mix(a.horizon, rgb{1.0, 0.80, 0.58}.times(0.35*(a.sun.r+0.1)), 0.35)
	}
	f := c.flight(m.t, &a)
	t := float32(math.Mod(m.t, 20000))
	ph := float32(c.ph)
	flare := 1 + 0.4*float32(swell(m.cheer, 0.6, 5))
	l := light{air: &a, t: t, gust: float32(0.12 + swell(m.nudge, 0.6, 3)), slope: float32(a.high)*1.25 + 0.015}
	// a camera stops down at midday
	l.day = a.sun.times(flare * (1 - 0.36*smooth32(0.10, 0.30, float32(a.high))*(1-a.night)))
	l.fill = a.shade.times(1.05).add(rgb{0.030, 0.042, 0.075}.times(a.night))
	nx, ny, nz := norm3(sunwardX, float64(l.slope), sunwardZ)
	l.sun = [3]float32{float32(nx), float32(ny), float32(nz)}
	parallel(c.pw, func(i int) {
		x := (float32(i) + 0.5) / ph
		c.column(i, x-float32(c.aspect)/2, &f, &l)
	})
	parallel(c.ph, func(j int) {
		y := (float32(j) + 0.5) / ph
		for i := range c.pw {
			k := j*c.pw + i
			if c.open[k] > 0.004 {
				x := (float32(i) + 0.5) / ph
				line := dunesLine + f.lean*(x-float32(c.aspect)/2)
				c.light[k] = c.light[k].add(a.sky(x, line-y, f.sunX, f.rise, ph, t, flare).times(c.open[k]))
			}
		}
	})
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

// column draws the land on one column of the screen, x from its middle,
// nearest first: only what rises above all that's nearer is seen. What's
// left over is open to the sky.
func (c *dunes) column(i int, x float32, f *flight, l *light) {
	const lens = 1.15
	ph := float32(c.ph)
	for j := range c.ph {
		c.light[j*c.pw+i], c.open[j*c.pw+i] = rgb{}, 1
	}
	line := dunesLine + f.lean*x
	dx, dz := f.fx+f.fz*x*lens, f.fz-f.fx*x*lens
	long := sqrt32(dx*dx + dz*dz)
	top := ph // the highest so far, in pixels
	was, d0 := f.y-c.land.high(f.x+dx*0.35, f.z+dz*0.35), float32(0.35)
	look := func(d float32) (drop, y float32) {
		drop = f.y - c.land.high(f.x+dx*d, f.z+dz*d)
		return drop, (line + drop/(d*lens)) * ph
	}
	rising := false
	for d := d0; d < 48; {
		step := 0.010 + 0.021*d
		d += step
		drop, y := look(d)
		if rising && y >= top { // just over a crest: find its very top
			for n := range 6 {
				e := d0 + (d-d0)*float32(n+1)/7
				if dr, ye := look(e); ye < y {
					drop, y, d = dr, ye, e
				}
			}
		}
		rising = y < top
		if !rising {
			was, d0 = drop, d
			continue
		}
		for j := min(c.ph-1, int(top)); j >= max(0, int(y)); j-- {
			cov := min(top, float32(j+1)) - max(y, float32(j))
			if cov <= 0 {
				continue
			}
			// where the ray through what's covered meets the slope between the last two
			k := ((min(top, float32(j+1))+max(y, float32(j)))/2/ph - line) * lens
			g := clamp01((was - k*d0) / (k*(d-d0) - (drop - was) + 1e-6))
			at := d0 + (d-d0)*g
			n := j*c.pw + i
			c.light[n] = c.light[n].add(c.grains(f.x+dx*at, f.z+dz*at, at*long, dx/long, dz/long, f, l).times(cov))
			c.open[n] = max(0, c.open[n]-cov)
		}
		if top = y; top <= 0 {
			return
		}
		was, d0 = drop, d
	}
}

// grains is the light from the sand at a place, far away along dx, dz.
func (c *dunes) grains(x, z, far, dx, dz float32, f *flight, l *light) rgb {
	s := c.land.at(x, z)
	// ripples, across the wind, until they're too small to see
	wide := far * far * 0.011 / max(0.4, f.y-s.h) // what a pixel covers of the ground
	if fine := clamp01(1.15 - wide/0.085); fine > 0 {
		const kx, kz = 2 * math.Pi / sandSpan * 150, -2 * math.Pi / sandSpan * 225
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

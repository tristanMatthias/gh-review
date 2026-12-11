package backdrop

import "math"

// Flying over land: what the dunes and the rice terraces have in common.
//
// The land is a square of heights that repeats. It's worked out once, with
// how high the sun must be to reach each place. The view is drawn a column
// at a time, from your feet to the horizon, so what a hill hides is never
// looked at.

// lay is a place in the land: its height, its slope, and the slope of
// the line from it to the sun when that just clears the hills between.
type lay struct{ h, dx, dz, clear float32 }

type relief [reliefN * reliefN]lay

const (
	reliefN    = 512
	reliefSpan = 32.0 // how wide the land is before it repeats
	sunwardX   = 0.50 // which way the sun is, along the ground
	sunwardZ   = 0.866
)

// bakeRelief works out the land from its height over 0–1 each way, which
// must meet at the edges, worn smooth so many times over.
func bakeRelief(height func(x, z float32) float32, worn int) *relief {
	s := new(relief)
	parallel(reliefN, func(j int) {
		for i := range reliefN {
			s[j*reliefN+i].h = height(float32(i)/reliefN, float32(j)/reliefN)
		}
	})
	for range worn {
		was := new(relief)
		*was = *s
		parallel(reliefN, func(j int) {
			up, down := (j-1)&(reliefN-1)*reliefN, (j+1)&(reliefN-1)*reliefN
			for i := range reliefN {
				l, r := (i-1)&(reliefN-1), (i+1)&(reliefN-1)
				s[j*reliefN+i].h = was[j*reliefN+i].h*0.36 + (was[j*reliefN+l].h+was[j*reliefN+r].h+was[up+i].h+was[down+i].h)*0.16
			}
		})
	}
	const cell = reliefSpan / reliefN
	parallel(reliefN, func(j int) {
		for i := range reliefN {
			at := func(a, b int) float32 { return s[(j+b)&(reliefN-1)*reliefN+(i+a)&(reliefN-1)].h }
			p := &s[j*reliefN+i]
			p.dx, p.dz = (at(1, 0)-at(-1, 0))/(2*cell), (at(0, 1)-at(0, -1))/(2*cell)
			p.clear = -1
			for d := float32(1.5); d < 130; d = d*1.13 + 0.4 {
				p.clear = max(p.clear, (at(int(d*sunwardX+0.5), int(d*sunwardZ+0.5))-p.h)/(d*cell))
			}
		}
	})
	return s
}

// at is the land at a place, smoothly between its own.
func (s *relief) at(x, z float32) lay {
	xi, fx := floor32(x * (reliefN / reliefSpan))
	zi, fz := floor32(z * (reliefN / reliefSpan))
	x0, x1 := xi&(reliefN-1), (xi+1)&(reliefN-1)
	r0, r1 := zi&(reliefN-1)*reliefN, (zi+1)&(reliefN-1)*reliefN
	a, b, c, d := &s[r0+x0], &s[r0+x1], &s[r1+x0], &s[r1+x1]
	p, q, u, v := (1-fx)*(1-fz), fx*(1-fz), (1-fx)*fz, fx*fz
	return lay{a.h*p + b.h*q + c.h*u + d.h*v, a.dx*p + b.dx*q + c.dx*u + d.dx*v, a.dz*p + b.dz*q + c.dz*u + d.dz*v, a.clear*p + b.clear*q + c.clear*u + d.clear*v}
}

// high is at's height alone.
func (s *relief) high(x, z float32) float32 {
	xi, fx := floor32(x * (reliefN / reliefSpan))
	zi, fz := floor32(z * (reliefN / reliefSpan))
	x0, x1 := xi&(reliefN-1), (xi+1)&(reliefN-1)
	r0, r1 := zi&(reliefN-1)*reliefN, (zi+1)&(reliefN-1)*reliefN
	a, c := s[r0+x0].h, s[r1+x0].h
	a += (s[r0+x1].h - a) * fx
	return a + (c+(s[r1+x1].h-c)*fx-a)*fz
}

// sunward is the way to a sun so steep over the ground.
func sunward(slope float32) [3]float32 {
	x, y, z := norm3(sunwardX, float64(slope), sunwardZ)
	return [3]float32{float32(x), float32(y), float32(z)}
}

// flight is where you are over the land and which way you face.
type flight struct {
	x, y, z    float32
	fx, fz     float32 // ahead, along the ground
	lean       float32
	line       float32 // where the horizon is on screen
	sunX, rise float32 // and the sun
}

// follow is a flight along a path, which says how far across you are at a time
// and how fast that's changing, at a pace ahead. You turn with it, and lean.
func follow(path func(t float64) (x, dx float64), t, pace, turn float64) flight {
	x, dx := path(t)
	_, next := path(t + 1.5)
	yaw := math.Atan2(dx, pace) * turn
	return flight{
		x: float32(x), z: float32(math.Mod(t*pace, 512)), // 16 times round the land
		fx: float32(math.Sin(yaw)), fz: float32(math.Cos(yaw)), lean: float32((next - dx) * 1.1),
	}
}

// above is the height of what's ahead, mostly the highest of it.
func (f *flight) above(land *relief) float32 {
	var y float32
	for n := range 36 {
		d := float32(n)*0.17 - 0.8
		h := max(0, land.high(f.x+f.fx*d, f.z+f.fz*d))
		y += h * h * h * h / 36
	}
	return sqrt32(sqrt32(y))
}

// sunAt puts the sun on screen, so high. It's fixed in the world, so it
// slides across as you turn.
func (f *flight) sunAt(aspect, high float64) {
	across, ahead := sunwardX*f.fz-sunwardZ*f.fx, sunwardX*f.fx+sunwardZ*f.fz
	f.sunX = float32(aspect)/2 + across/max(0.3, ahead)*0.87
	f.rise = float32(high)
}

const lens = 1.15 // how wide the view is

// survey draws the land: high is its height at a place so far off, and lit
// its light, seen along dx, dz. open is left with how much of each pixel is
// sky, and dist, if it's wanted, with how far off the land in it is.
//
// Only what rises above all that's nearer is seen.
func (c *canvas) survey(f *flight, open, dist []float32, high func(x, z, d float32) float32, lit func(x, z, far, dx, dz float32) rgb) {
	parallel(c.pw, func(i int) {
		ph := float32(c.ph)
		x := (float32(i)+0.5)/ph - float32(c.aspect)/2
		for j := range c.ph {
			c.light[j*c.pw+i], open[j*c.pw+i] = rgb{}, 1
			if dist != nil {
				dist[j*c.pw+i] = 1e6
			}
		}
		line := f.line + f.lean*x
		dx, dz := f.fx+f.fz*x*lens, f.fz-f.fx*x*lens
		long := sqrt32(dx*dx + dz*dz)
		top := ph // the highest so far, in pixels
		look := func(d float32) (drop, y float32) {
			drop = f.y - high(f.x+dx*d, f.z+dz*d, d)
			return drop, (line + drop/(d*lens)) * ph
		}
		d0 := float32(0.35)
		was, _ := look(d0)
		rising, last := false, top // whether the land was, and how high it got
		for d := d0; d < 48; {
			d += 0.010 + 0.021*d
			drop, y := look(d)
			crest := rising && y >= last
			if crest { // just over it: find its very top
				for n := range 6 {
					e := d0 + (d-d0)*float32(n+1)/7
					if dr, ye := look(e); ye < y {
						drop, y, d = dr, ye, e
					}
				}
			}
			if y >= top { // hidden
				rising = false
				was, d0 = drop, d
				continue
			}
			rising, last = true, y
			if !crest && top-y < 0.5 { // hardly any more: wait for the rest
				continue
			}
			for j := min(c.ph-1, int(top)); j >= max(0, int(y)); j-- {
				cov := min(top, float32(j+1)) - max(y, float32(j))
				if cov <= 0 {
					continue
				}
				// where the ray through what's covered meets the slope
				// between the last two
				k := ((min(top, float32(j+1))+max(y, float32(j)))/2/ph - line) * lens
				g := clamp01((was - k*d0) / (k*(d-d0) - (drop - was) + 1e-6))
				at := d0 + (d-d0)*g
				n := j*c.pw + i
				c.light[n] = c.light[n].add(lit(f.x+dx*at, f.z+dz*at, at*long, dx/long, dz/long).times(cov))
				open[n] = max(0, open[n]-cov)
				if dist != nil {
					dist[n] = min(dist[n], at)
				}
			}
			if top = y; top <= 0 {
				return
			}
			was, d0 = drop, d
		}
	})
}

// skyOver adds the sky, as much as there is of it.
func (c *canvas) skyOver(f *flight, a *air, open []float32, t, flare float32) {
	ph := float32(c.ph)
	parallel(c.ph, func(j int) {
		y := (float32(j) + 0.5) / ph
		for i := range c.pw {
			k := j*c.pw + i
			if open[k] > 0.004 {
				x := (float32(i) + 0.5) / ph
				line := f.line + f.lean*(x-float32(c.aspect)/2)
				c.light[k] = c.light[k].add(a.sky(x, line-y, f.sunX, f.rise, ph, t, flare).times(open[k]))
			}
		}
	})
}

package backdrop

import (
	"math"
	"math/rand/v2"
	"sync"

	"github.com/lucasb-eyer/go-colorful"
)

// The clouds: from just above them, looking out to the horizon.
//
// They're a volume, not a surface: each ray is followed through them a
// step at a time, adding up the light scattered towards the eye and losing
// what's behind (Beer's law). Water drops scatter light mostly onwards, so
// clouds between you and the sun have bright rims (the Henyey-Greenstein
// function), and light bounces about inside, which is why they're white
// and not grey: a second, gentler falloff stands in for that.
//
// The sun and the colours follow the hour.
type clouds struct {
	canvas
	stars []star
	block *billows
	seen  []rgb // what's been worked out, a quarter of it afresh each frame
	frame int
}

// billows is the clouds themselves, baked the first time they're shown: at
// each point of a block that repeats, how deep inside them it is (below 0,
// how far outside, roughly). Broad swells, heaped with balls, heaped with
// smaller balls: cauliflower, which is what cumulus is.
type billows [blockH * blockW * blockW]float32

const (
	blockW    = 160
	blockH    = 40
	cloudSpan = 16.0 // how wide the block is, and it's blockTall high
	blockTall = cloudTop - cloudFloor
)

var bakeBillows = sync.OnceValue(func() *billows {
	b := new(billows)
	parallel(blockW, func(zi int) {
		z := float32(zi) / blockW
		for xi := range blockW {
			x := float32(xi) / blockW
			swells := smooth32(0.30, 0.70, 0.65*looped(x, z, 4, 8)+0.35*looped(x, z, 9, 60))
			top := -0.30 + 0.75*swells + 0.35*looped(x, z, 13, 31)*swells
			for yi := range blockH {
				y := cloudFloor + blockTall*(float32(yi)+0.5)/blockH
				in := top - y
				if in > 0.6 || in < -0.8 { // no ball reaches here
					b[(yi*blockW+zi)*blockW+xi] = in
					continue
				}
				in += (0.75*(0.62-balls(x, y/cloudSpan, z, 13, 5)) + 0.36*(0.62-balls(x, y/cloudSpan, z, 31, 71))) * (0.5 + 0.5*swells)
				b[(yi*blockW+zi)*blockW+xi] = in
			}
		}
	})
	return b
})

// balls is how far a place is from the nearest of some scattered points, n
// to each side of the block, in gaps between them. It meets itself at the
// edges in x and z.
func balls(x, y, z float32, n, seed int) float32 {
	xi, fx := floor32(x * float32(n))
	yi, fy := floor32(y * float32(n))
	zi, fz := floor32(z * float32(n))
	near := float32(9)
	// how far it is to the cells on each side, this one first: most are
	// further than what's already been found
	side := [3]int{0, -1, 1}
	gap := func(f float32) [3]float32 { return [3]float32{0, f * f, (1 - f) * (1 - f)} }
	gx, gy, gz := gap(fx), gap(fy), gap(fz)
	for k := range 27 {
		i, j, l := k%3, k/3%3, k/9
		if gx[i]+gy[j]+gz[l] >= near {
			continue
		}
		a, b, c := side[i], side[j], side[l]
		h := int(perm[(int(perm[(int(perm[((xi+a+n)%n+seed)&255])+(zi+c+n)%n)&255])+yi+b+seed)&255])
		dx := float32(a) + grain[h] - fx
		dy := float32(b) + grain[perm[h]] - fy
		dz := float32(c) + grain[perm[h+91]] - fz
		near = min(near, dx*dx+dy*dy+dz*dz)
	}
	return sqrt32(near)
}

// at is how deep in cloud a point is, smoothly between the block's own.
func (b *billows) at(x, y, z float32) float32 {
	fy := (y-cloudFloor)*(blockH/blockTall) - 0.5
	if fy >= blockH-1 {
		return -0.1 - (y - cloudTop)
	}
	xi, fx := floor32(x*(blockW/cloudSpan) + blockW*64)
	zi, fz := floor32(z*(blockW/cloudSpan) + blockW*64)
	yi, fy := floor32(max(0, fy))
	x0, z0 := xi%blockW, zi%blockW
	x1, z1 := x0+1, z0+1
	if x1 == blockW {
		x1 = 0
	}
	if z1 == blockW {
		z1 = 0
	}
	slice := func(y int) float32 {
		r0, r1 := (y*blockW+z0)*blockW, (y*blockW+z1)*blockW
		p := b[r0+x0] + (b[r0+x1]-b[r0+x0])*fx
		q := b[r1+x0] + (b[r1+x1]-b[r1+x0])*fx
		return p + (q-p)*fz
	}
	p := slice(yi)
	return p + (slice(yi+1)-p)*fy
}

const (
	cloudHorizon = 0.36 // in heights from the top
	cloudTop     = 1.30 // the highest they reach; the eye is at eyeHeight
	eyeHeight    = 2.70
	cloudFloor   = -0.60
)

func newClouds(pw, ph int) painter {
	c := &clouds{canvas: newCanvas(pw, ph)}
	c.stars = c.starry(rand.New(rand.NewPCG(2, 12)), cloudHorizon)
	c.seen, c.block = make([]rgb, pw*ph), bakeBillows()
	return c
}

// scatter is how much light going cosine c from straight on is sent that
// way, g how much onwards.
func scatter(c, g float32) float32 {
	d := 1 + g*g - 2*g*c
	return (1 - g*g) / (d * sqrt32(d))
}

func (c *clouds) paint(px []colorful.Color, m moment) {
	a := airAt(m.hour)
	t := float32(math.Mod(m.t, 20000))
	ph := float32(c.ph)
	sunX, sunY := float32(c.aspect)*0.66, float32(cloudHorizon-a.high)
	if a.night > 0.5 {
		sunY = max(sunY, 0.12) // the moon stays in sight
	}
	// towards the light, as the rays go: across, up, and away
	lx, ly, lz := norm3(float64(sunX)-c.aspect/2, a.high+0.10, 1)
	light := [3]float32{float32(lx), float32(ly), float32(lz)}
	flare := 1 + 0.7*float32(swell(m.cheer, 0.6, 5))
	flash := float32(0) // a card went: lightning somewhere inside
	if m.nudge < 2.5 {
		flash = float32(math.Exp(-6*m.nudge) + 0.9*math.Exp(-60*(m.nudge-0.35)*(m.nudge-0.35)) + 0.5*math.Exp(-8*math.Abs(m.nudge-0.8)))
	}
	// they drift slowly, so each frame works out one pixel in every four
	// and the rest are from the last three; all of them the first time, or
	// while lightning's about
	all := c.frame == 0 || flash > 0.02
	turn := [4]int{0, 3, 1, 2}[c.frame&3]
	c.frame++
	parallel(c.ph, func(j int) {
		y := (float32(j) + 0.5) / ph
		down := (y - cloudHorizon) * 1.15
		first, by := 0, 1
		if !all {
			if j&1 != turn>>1 {
				return
			}
			first, by = turn&1, 2
		}
		for i := first; i < c.pw; i += by {
			x := (float32(i) + 0.5) / ph
			l := a.sky(x, cloudHorizon-y, sunX, cloudHorizon-sunY, ph, t, flare)
			if down > 0.002 {
				l = c.through(l, (x-float32(c.aspect)/2)*1.15, down, t, light, &a, bayer[j>>1&3][i>>1&3], flare, flash)
			}
			c.seen[j*c.pw+i] = l
		}
	})
	copy(c.light, c.seen)
	if a.night > 0.05 {
		for _, s := range c.stars {
			c.light[s.k] = c.light[s.k].add(s.col.times(a.night * float32(0.75+0.25*math.Sin(m.t*s.rate+s.phase))))
		}
		c.shoot(m.cheer, c.aspect*0.8, 0.03)
	}
	if a.night < 0.6 {
		c.geese(m.cheer, a)
	}
	c.bloom(0.95, 20)
	c.expose(px, 0.35)
}

// through is what's seen along a ray down into the clouds, over behind.
func (c *clouds) through(behind rgb, x, down, t float32, sun [3]float32, a *air, jit, flare, flash float32) rgb {
	norm := 1 / sqrt32(1+x*x+down*down)
	dx, dy, dz := x*norm, -down*norm, norm
	toward := dx*sun[0] + dy*sun[1] + dz*sun[2]
	glow := 0.55 + 0.30*min(5, 0.6*scatter(toward, 0.72)+0.4*scatter(toward, -0.15))
	at := (eyeHeight - cloudTop) / -dy
	last := min(70, (eyeHeight-cloudFloor)/-dy)
	const steps = 56
	var sum rgb
	clear := float32(1)
	first := float32(0)
	drift := t * 0.03
	at += 0.05 * at * jit
	for range steps {
		if at > last || clear < 0.03 {
			break
		}
		px, py, pz := dx*at, eyeHeight+dy*at, dz*at+drift
		room := c.block.at(px, py, pz)
		if room < -0.06 { // clear air: on towards where they could be
			at += max(0.03+0.009*at, -room*0.6)
			continue
		}
		step := 0.030 + 0.009*at
		// the edges boil away
		lump := noise2(px*8+py*5, pz*8-py*6)
		dense := clamp01((room + 0.11*(lump-0.5)) * 11)
		if dense > 0 {
			if first == 0 {
				first = at
			}
			// how much cloud the light came through to get here
			var depth float32
			for _, s := range [3]float32{0.10, 0.28, 0.70} {
				depth += clamp01(c.block.at(px+sun[0]*s, py+sun[1]*s, pz+sun[2]*s)*5+0.2) * s
			}
			depth += max(0, room) * 0.8
			lit := 0.80*exp32(-depth*6.5) + 0.20*exp32(-depth*1.3)
			open := clamp01(0.15 + 0.85*(py+0.3) - 0.8*room)
			l := a.sun.times(lit * glow * 0.50 * flare).add(a.shade.times(0.16 + 0.80*open*open))
			if flash > 0 {
				ex, ez := px+1.1, pz-drift-4.2
				l = l.add(rgb{0.55, 0.60, 0.95}.times(flash * exp32(-(ex*ex+ez*ez)*0.32)))
			}
			kept := exp32(-dense * step * 24)
			sum = sum.add(l.times(clear * (1 - kept)))
			clear *= kept
		}
		at += step
	}
	// what's left is the floor of cloud far below
	sum = sum.add(a.shade.times(0.3 * clear))
	if first == 0 {
		first = last
	}
	return mix(behind, sum, exp32(-first*0.038)) // and it all fades into the distance
}

// geese are good news: a skein of them crosses.
func (c *clouds) geese(since float64, a air) {
	if since > 10 {
		return
	}
	ph := float64(c.ph)
	for n := range 9 {
		row := float64((n + 1) / 2)
		side := float64(1 - 2*(n%2))
		x := c.aspect*1.05 + 0.1 - since*(c.aspect+0.7)/9.5 + row*0.040
		y := 0.19 + row*0.017*side + row*0.008 + 0.01*math.Sin(since*0.9)
		flap := math.Sin(since*7.5 - row*0.7)
		for s := -1.0; s <= 1; s += 0.08 { // wing tip to wing tip
			u := math.Abs(s)
			px, py := x+s*0.017, y-flap*0.011*u*u+0.003*u
			i, j := int(px*ph), int(py*ph)
			if i >= 0 && i < c.pw && j >= 0 && j < c.ph {
				c.over(j*c.pw+i, float32(0.55*(1-0.45*u)), a.shade.times(0.14))
			}
		}
	}
}

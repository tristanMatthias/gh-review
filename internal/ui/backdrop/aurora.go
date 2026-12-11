package backdrop

import (
	"math"
	"math/rand/v2"
	"sync"

	"github.com/lucasb-eyer/go-colorful"
)

// The aurora: northern lights over a still lake and snowy hills.
//
// An aurora is a thin curtain standing along the Earth's magnetic field,
// so each pixel's ray is followed up from 90 km to 300, adding up what it
// passes through. What it passes is the curtain's footprint on the ground
// below, the same at every height, which is what makes the upright rays.
// The colour is which gas is struck, by height: nitrogen's violet along
// the bottom edge, oxygen's green (557.7 nm) from about 100 km, and its
// faint red (630 nm) above 200, where the air is thin enough for it.
type aurora struct {
	canvas
	stars []star
	el    []float32 // how steeply each row looks up: 1/tan
	shore int       // the row the lake begins at
	ridge []float32 // how much of each pixel is hills
	snow  []float32 // and how white they are there
	trees []float32
	soft  []rgb // the curtains, at half size: they've no sharp edges
	hw    int
	frame int

	folds, streaks *tile
}

// How the curtains are folded, and the rays along them: worked out the
// first time they're shown.
var (
	bakeFolds = sync.OnceValue(func() *tile {
		return bake(func(x, y float32) float32 { return (looped(x, y, 8, 3) + 0.5*looped(x, y, 18, 40)) / 1.5 })
	})
	bakeStreaks = sync.OnceValue(func() *tile {
		return bake(func(x, y float32) float32 { return looped(x, y, 64, 90) })
	})
)

const skyline = 0.70

func newAurora(pw, ph int) painter {
	c := &aurora{canvas: newCanvas(pw, ph)}
	c.shore = min(ph, int(skyline*float64(ph))+1)
	r := rand.New(rand.NewPCG(5, 9))
	c.stars = c.starry(r, skyline)
	for j := range c.shore {
		up := (skyline - (float64(j)+0.5)/float64(ph)) * 1.15
		c.el = append(c.el, float32(1/math.Tan(max(0.03, up)+0.10)))
	}
	c.land(r)
	c.hw = (pw + 1) / 2
	c.folds, c.streaks = bakeFolds(), bakeStreaks()
	c.soft = make([]rgb, c.hw*((ph+1)/2+1))
	return c
}

// land is the hills and the trees in front of them: none of it moves.
func (c *aurora) land(r *rand.Rand) {
	n := c.pw * c.ph
	c.ridge, c.snow, c.trees = make([]float32, n), make([]float32, n), make([]float32, n)
	ph := float32(c.ph)
	height := func(x float32) float32 {
		h := 0.06 + 0.17*fbm(x*1.7+4, 2.5, 5)
		return skyline - h*(0.75+0.5*noise2(x*0.8, 9))
	}
	for i := range c.pw {
		x := (float32(i) + 0.5) / ph
		top := height(x)
		for j := range c.shore {
			y := (float32(j) + 0.5) / ph
			k := j*c.pw + i
			c.ridge[k] = clamp01((y-top)*ph + 0.5)
			// snow lies where it's not too steep: rock shows in gullies
			slope := (height(x+0.012) - height(x-0.012)) / 0.024
			rock := fbm(x*22+y*9, y*30, 3)
			c.snow[k] = clamp01(0.62-0.5*slope) * (0.35 + 0.65*smooth32(0.36, 0.56, rock)) * (1 - 0.5*smooth32(0, 0.2, y-top))
		}
	}
	// pines along the shore, tallest at the sides, framing the sky
	for range int(60 * c.aspect) {
		x := r.Float64() * c.aspect
		side := math.Abs(x/c.aspect-0.5) * 2
		h := 0.03 + 0.05*r.Float64() + 0.27*math.Pow(side, 4)*r.Float64()
		c.pine(x, skyline+0.004, h, r.Float64()*100)
	}
}

// pine is a tree h tall: tiers of boughs, each drooping below the last.
func (c *aurora) pine(x, foot, h, seed float64) {
	ph := float64(c.ph)
	for j := max(0, int((foot-h)*ph)); j < min(c.shore, int(foot*ph)+1); j++ {
		down := max(0, ((float64(j)+0.5)/ph-(foot-h))/h)
		tiers := 5 + h*22
		wide := h * 0.19 * down * (0.62 + 0.55*frac(down*tiers)) * (0.8 + 0.4*float64(noise2(float32(down*tiers*2), float32(seed))))
		wide = max(wide, h*0.012)
		for i := max(0, int((x-wide)*ph-1)); i <= min(c.pw-1, int((x+wide)*ph+1)); i++ {
			off := math.Abs((float64(i)+0.5)/ph - x)
			k := j*c.pw + i
			c.trees[k] = max(c.trees[k], float32(max(0, min(1, (wide-off)*ph+0.5))))
		}
	}
}

// bayer is numbers 0–1 spread evenly over each 4×4 pixels.
var bayer = func() (t [4][4]float32) {
	for j, row := range [4][4]float32{{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5}} {
		for i, v := range row {
			t[j][i] = (v + 0.5) / 16
		}
	}
	return
}()

// airglow is the light given off at each height, per step of the way.
type airglow struct {
	h    float32 // in hundreds of km
	next float32 // the next one's
	col  rgb
}

var airglows = func() (out []airglow) {
	const steps = 32
	for i := range steps {
		h := 0.90 + 2.1*math.Pow((float64(i)+0.5)/steps, 1.7)
		per := 2.1 * 1.7 * math.Pow((float64(i)+0.5)/steps, 0.7) / steps
		bell := func(at, below, above float64) float32 {
			d := (h - at) / above
			if h < at {
				d = (h - at) / below
			}
			return float32(math.Exp(-d*d) * per)
		}
		green, violet, red := bell(1.06, 0.07, 0.50), bell(0.94, 0.04, 0.06), bell(2.2, 0.6, 0.7)
		col := rgb{0.10, 1, 0.34}.times(green * 1.0).add(rgb{0.62, 0.16, 1}.times(violet * 0.8)).add(rgb{0.85, 0.10, 0.42}.times(red * 0.11))
		out = append(out, airglow{float32(h), float32(h), col})
	}
	for i := range out[:steps-1] {
		out[i].next = out[i+1].h
	}
	return
}()

func (c *aurora) paint(px []colorful.Color, m moment) {
	t := float32(math.Mod(m.t, 20000))
	wild := float32(1 + 1.1*swell(m.nudge, 0.4, 3)) // a card went: it flares
	// they drift slowly, so each frame works out every other pixel, like a
	// chessboard, and the rest are from the last; all of them the first time
	by, turn := 2, c.frame&1
	if c.frame == 0 {
		by = 1
	}
	first := func(j int) int { return (j + turn) & (by - 1) }
	c.frame++
	parallel((c.shore+1)/2, func(j int) {
		for i := first(j); i < c.hw; i += by {
			az := (float32(i*2) + 1 - float32(c.pw)/2) / float32(c.ph)
			c.soft[j*c.hw+i] = c.curtains(az, c.el[min(c.shore-1, j*2)], t, bayer[j&3][i&3])
		}
	})
	rows := max(1, (c.shore+1)/2)
	parallel(c.shore, func(j int) {
		y := (float32(j) + 0.5) / float32(c.ph)
		base := mix(rgb{0.003, 0.006, 0.018}, rgb{0.012, 0.034, 0.046}, smooth32(0, skyline, y))
		fy := max(0, (float32(j)+0.5)/2-0.5)
		y0 := min(rows-1, int(fy))
		y1 := min(rows-1, y0+1)
		fy -= float32(y0)
		for i := range c.pw {
			fx := max(0, (float32(i)+0.5)/2-0.5)
			x0 := int(fx)
			x1 := min(c.hw-1, x0+1)
			fx -= float32(x0)
			l := mix(mix(c.soft[y0*c.hw+x0], c.soft[y0*c.hw+x1], fx), mix(c.soft[y1*c.hw+x0], c.soft[y1*c.hw+x1], fx), fy)
			c.light[j*c.pw+i] = base.add(l.times(wild))
		}
	})
	c.shine(c.stars, m.t)
	c.shoot(math.Mod(m.t, 47), c.aspect*(0.35+0.6*frac(math.Floor(m.t/47)*0.618)), 0.06) // now and then
	c.shoot(m.cheer, c.aspect*0.8, 0.05)
	c.shoot(m.cheer-0.5, c.aspect*0.55, 0.12)

	// the snow and the trees, in the light of the sky over them
	var sky rgb
	for j := 0; j < c.shore; j += 4 {
		for i := 0; i < c.pw; i += 4 {
			sky = sky.add(c.light[j*c.pw+i])
		}
	}
	sky = sky.times(16 / float32(max(1, c.pw*c.shore)))
	parallel(c.ph, func(j int) {
		if j >= c.shore {
			return
		}
		for i := range c.pw {
			k := j*c.pw + i
			if c.ridge[k] > 0 {
				grey := (sky.r + sky.g + sky.b) / 3
				lit := rgb{0.016, 0.021, 0.036}.add(mix(sky, rgb{grey, grey * 1.1, grey * 1.25}, 0.55).times(0.95)).times(c.snow[k] + 0.06)
				c.over(k, c.ridge[k], lit)
			}
			c.over(k, c.trees[k], rgb{0.0015, 0.0025, 0.0035}.add(sky.times(0.02)))
		}
	})
	parallel(c.ph, func(j int) {
		if j >= c.shore {
			c.lake(j, t)
		}
	})
	c.bloom(0.25, 26)
	c.expose(px, 0.55)
}

// curtains is the aurora along a ray: az across, and out far for each
// height it climbs.
func (c *aurora) curtains(az, out, t, jit float32) rgb {
	var sum rgb
	fade := clamp01(6 / (out * out)) // thick air near the horizon
	if fade < 0.02 {
		return sum
	}
	for i := range airglows {
		a := &airglows[i]
		far := (a.h + (a.next-a.h)*jit) * out
		x, z := az*far*1.25, far
		// the footprint: a long band, folded back and forth
		fold := c.folds.at(x*11+t*0.35, z*9.6-t*0.22)
		v := z*0.62 + 3.6*fold + 0.35*c.folds.at(x*54-t*1.6, z*26+t*0.9) - t*0.004
		_, band := floor32(v)
		d := (band - 0.5) / 0.095
		if d < -2.5 || d > 2.5 {
			continue
		}
		// rays along it, sliding by
		n := c.streaks.at(x*32+fold*36+t*0.64, v*1.2)
		ray := 0.12 + 3.4*n*n*c.streaks.at(x*8.4-t*0.24, 5)
		sum = sum.add(a.col.times(exp32(-d*d) * ray))
	}
	return sum.times(3.75 * fade)
}

// lake mirrors the sky in row j, drawn out by ripples.
func (c *aurora) lake(j int, t float32) {
	ph := float32(c.ph)
	down := (float32(j)+0.5)/ph - skyline
	near := down / (1 - skyline)
	for i := range c.pw {
		x := (float32(i) + 0.5) / ph
		// finer and flatter in the distance
		w := noise2(x*9/(0.3+near)+t*0.12, down*70/(0.35+near)-t*0.5) - 0.5
		var l rgb
		for s := range 3 {
			row := c.shore - 1 - int((down*1.25+(w*0.05+0.012*float32(s-1))*(0.25+near))*ph)
			col := max(0, min(c.pw-1, i+int(w*3*near)))
			l = l.add(c.light[max(0, min(c.shore-1, row))*c.pw+col])
		}
		facing := 0.80 - 0.42*near
		c.light[j*c.pw+i] = l.times(facing / 3).add(rgb{0.0015, 0.004, 0.007})
	}
}

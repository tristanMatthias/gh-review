package backdrop

import "math"

// bird is one in flight, seen from behind and a little above, wings out.
type bird struct {
	x, y, span float64 // in heights of the screen
	flap       float64 // -1 to 1: wings down to up
	bank       float64 // how far it leans: the slope of its wings
	tail       float64 // how long that is, in spans
	body       rgb
	wing       [3]rgb // from the body out
}

// fly draws a bird.
func (c *canvas) fly(b bird) {
	ph := float64(c.ph)
	half := b.span / 2
	for i := max(0, int((b.x-half)*ph)); i <= min(c.pw-1, int((b.x+half)*ph)); i++ {
		s := ((float64(i)+0.5)/ph - b.x) / half
		u := math.Abs(s)
		if u > 1 {
			continue
		}
		// the wing: up to the wrist, then out and swept back to a point
		mid := b.y - b.flap*half*(0.75*u-0.30*u*u) + s*half*b.bank + half*0.16*u*u
		deep := half * 0.17 * (1 - 0.35*u) * math.Sqrt(1-u*u*u)
		col := b.wing[min(2, int(u*3))]
		c.post(i, mid-deep*0.7, mid+deep, col.times(float32(0.8+0.35*b.flap*s)))
	}
	for j := max(0, int((b.y-half*0.26)*ph)); j <= min(c.ph-1, int((b.y+half*(0.25+2*b.tail))*ph)); j++ {
		v := ((float64(j)+0.5)/ph - b.y) / half
		w := 0.11 * math.Sqrt(max(0, 1-v*v*14))
		if v > 0 {
			w = max(w, 0.055*(1-max(0, v)/(0.25+2*b.tail)*0.6))
		}
		c.span(j, (b.x-b.bank*half*v*0.6)*ph, max(0.35, w*half*ph), b.body.times(float32(1.1-0.5*clamp01(float32(v)))))
	}
}

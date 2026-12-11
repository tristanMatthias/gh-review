package backdrop

// What puts things on a canvas, with soft edges.

// over covers cov of pixel k with l.
func (c *canvas) over(k int, cov float32, l rgb) {
	p := &c.light[k]
	p.r, p.g, p.b = p.r+(l.r-p.r)*cov, p.g+(l.g-p.g)*cov, p.b+(l.b-p.b)*cov
}

// dot adds light at a point, x, y in pixels, shared by those it's between.
func (c *canvas) dot(x, y float64, l rgb) {
	i, fx := floor32(float32(x - 0.5))
	j, fy := floor32(float32(y - 0.5))
	for n := range 4 {
		p, q := i+n&1, j+n>>1
		if p >= 0 && p < c.pw && q >= 0 && q < c.ph {
			w := abs32(float32(1-n&1)-fx) * abs32(float32(1-n>>1)-fy)
			c.light[q*c.pw+p] = c.light[q*c.pw+p].add(l.times(w))
		}
	}
}

// span covers w either side of x on row j, as much as it covers of each pixel.
func (c *canvas) span(j int, x, w float64, l rgb) {
	a, b := x-w, x+w
	for i := max(0, int(a)); i < c.pw && float64(i) < b; i++ {
		if cov := min(b, float64(i+1)) - max(a, float64(i)); cov > 0 {
			c.over(j*c.pw+i, float32(cov), l)
		}
	}
}

// post covers column i from top to bot, in heights, as much as it covers of
// each pixel.
func (c *canvas) post(i int, top, bot float64, l rgb) {
	a, b := top*float64(c.ph), bot*float64(c.ph)
	for j := max(0, int(a)); j < c.ph && float64(j) < b; j++ {
		if cov := min(b, float64(j+1)) - max(a, float64(j)); cov > 0 {
			c.over(j*c.pw+i, float32(cov), l)
		}
	}
}

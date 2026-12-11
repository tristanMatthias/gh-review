package backdrop

import "math"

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

func newSprite() *sprite {
	return &sprite{size: spriteSize, px: make([][2]float32, spriteSize*spriteSize)}
}

// finish trims a drawn sprite and makes its smaller copies.
func (s *sprite) finish() {
	for at := s; at != nil; at = at.less {
		if at.trim(); at.size > 8 {
			at.less = at.half()
		}
	}
}

// fit is the copy to draw so many pixels tall.
func (s *sprite) fit(tall float32) *sprite {
	for s.less != nil && float32(s.less.size) > tall*0.9 {
		s = s.less
	}
	return s
}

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

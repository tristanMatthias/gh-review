package backdrop

import (
	"math"
	"math/rand/v2"
)

// Randomness that's smooth, for anything that isn't regular.

// noise is smooth and random, 0–1, about one bump to a unit.
func noise(x, y float64) float64 {
	ix, iy := math.Floor(x), math.Floor(y)
	fx, fy := x-ix, y-iy
	fx, fy = fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	at := func(a, b float64) float64 {
		v := math.Sin(a*127.1+b*311.7) * 43758.5453
		return v - math.Floor(v)
	}
	top := at(ix, iy) + (at(ix+1, iy)-at(ix, iy))*fx
	bot := at(ix, iy+1) + (at(ix+1, iy+1)-at(ix, iy+1))*fx
	return top + (bot-top)*fy
}

// grain is random numbers 0–1 to make quick noise from, with perm to mix
// up which is used where.
var grain, perm = func() (g [256]float32, p [512]uint8) {
	r := rand.New(rand.NewPCG(3, 5))
	for i, v := range r.Perm(256) {
		g[i], p[i], p[i+256] = float32(r.Float64()), uint8(v), uint8(v)
	}
	return
}()

func floor32(x float32) (int, float32) {
	i := int(x)
	if float32(i) > x {
		i--
	}
	return i, x - float32(i)
}

// noise2 is noise, many times quicker; it repeats every 256.
func noise2(x, y float32) float32 {
	xi, fx := floor32(x)
	yi, fy := floor32(y)
	fx, fy = fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	a, b := int(perm[xi&255]), int(perm[(xi+1)&255])
	y0, y1 := yi&255, (yi+1)&255
	top := lerp(grain[perm[a+y0]], grain[perm[b+y0]], fx)
	return lerp(top, lerp(grain[perm[a+y1]], grain[perm[b+y1]], fx), fy)
}

// fbm is noise with n finer and fainter layers on it, 0–1.
func fbm(x, y float32, n int) float32 {
	var sum, all float32
	w := float32(1)
	for range n {
		sum, all = sum+w*noise2(x, y), all+w
		x, y, w = 1.6*x+1.2*y+17.3, 1.6*y-1.2*x+9.1, w*0.5
	}
	return sum / all
}

// tile is a picture that repeats, worked out once: for noise that's wanted
// too often to work out each time.
type tile [tileSize * tileSize]float32

const tileSize = 256

// bake fills a tile from f, over 0–1 each way. f must meet itself at the
// edges; see looped.
func bake(f func(x, y float32) float32) *tile {
	t := new(tile)
	parallel(tileSize, func(j int) {
		for i := range tileSize {
			t[j*tileSize+i] = f(float32(i)/tileSize, float32(j)/tileSize)
		}
	})
	return t
}

// at is the tile at x, y, in pixels of it, smoothly between them.
func (t *tile) at(x, y float32) float32 {
	xi, fx := floor32(x)
	yi, fy := floor32(y)
	x0, x1 := xi&(tileSize-1), (xi+1)&(tileSize-1)
	r0, r1 := (yi&(tileSize-1))*tileSize, ((yi+1)&(tileSize-1))*tileSize
	a, b, c, d := t[r0+x0], t[r0+x1], t[r1+x0], t[r1+x1]
	top := a + (b-a)*fx
	return top + (c+(d-c)*fx-top)*fy
}

// looped is noise over 0–1 each way with n bumps, that meets itself.
func looped(x, y float32, n int, seed int) float32 {
	xi, fx := floor32(x * float32(n))
	yi, fy := floor32(y * float32(n))
	fx, fy = fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	at := func(a, b int) float32 { return grain[perm[(int(perm[(a%n+seed)&255])+b%n)&255]] }
	top := lerp(at(xi, yi), at(xi+1, yi), fx)
	return lerp(top, lerp(at(xi, yi+1), at(xi+1, yi+1), fx), fy)
}

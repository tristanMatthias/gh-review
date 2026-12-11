package backdrop

import "strconv"

// pair is a cell's two pixels, its top and its bottom, as 0xRRGGBB.
type pair struct{ top, bot uint32 }

// reel sends a scene to the terminal as a video is sent: only what's
// changed enough to see, and the less there's room for, the more that takes.
//
// It remembers what's on screen, not what was meant to be, so what's a
// little off is never more than a little off.
type reel struct {
	w, h  int
	top   int    // the scene's first row
	open  []bool // the scene shows through here
	blank []bool // it did, and nothing has covered it
	known []bool // shown is what's on screen
	shown []pair
	want  []pair // the last frame, w wide from top
	sweep int    // the next row to send whether it's changed or not
	each  float64
	off   int // how far off a cell may be, lately
}

const (
	// room is about how many bytes a frame gets. Some terminals are at the
	// other end of a network, and all of them have to read it.
	room = 48_000
	// A colour this far off (of 255) can't be seen, and this far can, but
	// not in something that's moving.
	unseen, passable = 3, 14
)

func newReel(w, h int) reel {
	n := w * h
	return reel{w: w, h: h, open: make([]bool, n), blank: make([]bool, n), known: make([]bool, n), shown: make([]pair, n), each: 24, off: unseen}
}

// forget is for when what's on screen is gone.
func (r *reel) forget() { clear(r.known) }

func (r *reel) forgetRow(y int) { clear(r.known[y*r.w : (y+1)*r.w]) }

// leftover is whether any of a scene is on screen that shouldn't be.
func (r *reel) leftover() bool {
	for _, b := range r.blank {
		if b {
			return true
		}
	}
	return false
}

// repair adds what it takes to put back what's been lost of the last frame.
func (r *reel) repair(b []byte) []byte { return r.send(b, 256) }

// frame adds what it takes to show the next.
func (r *reel) frame(b []byte, cells []pair) []byte {
	r.want = cells
	if len(cells) == 0 || r.h == 0 {
		return r.send(b, 256)
	}
	// anything that's gone wrong is put right before long
	r.sweep = (r.sweep + 1) % r.h
	r.forgetRow(r.sweep)

	// how far off can cells be for the rest to fit?
	var by [256]int
	lost := 0
	for k, open := range r.open {
		if !open {
			continue
		}
		if to, ok := r.target(k); ok {
			if r.known[k] { // what isn't is sent whatever it costs, the once
				by[max(apart(to.top, r.shown[k].top), apart(to.bot, r.shown[k].bot))]++
			} else {
				lost++
			}
		}
	}
	fits, n, off := int(room/r.each), 0, 255
	for off > unseen && n+by[off] <= fits {
		n += by[off]
		off--
	}
	// easing to it, so that the picture doesn't change with every frame
	if off = min(off, passable); off < r.off {
		off = r.off - 1
	}
	r.off = off
	from := len(b)
	b = r.send(b, off)
	sent := lost
	for d := off + 1; d < 256; d++ {
		sent += by[d]
	}
	if sent > 200 {
		r.each += (float64(len(b)-from)/float64(sent) - r.each) * 0.2
	}
	return b
}

// target is what a cell of the screen should be, if the last frame has it.
func (r *reel) target(k int) (pair, bool) {
	if at := k - r.top*r.w; at >= 0 && at < len(r.want) {
		return r.want[at], true
	}
	return pair{}, false
}

// send adds every cell more than so far off, or not known, and clears up.
func (r *reel) send(b []byte, off int) []byte {
	const none = 1 << 24
	start, fg, bg := len(b), uint32(none), uint32(none)
	b = append(b, "\x1b7\x1b[0m"...)
	from := len(b)
	near := func(c, pen uint32, by int) bool { return pen != none && apart(c, pen) <= by }
	for y := range r.h {
		at := -1 // the cursor's column, if it's on this row
		for x := range r.w {
			k := y*r.w + x
			to, wanted := r.target(k)
			switch {
			case r.blank[k]:
				r.blank[k], r.known[k] = false, false
				if b, at = r.move(b, at, x, y); fg != none || bg != none {
					b, fg, bg = append(b, "\x1b[0m"...), none, none
				}
				b = append(b, ' ')
				at++
				continue
			case !r.open[k] || !wanted:
				continue
			}
			was := r.shown[k]
			if r.known[k] && max(apart(to.top, was.top), apart(to.bot, was.bot)) <= off {
				continue
			}
			b, at = r.move(b, at, x, y)
			// the colours in hand will do if they're close
			by := unseen
			if off < 256 {
				by = max(unseen, off/2)
			}
			if apart(to.top, to.bot) <= by { // all one colour: a space
				if !near(to.top, bg, by) || !near(to.bot, bg, by) {
					bg = middle(to.top, to.bot)
					b = append(colour(append(b, "\x1b[48;2;"...), bg), 'm')
				}
				b = append(b, ' ')
				r.shown[k] = pair{bg, bg}
			} else {
				up := 0 // how many new colours ▀ takes, less how many ▄ does
				for _, c := range [4]struct {
					near bool
					n    int
				}{{near(to.top, fg, by), -1}, {near(to.bot, bg, by), -1}, {near(to.bot, fg, by), 1}, {near(to.top, bg, by), 1}} {
					if c.near {
						up += c.n
					}
				}
				front, back, half := to.top, to.bot, "▀"
				if up > 0 {
					front, back, half = to.bot, to.top, "▄"
				}
				newF, newB := !near(front, fg, by), !near(back, bg, by)
				if newF {
					fg = front
					b = colour(append(b, "\x1b[38;2;"...), fg)
				}
				if newB {
					bg = back
					if newF {
						b = append(b, ";48;2;"...)
					} else {
						b = append(b, "\x1b[48;2;"...)
					}
					b = colour(b, bg)
				}
				if newF || newB {
					b = append(b, 'm')
				}
				b = append(b, half...)
				if r.shown[k] = (pair{fg, bg}); up > 0 {
					r.shown[k] = pair{bg, fg}
				}
			}
			r.known[k] = true
			at++
		}
	}
	if len(b) == from { // nothing to say
		return b[:start]
	}
	return append(b, "\x1b8"...)
}

// move puts the cursor at x, y, from column at of that row, or elsewhere.
func (r *reel) move(b []byte, at, x, y int) ([]byte, int) {
	switch {
	case at == x:
		return b, x
	case at >= 0:
		b = append(b, "\x1b["...)
		if x-at > 1 {
			b = strconv.AppendInt(b, int64(x-at), 10)
		}
		return append(b, 'C'), x
	}
	b = append(b, "\x1b["...)
	b = strconv.AppendInt(b, int64(y+1), 10)
	b = append(b, ';')
	b = strconv.AppendInt(b, int64(x+1), 10)
	return append(b, 'H'), x
}

func colour(b []byte, c uint32) []byte { return appendRGB(b, uint64(c)) }

// apart is how different two colours are: their farthest channel.
func apart(a, b uint32) int {
	if a == b {
		return 0
	}
	d := func(s uint) int {
		v := int(a>>s&255) - int(b>>s&255)
		return max(v, -v)
	}
	return max(d(16), d(8), d(0))
}

func middle(a, b uint32) uint32 {
	return (a>>16&255+b>>16&255)/2<<16 | (a>>8&255+b>>8&255)/2<<8 | (a&255+b&255)/2
}

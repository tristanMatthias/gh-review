package tutorial

import "image"

// Place is where a card w×h goes on a screen sw×sh, by spot, what it's
// about: beside it if there's room, else under or over it, else in the
// bottom right corner, over the end of it. It's kept off the header and
// the footer.
func Place(spot image.Rectangle, w, h, sw, sh int) image.Point {
	top, bottom := 1, sh-2 // between the header and the footer
	y := func(want int) int { return max(top, min(want, bottom-h)) }
	x := func(want int) int { return max(0, min(want, sw-w-1)) }
	switch {
	case sw-spot.Max.X >= w+3:
		return image.Pt(spot.Max.X+2, y(spot.Min.Y))
	case spot.Min.X >= w+3:
		return image.Pt(spot.Min.X-w-2, y(spot.Min.Y))
	case bottom-spot.Max.Y >= h+1:
		return image.Pt(x(spot.Max.X-w), spot.Max.Y+1)
	case spot.Min.Y-top >= h+1:
		return image.Pt(x(spot.Max.X-w), spot.Min.Y-h-1)
	}
	return image.Pt(x(sw-w-3), y(bottom-h-1))
}

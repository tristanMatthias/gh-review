package backdrop

import (
	"math"
	"runtime"
	"strconv"
	"sync"
	"unsafe"

	"github.com/lucasb-eyer/go-colorful"
)

// encode is w×h cells of px (w×2h of them), strength of the way from bg.
func encode(px []colorful.Color, w, h int, bg colorful.Color, strength float64) string {
	// each row into its own slice of bytes, no strings in between: a
	// colour change only when a cell's pair differs from the last's
	lines := make([][]byte, h)
	parallel(h, func(row int) {
		b := make([]byte, 0, w*24)
		last := uint64(1 << 63)
		for i := range w {
			top := pack(bg.BlendRgb(px[row*2*w+i], strength))
			bot := pack(bg.BlendRgb(px[(row*2+1)*w+i], strength))
			if pair := top<<32 | bot; pair != last {
				b = append(b, "\x1b[38;2;"...)
				b = appendRGB(b, top)
				b = append(b, ";48;2;"...)
				b = appendRGB(b, bot)
				b = append(b, 'm')
				last = pair
			}
			b = append(b, "▀"...)
		}
		lines[row] = append(b, "\x1b[0m"...)
	})
	n := h
	for _, l := range lines {
		n += len(l)
	}
	out := make([]byte, 0, n)
	for row, l := range lines {
		if row > 0 {
			out = append(out, '\n')
		}
		out = append(out, l...)
	}
	return unsafe.String(unsafe.SliceData(out), len(out))
}

// parallel runs f over rows 0..n-1 on every core.
func parallel(n int, f func(row int)) {
	workers := min(n, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for row := w; row < n; row += workers {
				f(row)
			}
		}()
	}
	wg.Wait()
}

// scale is c brightened (f > 1) or darkened.
func scale(c colorful.Color, f float64) colorful.Color {
	return colorful.Color{R: c.R * f, G: c.G * f, B: c.B * f}.Clamped()
}

func norm3(x, y, z float64) (float64, float64, float64) {
	l := math.Sqrt(x*x + y*y + z*z)
	if l == 0 {
		return 0, 1, 0
	}
	return x / l, y / l, z / l
}

// pack is a colour as 0xRRGGBB, each channel in steps of 2 so
// neighbours more often share one.
func pack(c colorful.Color) uint64 {
	ch := func(v float64) uint64 { return uint64(max(0, min(255, v*255+0.5))) &^ 1 }
	return ch(c.R)<<16 | ch(c.G)<<8 | ch(c.B)
}

// appendRGB is a packed colour as an SGR's "r;g;b".
func appendRGB(b []byte, c uint64) []byte {
	b = append(b, itoa[c>>16&255]...)
	b = append(b, ';')
	b = append(b, itoa[c>>8&255]...)
	b = append(b, ';')
	return append(b, itoa[c&255]...)
}

var itoa = func() (t [256]string) {
	for i := range t {
		t[i] = strconv.Itoa(i)
	}
	return
}()

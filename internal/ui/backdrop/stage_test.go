package backdrop

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"
)

// glass is as much of a terminal as a scene needs: it shows what it's sent.
type glass struct {
	t              *testing.T
	w, h, x, y     int
	fg, bg         uint32
	px             []pair
	drawn          []bool // false where there's nothing, or a plain space
	savedX, savedY int
}

const plain = 1 << 24

func newGlass(t *testing.T, w, h int) *glass {
	return &glass{t: t, w: w, h: h, fg: plain, bg: plain, px: make([]pair, w*h), drawn: make([]bool, w*h)}
}

func (g *glass) send(b []byte) {
	for len(b) > 0 {
		switch {
		case bytes.HasPrefix(b, []byte("\x1b7")):
			g.savedX, g.savedY, b = g.x, g.y, b[2:]
		case bytes.HasPrefix(b, []byte("\x1b8")):
			g.x, g.y, g.fg, g.bg, b = g.savedX, g.savedY, plain, plain, b[2:]
		case bytes.HasPrefix(b, []byte("\x1b[")):
			n := 2
			for b[n] < 0x40 {
				n++
			}
			g.csi(strings.Split(string(b[2:n]), ";"), b[n])
			b = b[n+1:]
		case b[0] == '\r':
			g.x, b = 0, b[1:]
		case b[0] == '\n':
			g.y, b = min(g.y+1, g.h-1), b[1:]
		default:
			c, n := utf8.DecodeRune(b)
			b = b[n:]
			wide := ansi.StringWidth(string(c))
			if wide == 0 {
				continue
			}
			if g.x+wide > g.w {
				g.t.Fatalf("wrote past the edge of row %d", g.y)
			}
			for i := range wide {
				g.put(g.x+i, c)
			}
			g.x += wide
		}
	}
}

// put shows c at x on the cursor's row: a half block's two colours, or
// anything else in the background colour.
func (g *glass) put(x int, c rune) {
	k := g.y*g.w + x
	switch g.drawn[k] = g.bg != plain; c {
	case '▀':
		g.px[k] = pair{g.fg, g.bg}
	case '▄':
		g.px[k] = pair{g.bg, g.fg}
	default:
		g.px[k] = pair{g.bg, g.bg}
	}
}

func (g *glass) csi(args []string, what byte) {
	n := func(i, or int) int {
		if i < len(args) {
			if v, err := strconv.Atoi(args[i]); err == nil {
				return v
			}
		}
		return or
	}
	if strings.HasPrefix(args[0], "?") {
		return // modes: none change what's shown
	}
	switch what {
	case 'H':
		g.y, g.x = n(0, 1)-1, n(1, 1)-1
	case 'A':
		g.y -= n(0, 1)
	case 'B':
		g.y += n(0, 1)
	case 'C':
		g.x += n(0, 1)
	case 'D':
		g.x -= n(0, 1)
	case 'G':
		g.x = n(0, 1) - 1
	case 'd':
		g.y = n(0, 1) - 1
	case 'K': // erased, in the background colour
		from, to := g.x, g.w
		switch n(0, 0) {
		case 1:
			from, to = 0, g.x+1
		case 2:
			from = 0
		}
		for x := from; x < to; x++ {
			g.put(x, ' ')
		}
	case 'X':
		for x := g.x; x < min(g.x+n(0, 1), g.w); x++ {
			g.put(x, ' ')
		}
	case 'J': // the screen, or all after the cursor, erased
		from := g.y*g.w + g.x
		if n(0, 0) == 2 {
			from = 0
		}
		for k := from; k < len(g.px); k++ {
			g.drawn[k], g.px[k] = g.bg != plain, pair{g.bg, g.bg}
		}
	case 'L', 'M', 'S', 'T', 'b', '@', 'P', 'r':
		g.t.Fatalf("the glass can't show %q", what)
	case 'm':
		for i := 0; i < len(args); i++ {
			c := uint32(n(i+2, 0)<<16 | n(i+3, 0)<<8 | n(i+4, 0))
			switch v := n(i, 0); {
			case v == 0:
				g.fg, g.bg = plain, plain
			case v == 38:
				g.fg, i = c, i+4
			case v == 48:
				g.bg, i = c, i+4
			case v == 39:
				g.fg = plain
			case v == 49:
				g.bg = plain
			case v >= 30 && v <= 37 || v >= 90 && v <= 97:
				g.fg = uint32(v)
			case v >= 40 && v <= 47 || v >= 100 && v <= 107:
				g.bg = uint32(v)
			}
		}
	}
}

// What's on screen is what the reel thinks is, near what was meant to be,
// for not too many bytes, with every scene moving.
func TestReel(t *testing.T) {
	const w, h, frames = 160, 60, 40
	for _, s := range Scenes {
		t.Run(s.ID, func(t *testing.T) {
			t.Parallel()
			p, px, cells := s.new(w, h*2), make([]colorful.Color, w*h*2), make([]pair, w*h)
			r, g := newReel(w, h+1), newGlass(t, w, h+1)
			r.top = 1
			for k := w; k < len(r.open); k++ {
				r.open[k] = k%w < 40 || k%w > 80 // a card in the middle
			}
			total, worst := 0, 0
			for f := range frames {
				p.paint(px, moment{t: 100 + float64(f)*0.05, hour: 11, nudge: longAgo, cheer: longAgo, hand: hand{still: longAgo}})
				for k := range cells {
					bg := colorful.Color{R: 0.06, G: 0.06, B: 0.09}
					y, x := k/w, k%w
					cells[k] = pair{uint32(pack(bg.BlendRgb(px[y*2*w+x], s.Strength))), uint32(pack(bg.BlendRgb(px[(y*2+1)*w+x], s.Strength)))}
				}
				b := r.frame(nil, cells)
				g.send(b)
				if f > 0 {
					total += len(b)
				}
				worst = max(worst, r.off)
				for k, open := range r.open {
					if open != g.drawn[k] {
						t.Fatalf("frame %d: cell %d,%d drawn: %v", f, k%w, k/w, g.drawn[k])
					}
					if !open {
						continue
					}
					if g.px[k] != r.shown[k] {
						t.Fatalf("frame %d: cell %d,%d is %x, not %x", f, k%w, k/w, g.px[k], r.shown[k])
					}
					if d := max(apart(g.px[k].top, cells[k-w].top), apart(g.px[k].bot, cells[k-w].bot)); d > max(unseen, r.off) {
						t.Fatalf("frame %d: cell %d,%d is %d off, over %d", f, k%w, k/w, d, r.off)
					}
				}
			}
			t.Logf("%d KB a frame, up to %d off", total/(frames-1)/1000, worst)
			if got := total / (frames - 1); got > room*2 {
				t.Errorf("%d bytes a frame", got)
			}
		})
	}
}

// onStage is a stage to test, with a terminal at the other end. What's
// sent is read as it comes, as a terminal would: a pipe holds only a few
// kilobytes on Windows, and a frame left unread would block the next.
type onStage struct {
	*Stage
	t    *testing.T
	g    *glass
	out  *os.File
	mu   sync.Mutex
	got  bytes.Buffer
	more chan struct{} // something's arrived
	done chan struct{} // nothing more will
}

func newOnStage(t *testing.T, w, h int) *onStage {
	in, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	s := &onStage{Stage: &Stage{out: out, kick: make(chan struct{}, 1), colors: true, pen: newCursor()}, t: t, g: newGlass(t, w, h), out: out,
		more: make(chan struct{}, 1), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		buf := make([]byte, 32<<10)
		for {
			n, err := in.Read(buf)
			s.mu.Lock()
			s.got.Write(buf[:n])
			s.mu.Unlock()
			select {
			case s.more <- struct{}{}:
			default:
			}
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = out.Close()
		<-s.done
		_ = in.Close()
	})
	return s
}

// flush shows what's been sent so far, and is how much that was.
func (s *onStage) flush() int {
	s.t.Helper()
	_, _ = s.out.WriteString("\x00")
	for ended := false; ; {
		s.mu.Lock()
		all := s.got.Bytes()
		if i := bytes.IndexByte(all, 0); i >= 0 {
			b := append([]byte(nil), all[:i]...)
			s.got.Next(i + 1)
			s.mu.Unlock()
			s.g.send(b)
			return len(b)
		}
		s.mu.Unlock()
		if ended {
			s.t.Fatal("the terminal went before the frame came")
		}
		select {
		case <-s.more:
		case <-s.done:
			ended = true // look once more at what came before it went
		}
	}
}

// app draws a w×h frame of layers, with the scene b behind them in a hole
// of holeH rows, and writes what it would have.
func (s *onStage) app(b *Backdrop, w, h, holeH int, sent string, layers ...*lipgloss.Layer) {
	s.t.Helper()
	c := lipgloss.NewCanvas(w, h).Compose(lipgloss.NewCompositor(layers...))
	s.next, s.nextW, s.nextH = b, w, holeH
	s.cut(c)
	if strings.Contains(c.Render(), holeMark) {
		s.t.Fatal("the app would show the hole itself")
	}
	_, _ = s.Write([]byte(sent))
}

func (s *onStage) count() (n int) {
	for _, d := range s.g.drawn {
		if d {
			n++
		}
	}
	return n
}

// The scene shows through the hole the app leaves, what the app draws over
// comes back when it's gone, and nothing's left behind at the end.
func TestStage(t *testing.T) {
	const w, h = 30, 8
	s := newOnStage(t, w, h)
	g, flush, count := s.g, s.flush, s.count
	b := &Backdrop{}
	app := func(sent string, layers ...*lipgloss.Layer) { s.app(b, w, h, h-2, sent, layers...) }
	cells := make([]pair, w*(h-2))
	for k := range cells {
		cells[k] = pair{uint32(k * 9000), uint32(k * 5000)}
	}
	scene := lipgloss.NewLayer(hole(w, h-2)).Y(1).Z(-1)
	card := lipgloss.NewLayer("hello").X(4).Y(3)

	app("\x1b[?1049h", scene)
	s.show(cells)
	if flush(); count() != w*(h-2) || s.film.top != 1 || s.behind == nil {
		t.Fatalf("%d cells, from row %d", count(), s.film.top)
	}
	app("\x1b[4;5H\x1b[0mhello", scene, card)
	if flush(); count() != w*(h-2)-5 {
		t.Fatalf("under a card, %d cells", count())
	}
	app("\x1b[4;5H\x1b[0m     ", scene) // it goes, and the row's put back
	if flush(); count() != w*(h-2) {
		t.Fatalf("after it, %d cells", count())
	}
	for k := range cells {
		if d := apart(g.px[k+w].top, cells[k].top); d > unseen {
			t.Fatalf("cell %d is %d off", k, d)
		}
	}
	app("\x1b[4;5H\x1b[0mhello", card) // somewhere else, with no scene
	if flush(); count() != 0 || s.behind != nil || s.film.leftover() {
		t.Fatalf("%d cells left behind", count())
	}
	app("\x1b[?1049l", scene) // out to the shell: not a byte more
	s.show(cells)
	if flush(); count() != 0 {
		t.Fatal("painted over the shell")
	}
}

// A whole scene on a stage: it comes in, changes, and goes when it's off,
// without the app having to draw.
func TestAct(t *testing.T) {
	now := time.Now()
	b := &Backdrop{want: Ocean, atW: 20, atH: 6}
	b.fade = 0
	var last []pair
	act := func(d time.Duration) bool {
		now = now.Add(d)
		return b.act(now, func(c []pair, _, _ int) { last = c })
	}
	for !act(0) { // once the terminal's colours are known
		time.Sleep(10 * time.Millisecond)
	}
	act(0)
	act(fadeFor)
	if b.fade != 1 || len(last) != 120 {
		t.Fatalf("faded in %v, %d cells", b.fade, len(last))
	}
	b.want = Off
	act(fadeFor / 2)
	if last == nil {
		t.Fatal("went at once")
	}
	if !act(fadeFor) || last != nil {
		t.Fatal("never went")
	}
}

// A frame worked out before a switch, to another scene, screen or size, never
// shows after it, and what's shown is always a whole frame: the next one
// being worked out over the last doesn't leak into what's put back.
func TestStageSwitch(t *testing.T) {
	const w, h = 30, 8
	s := newOnStage(t, w, h)
	frame := func(w, h int, tint uint32) []pair {
		cells := make([]pair, w*h)
		for k := range cells {
			cells[k] = pair{tint ^ uint32(k*9000), tint ^ uint32(k*5000)}
		}
		return cells
	}
	same := func(cells []pair, w int) {
		t.Helper()
		for k := range cells {
			if !s.g.drawn[k+w] {
				continue
			}
			if d := max(apart(s.g.px[k+w].top, cells[k].top), apart(s.g.px[k+w].bot, cells[k].bot)); d > unseen {
				t.Fatalf("cell %d,%d is %d off", k%w, k/w+1, d)
			}
		}
	}
	scene := lipgloss.NewLayer(hole(w, h-2)).Y(1).Z(-1)
	a, b := &Backdrop{}, &Backdrop{}

	s.app(a, w, h, h-2, "\x1b[?1049h", scene)
	first := frame(w, h-2, 0)
	s.put(a, first, w, h-2)
	if s.flush(); s.count() != w*(h-2) {
		t.Fatalf("%d cells", s.count())
	}

	// another scene takes its place, as a's next frame is on its way
	s.app(b, w, h, h-2, "", scene)
	s.flush()
	s.put(a, frame(w, h-2, 0xff0000), w, h-2)
	if n := s.flush(); n != 0 {
		t.Fatalf("%d bytes of the old scene after the switch", n)
	}
	same(first, w)
	second := frame(w, h-2, 0x00ff00)
	s.put(b, second, w, h-2)
	s.flush()
	same(second, w)

	// the next is worked out in the same cells as the last, while the app
	// draws over a row and the stage puts it back
	for k := range second {
		second[k] = pair{0xffffff, 0xffffff}
	}
	kept := frame(w, h-2, 0x00ff00)
	card := lipgloss.NewLayer("hello").X(4).Y(3)
	s.app(b, w, h, h-2, "\x1b[4;5H\x1b[0mhello", scene, card)
	s.app(b, w, h, h-2, "\x1b[4;5H\x1b[0m     ", scene)
	if s.flush(); s.count() != w*(h-2) {
		t.Fatalf("after the card, %d cells", s.count())
	}
	same(kept, w)

	// the screen gets smaller while a frame for the old size is on its way,
	// before and after the app has drawn at the new size
	const w2, h2 = 20, 6
	s.Resize(w2, h2)
	s.put(b, frame(w, h-2, 0x0000ff), w, h-2)
	if n := s.flush(); n != 0 {
		t.Fatalf("%d bytes for the old size, before the app drew", n)
	}
	s.app(b, w2, h2, h2-2, "\x1b[2J", lipgloss.NewLayer(hole(w2, h2-2)).Y(1).Z(-1))
	s.flush()
	s.put(b, frame(w, h-2, 0x0000ff), w, h-2)
	if n := s.flush(); n != 0 {
		t.Fatalf("%d bytes of a frame for the old size", n)
	}
	s.put(b, frame(w2, h2-2, 0), w2, h2-2)
	if n := s.flush(); n == 0 {
		t.Fatal("the new size never showed")
	}

	// the app leaves, and the scene's going: no frame of it shows after
	s.app(nil, w2, h2, 0, "", lipgloss.NewLayer("hello"))
	s.flush()
	s.put(b, frame(w2, h2-2, 0), w2, h2-2)
	if n := s.flush(); n != 0 {
		t.Fatalf("%d bytes after the scene left", n)
	}
}

// Bubble Tea's renderer writes a row with a wide character in it, an emoji
// say, afresh with every frame, erased from its first column, whether it's
// changed or not. What it erases of the scene comes back, however long the
// row has looked the same.
func TestStageWideRows(t *testing.T) {
	const w, h = 40, 8
	s := newOnStage(t, w, h)
	b := &Backdrop{}
	cells := make([]pair, w*(h-2))
	for k := range cells {
		cells[k] = pair{uint32(k * 9000), uint32(k * 5000)}
	}
	var out bytes.Buffer
	scr, screen := uv.NewTerminalRenderer(&out, nil), uv.NewScreenBuffer(w, h)
	scr.SetFullscreen(true)
	scr.SetRelativeCursor(false)
	frame := func(clock string) {
		t.Helper()
		layers := []*lipgloss.Layer{
			lipgloss.NewLayer(hole(w, h-2)).Y(1).Z(-1),
			lipgloss.NewLayer(lipgloss.NewStyle().Background(lipgloss.Color("#223344")).Render(" 👀 REVIEW ")).X(4).Y(3),
			lipgloss.NewLayer(clock).X(30).Y(5),
		}
		c := lipgloss.NewCanvas(w, h).Compose(lipgloss.NewCompositor(layers...))
		s.next, s.nextW, s.nextH = b, w, h-2
		s.cut(c)
		screen.Clear()
		uv.NewStyledString(c.Render()).Draw(screen, screen.Bounds())
		scr.Render(screen.RenderBuffer)
		out.Reset()
		if err := scr.Flush(); err != nil {
			t.Fatal(err)
		}
		_, _ = s.Write(out.Bytes())
		s.flush()
	}
	all := func(when string) {
		t.Helper()
		for k, open := range s.film.open {
			if !open {
				continue
			}
			if !s.g.drawn[k] {
				t.Fatalf("%s: the scene's gone from %d,%d", when, k%w, k/w)
			}
			if d := max(apart(s.g.px[k].top, cells[k-w].top), apart(s.g.px[k].bot, cells[k-w].bot)); d > unseen {
				t.Fatalf("%s: cell %d,%d is %d off", when, k%w, k/w, d)
			}
		}
	}

	s.app(b, w, h, h-2, "\x1b[?1049h\x1b[H\x1b[2J", lipgloss.NewLayer(hole(w, h-2)).Y(1).Z(-1))
	frame("1m")
	s.show(cells)
	s.flush()
	all("at first")
	// a while later, the clock moves on, and only the clock's row changes
	time.Sleep(300 * time.Millisecond)
	frame("2m")
	all("once the clock's moved on")
}

// The rows the app writes on, or erases, are where the scene may be gone:
// the cursor follows it there, through every way there is of moving it.
func TestCursor(t *testing.T) {
	for _, c := range []struct {
		sent string
		rows []int // or nil, for the whole screen
	}{
		{"\x1b[3;1Hhi", []int{2}},
		{"\x1b[H\x1b[2B\x1b[K", []int{2}},
		{"\x1b[2;5H\r\n\x1b[3X", []int{2}},
		{"\x1b[4;1H\x1b[2A\x1b[3Ga\x1bMb", []int{1, 0}},
		{"\x1b[2d\x1b[1P\x1b7\x1b[4;1H\x1b8x", []int{1}},
		{"\x1b[?7l\x1b[1;9Habc\x1b[?7h", []int{0}},
		{"\x1b[1;9Habc", []int{0, 1}}, // wraps
		{"\x1b[1;1H👀👀👀👀👀", []int{0}},  // as wide as the row
		{"\x1b[1;1H👀👀👀👀👀👀", []int{0, 1}},
		{"\x1b]8;;hole:1\x07\x1b[2;1H\x1b]8;;\x07", []int{}},
		{"\x1b[?2026h\x1b[?25l\x1b[3 q\x1b[38;2;1;2;3m", []int{}},
		{"\x1b[2J", nil},
		{"\x1b[2;4r", nil},
		{"\x1b[S", nil},
		{"\x1b[4;1H\n", nil}, // scrolls
		{"\x1b[H\x1bM", nil},
	} {
		pen := newCursor()
		pen.size(10, 4)
		pen.written(func(int) {}, func() {})
		pen.read.Parse([]byte(c.sent))
		var rows []int
		all := false
		pen.written(func(y int) { rows = append(rows, y) }, func() { all = true })
		if all != (c.rows == nil) || !all && !sameRows(rows, c.rows) {
			t.Errorf("%q: rows %v, all %v; want %v", c.sent, rows, all, c.rows)
		}
	}
}

func sameRows(a, b []int) bool {
	seen := map[int]bool{}
	for _, y := range a {
		seen[y] = true
	}
	for _, y := range b {
		if !seen[y] {
			return false
		}
	}
	return len(seen) == len(b)
}

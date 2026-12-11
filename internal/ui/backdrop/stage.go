package backdrop

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Stage is the terminal, shared by the app and the scene behind it.
//
// Drawn like the rest of the app, a scene costs far more than it takes to
// paint: the whole screen is styled, measured, parsed, compared and written
// out again for every frame. So the app leaves a hole where the scene shows,
// and only draws when there's something new to say. The stage paints in the
// hole, in its own time, and only sends what has visibly changed.
//
// It's the program's output: what the app writes goes through it, so the two
// never write at once, and it knows what to put back after the app has drawn.
type Stage struct {
	// Wake has the app draw again: what's showing is no longer what it was.
	Wake func()

	out  *os.File
	kick chan struct{}

	mu     sync.Mutex
	colors bool // the terminal shows any colour
	alt    bool // the app has the screen
	behind *Backdrop
	next   *Backdrop // what asked to be behind the app's next frame
	ui     *lipgloss.Canvas
	last   []time.Time // when the app last changed each row
	film   reel
	held   []pair // the last frame, as the film has it
	buf    []byte

	// the size of the hole each asked for: a frame of another size is from
	// before the screen changed, and isn't shown
	behindW, behindH, nextW, nextH int
	// the terminal's size, once it's known: until the app has drawn at a new
	// one, a frame would wrap, or scroll the screen
	termW, termH int
}

// ChangedMsg is for the app to draw again.
type ChangedMsg struct{}

// stage is where scenes show, if the program has one.
var stage *Stage

// NewStage puts scenes on a terminal. It's for the program to write to.
func NewStage(out *os.File) *Stage {
	stage = &Stage{out: out, kick: make(chan struct{}, 1)}
	go stage.run()
	return stage
}

// The stage is a terminal, as far as Bubble Tea's concerned.

func (s *Stage) Fd() uintptr                { return s.out.Fd() }
func (s *Stage) Read(p []byte) (int, error) { return s.out.Read(p) }
func (s *Stage) Close() error               { return s.out.Close() }

// Write sends what the app has drawn, and puts back any of the scene that
// went with it, in one go so neither is seen without the other.
func (s *Stage) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i, j := bytes.LastIndex(p, []byte("\x1b[?1049h")), bytes.LastIndex(p, []byte("\x1b[?1049l")); i != j {
		s.alt = i > j
		s.film.forget()
		s.wakeUp()
	}
	if !s.ready() {
		return s.out.Write(p)
	}
	if clears(p) {
		s.film.forget()
	}
	// a row the app has just changed may have been written over, from its
	// first change to its last or to its end
	now := time.Now()
	for y, at := range s.last {
		if now.Sub(at) < 250*time.Millisecond {
			s.film.forgetRow(y)
		}
	}
	body, sync := bytes.CutSuffix(p, []byte(syncEnd))
	s.buf = append(s.buf[:0], body...)
	s.buf = s.film.repair(s.buf)
	if sync {
		s.buf = append(s.buf, syncEnd...)
	}
	if _, err := s.out.Write(s.buf); err != nil {
		return 0, err
	}
	return len(p), nil
}

const (
	syncStart = "\x1b[?2026h"
	syncEnd   = "\x1b[?2026l"
)

// clears is whether what's written moves or erases more than the rows it
// says: scrolls, inserted and deleted lines, and clearing the screen.
func clears(p []byte) bool {
	for {
		i := bytes.Index(p, []byte("\x1b["))
		if i < 0 {
			return false
		}
		p = p[i+2:]
		for len(p) > 0 && p[0] < 0x40 {
			p = p[1:]
		}
		if len(p) > 0 && strings.IndexByte("JLMSTr", p[0]) >= 0 {
			return true
		}
	}
}

// Colors says whether the terminal shows any colour. Without, scenes are
// drawn with the rest of the app, which makes do with what there is.
func (s *Stage) Colors(all bool) {
	s.mu.Lock()
	s.colors = all
	s.mu.Unlock()
	s.wakeUp()
}

// Resize says the terminal's size has changed. Nothing's painted until the app
// has drawn at the new size.
func (s *Stage) Resize(w, h int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.termW, s.termH = w, h
}

// takes puts a scene behind the app's next frame, in a hole of w×h cells, if
// it can.
func (s *Stage) takes(b *Backdrop, w, h int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.colors {
		s.next, s.nextW, s.nextH = b, w, h
	}
	return s.colors
}

func (s *Stage) ready() bool { return s.colors && s.alt }

func (s *Stage) wakeUp() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// holeMark is a link no one can follow, which marks a cell the scene shows
// through, with its row of the scene.
const holeMark = "hole:"

// hole is what the app draws where the scene goes.
func hole(w, h int) string {
	var b strings.Builder
	gap := strings.Repeat(" ", w)
	for y := range h {
		if y > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("\x1b]8;;" + holeMark + strconv.Itoa(y) + "\x07" + gap + "\x1b]8;;\x07")
	}
	return b.String()
}

// Cut finds the holes in what the app's about to show, and leaves them blank
// for the scene. The app calls it with each frame.
func Cut(c *lipgloss.Canvas) {
	if stage != nil {
		stage.cut(c)
	}
}

func (s *Stage) cut(c *lipgloss.Canvas) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, h := c.Width(), c.Height()
	if s.film.w != w || s.film.h != h {
		s.film = newReel(w, h)
		s.ui, s.last = nil, make([]time.Time, h)
	}
	now, found := time.Now(), false
	for y := range h {
		changed := s.ui == nil
		for x := range w {
			cell := c.CellAt(x, y)
			open := cell != nil && strings.HasPrefix(cell.Link.URL, holeMark)
			if open {
				if !found {
					row, _ := strconv.Atoi(cell.Link.URL[len(holeMark):])
					s.film.top, found = y-row, true
				}
				cell = &uv.EmptyCell
				c.SetCell(x, y, cell)
			}
			k := y*w + x
			if was := s.film.open[k]; was != open {
				s.film.open[k], changed = open, true
				// the app thinks what was here is blank: if it still is,
				// it won't say so
				s.film.blank[k] = was && blank(cell)
				s.film.known[k] = false
			} else if s.film.blank[k] && !blank(cell) {
				s.film.blank[k] = false
			}
			if !changed && !same(s.ui.CellAt(x, y), cell) {
				changed = true
			}
		}
		if changed {
			s.last[y] = now
		}
	}
	s.ui = c
	s.behind, s.behindW, s.behindH = s.next, s.nextW, s.nextH
	if !found || s.behindW != w { // a frame's as wide as the screen
		s.behind = nil
	}
	s.next = nil
	s.wakeUp()
}

func blank(c *uv.Cell) bool { return c == nil || c.Equal(&uv.EmptyCell) }
func same(a, b *uv.Cell) bool {
	if a == nil || b == nil {
		return blank(a) && blank(b)
	}
	return a.Equal(b)
}

// How often a frame is shown: even gaps look smoother than short ones.
const (
	fastest = 50 * time.Millisecond
	slowest = 125 * time.Millisecond
)

// run shows a frame at a time, for as long as there's a scene to.
func (s *Stage) run() {
	gap, due := fastest, time.Now()
	var took time.Duration // a frame, lately
	for {
		s.mu.Lock()
		b, on, wake := s.behind, s.ready(), s.Wake
		leftover := on && s.film.leftover()
		s.mu.Unlock()
		if !on || b == nil {
			if leftover && s.show(nil) { // nothing's behind the app now, so clear up
				continue
			}
			<-s.kick
			due = time.Now()
			continue
		}
		if wait := time.Until(due); wait > 0 {
			time.Sleep(wait)
		} else if wait < -gap {
			due = time.Now() // too far behind to catch up
		}
		start := time.Now()
		if changed := b.act(due, func(cells []pair, w, h int) { s.put(b, cells, w, h) }); changed && wake != nil {
			go wake()
		}
		// leave most of the time to everything else, and don't change pace
		// for one slow frame
		took += (time.Since(start) - took) / 12
		switch {
		case took > gap/2 && gap < slowest:
			gap += 5 * time.Millisecond
		case took < gap/4 && gap > fastest:
			gap -= 5 * time.Millisecond
		}
		due = due.Add(gap)
	}
}

// put shows a frame of b's, w×h cells, if b is still what's behind the app
// and the hole is still that size. A frame takes a while to work out, and
// the app may have moved on to another scene, or screen, or size, meanwhile:
// what was worked out for before is never shown after.
func (s *Stage) put(b *Backdrop, cells []pair, w, h int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.behind == b && (cells == nil || w == s.behindW && h == s.behindH && len(cells) == w*h) {
		s.send(cells)
	}
}

// show sends a frame, w cells wide, if there is one. It's sent whole, in one
// write, and the stage keeps its own copy, so what's put back later is the
// same frame, whatever happens to cells after. It's whether it could be.
func (s *Stage) show(cells []pair) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.send(cells)
}

func (s *Stage) send(cells []pair) bool {
	if !s.ready() || s.termW != 0 && (s.film.w != s.termW || s.film.h != s.termH) {
		return false
	}
	s.held = append(s.held[:0], cells...)
	s.buf = append(s.buf[:0], syncStart...)
	n := len(s.buf)
	s.buf = s.film.frame(s.buf, s.held)
	if len(s.buf) > n {
		_, _ = s.out.Write(append(s.buf, syncEnd...))
	}
	return true
}

// act works out the frame for a time and shows it. It's whether the app
// should draw again, as the scene has changed, or gone.
func (b *Backdrop) act(now time.Time, show func(cells []pair, w, h int)) (changed bool) {
	b.mu.Lock()
	if b.busy { // still on a frame from before it had a stage
		b.mu.Unlock()
		return false
	}
	// while the lock's let go, a frame drawn the other way waits for this one
	b.busy = true
	defer func() {
		b.mu.Lock()
		b.busy = false
		b.mu.Unlock()
	}()
	was, w, h := b.scene.ID, b.atW, b.atH
	shown, on := b.step(now, b.want)
	if on && (b.painter == nil || b.w != w || b.h != h) {
		fresh := b.painter == nil
		b.w, b.h = w, h
		s := b.scene
		b.mu.Unlock()
		p := s.new(w, h*2) // may take a while
		b.mu.Lock()
		if b.scene.ID != s.ID { // it changed meanwhile: start again
			b.mu.Unlock()
			return true
		}
		if b.painter = p; fresh {
			b.fade, b.seen, shown = 0, time.Time{}, 0
		}
	}
	changed = b.scene.ID != was
	if !on {
		b.mu.Unlock()
		show(nil, w, h)
		return changed
	}
	p, m, strength := b.painter, b.now(now), b.strength(shown)
	b.mu.Unlock()
	b.paint(p, m, w, h)
	bg, _, _ := ui.TerminalColors()
	if len(b.cells) != w*h {
		b.cells = make([]pair, w*h)
	}
	parallel(h, func(row int) {
		for i := range w {
			b.cells[row*w+i] = pair{
				uint32(pack(bg.BlendRgb(b.px[row*2*w+i], strength))),
				uint32(pack(bg.BlendRgb(b.px[(row*2+1)*w+i], strength))),
			}
		}
	})
	show(b.cells, w, h)
	return changed
}

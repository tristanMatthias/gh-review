// Package backdrop is the moving pictures behind a screen: a sea, sunlight
// through leaves. Each is a Scene in the Scenes table, drawn by a painter
// in a file of its own; fading, timing, mixing with the terminal's
// background and turning pixels into text are shared.
//
// To add one, write a painter and add a row to Scenes: it's then in the
// picker, remembered, and documented.
package backdrop

import (
	"sync"
	"time"

	"github.com/lucasb-eyer/go-colorful"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Scene is one of the pictures.
type Scene struct {
	ID       string // what's saved in settings: never change one
	Name     string
	Icon     string
	About    string                   // a few words, for the picker
	Strength float64                  // how far from the background towards the picture, 0–1
	new      func(pw, ph int) painter // a painter for a screen of pw×ph pixels
}

// painter works out a scene's pixels, in rows from the top, at t seconds
// into the day. It's made anew when the screen's size changes, so what
// only depends on that is worked out once. Only one paint runs at a time.
type painter interface {
	paint(px []colorful.Color, t float64, hour int)
}

// The scenes' IDs.
const (
	Off    = ""
	Ocean  = "ocean"
	Canopy = "canopy"
)

// Scenes is every scene, as listed in the picker.
var Scenes = []Scene{
	{ID: Ocean, Name: "Ocean", Icon: "🌊", About: "a sea that follows the time of day", Strength: 0.3, new: newOcean},
	{ID: Canopy, Name: "Canopy", Icon: "🌿", About: "summer sun through leaves in a breeze", Strength: 0.6, new: newCanopy},
}

// Find is the scene called id, if there is one.
func Find(id string) (Scene, bool) {
	for _, s := range Scenes {
		if s.ID == id {
			return s, true
		}
	}
	return Scene{}, false
}

// Backdrop shows a scene behind a screen. Set Show and draw View: it fades
// in, out, and from one scene to the next.
//
// A cell is two pixels (▀: its top in the foreground colour, its bottom in
// the background). Frames are worked out in the background, one at a time.
type Backdrop struct {
	Show     string  // the scene's ID, or Off
	Strength float64 // instead of the scene's own, if set

	scene Scene     // showing now: Show, once the last has faded out
	fade  float64   // 0–1, how far it's faded in
	seen  time.Time // when the fade last moved

	mu      sync.Mutex
	w, h    int
	frame   string
	busy    bool // a frame is being worked out
	painter painter
}

const fadeFor = 600 * time.Millisecond

// Still skips the fade, for screenshots: the scene is there at once.
var Still bool

// View is the latest frame, w×h cells, at once: the next is worked out in
// the background, on every core, and shows on the redraw after it's done.
// Drawing it keeps the app animating. It's "" when there's nothing to show.
func (b *Backdrop) View(w, h int) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := ui.Now()
	// ease the fade towards on or off, over fadeFor; the first step of
	// a fade is from now, not from whenever the last one ended
	step := 0.0
	if !b.seen.IsZero() {
		step = max(0, float64(now.Sub(b.seen))/float64(fadeFor))
	}
	b.seen = now
	want, on := Find(b.Show)
	if Still {
		step = 1
		if b.scene.ID != want.ID {
			b.fade = 0
		}
	}
	settled := ui.Settled() || Still // not until the terminal's colours are known
	if b.scene.ID != want.ID && b.fade > 0 {
		b.fade = max(0, b.fade-step) // the last one goes first
		on = false
	} else if on && settled {
		if b.scene.ID != want.ID {
			b.scene, b.painter, b.frame = want, nil, ""
		}
		b.fade = min(1, b.fade+step)
	}
	if b.fade == 0 && (!on || !settled) {
		b.scene, b.painter, b.frame, b.seen = Scene{}, nil, "", time.Time{} // gone: nothing to work out
		if b.Show != Off {
			ui.KeepAnimating() // the next is on its way
		}
		return ""
	}
	if w <= 0 || h <= 0 {
		return ""
	}
	ui.KeepAnimating()
	// fading in eases out: quick, then settling; fading out eases in:
	// lingering, then gone
	shown := 1 - (1-b.fade)*(1-b.fade)*(1-b.fade)
	if !on {
		p := 1 - b.fade
		shown = 1 - p*p*p
	}
	if b.painter == nil || b.w != w || b.h != h {
		b.w, b.h, b.frame = w, h, ""
		b.painter = b.scene.new(w, h*2)
	}
	if b.busy {
		return b.frame
	}
	strength := b.Strength
	if strength == 0 {
		strength = b.scene.Strength
	}
	strength *= shown
	p := b.painter
	t, hour := float64(now.UnixMilli()%(24*3_600_000))/1000, now.Hour()
	work := func() string {
		px := make([]colorful.Color, w*h*2)
		p.paint(px, t, hour)
		bg, _, _ := ui.TerminalColors()
		return encode(px, w, h, bg, strength)
	}
	if b.frame == "" || Still { // nothing to show yet: wait for it
		b.frame = work()
		return b.frame
	}
	b.busy = true
	go func() {
		f := work()
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.painter == p {
			b.frame = f
		}
		b.busy = false
	}()
	return b.frame
}

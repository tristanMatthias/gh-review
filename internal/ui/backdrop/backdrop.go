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

// painter works out a scene's pixels, in rows from the top. It's made anew when the screen's size changes, so what
// only depends on that is worked out once. Only one paint runs at a time.
type painter interface {
	paint(px []colorful.Color, m moment)
}

// moment is when a frame is of.
type moment struct {
	t    float64 // seconds into the day
	hour float64 // of the day, with its fraction
	// seconds since the last Nudge and Cheer, or long ago if never
	nudge, cheer float64
}

// longAgo is a moment's nudge or cheer when there's been none.
const longAgo = 1e6

// The scenes' IDs.
const (
	Off      = ""
	Auto     = "auto"
	Ocean    = "ocean"
	Canopy   = "canopy"
	Rain     = "rain"
	Aurora   = "aurora"
	Reef     = "reef"
	Clouds   = "clouds"
	Campfire = "campfire"
)

// Scenes is every scene, as listed in the picker.
var Scenes = []Scene{
	{ID: Ocean, Name: "Ocean", Icon: "🌊", About: "a sea that follows the time of day", Strength: 0.3, new: newOcean},
	{ID: Canopy, Name: "Canopy", Icon: "🌿", About: "summer sun through leaves in a breeze", Strength: 0.6, new: newCanopy},
	{ID: Rain, Name: "Rain", Icon: "☔", About: "a city at night through a wet window", Strength: 0.65, new: newRain},
	{ID: Aurora, Name: "Aurora", Icon: "🌌", About: "northern lights over a still lake", Strength: 0.65, new: newAurora},
	{ID: Reef, Name: "Reef", Icon: "🐠", About: "sunlight and fish on a coral reef", Strength: 0.6, new: newReef},
	{ID: Clouds, Name: "Clouds", Icon: "⛅", About: "above the weather, at your time of day", Strength: 0.6, new: newClouds},
	{ID: Campfire, Name: "Campfire", Icon: "🔥", About: "a fire in the woods, under the stars", Strength: 0.65, new: newCampfire},
}

// today is what Auto shows from each hour on.
var today = []struct {
	from int
	id   string
}{{0, Aurora}, {5, Clouds}, {8, Canopy}, {12, Reef}, {15, Ocean}, {17, Clouds}, {20, Campfire}, {22, Rain}}

// At is the scene to show at an hour for id: id itself, unless it's Auto.
func At(id string, hour int) string {
	if id != Auto {
		return id
	}
	for _, s := range today {
		if hour >= s.from {
			id = s.id
		}
	}
	return id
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
	Show     string  // the scene's ID, Auto, or Off
	Strength float64 // instead of the scene's own, if set

	scene Scene     // showing now: Show, once the last has faded out
	fade  float64   // 0–1, how far it's faded in
	seen  time.Time // when the fade last moved

	nudged, cheered time.Time

	mu      sync.Mutex
	w, h    int
	frame   string
	busy    bool // a frame is being worked out
	painter painter
	px      []colorful.Color // the frame being worked out
}

// Nudge is something small done: a gust, a wave, a burst of sparks.
func (b *Backdrop) Nudge() { b.nudged = ui.Now() }

// Cheer is good news: a shooting star, fireworks, the sun coming out.
func (b *Backdrop) Cheer() { b.cheered = ui.Now() }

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
	want, on := Find(At(b.Show, now.Hour()))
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
	if b.painter == nil && !Still {
		// its first time may have much to work out: the fade waits for it
		b.fade = 0
		if !b.busy {
			b.busy = true
			go b.start(b.scene, w, h)
		}
		return ""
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
	since := func(at time.Time) float64 {
		if at.IsZero() {
			return longAgo
		}
		return now.Sub(at).Seconds()
	}
	m := moment{
		t:     float64(now.UnixMilli()%(24*3_600_000)) / 1000,
		hour:  float64(now.Hour()) + float64(now.Minute())/60,
		nudge: since(b.nudged), cheer: since(b.cheered),
	}
	work := func() string {
		if len(b.px) != w*h*2 { // only one frame's worked out at a time
			b.px = make([]colorful.Color, w*h*2)
		}
		p.paint(b.px, m)
		bg, _, _ := ui.TerminalColors()
		return encode(b.px, w, h, bg, strength)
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

// start makes the painter for a scene, for a screen of w×h cells.
func (b *Backdrop) start(s Scene, w, h int) {
	p := s.new(w, h*2)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.scene.ID == s.ID { // still wanted
		b.painter, b.w, b.h, b.frame = p, w, h, ""
	}
	b.busy = false
}

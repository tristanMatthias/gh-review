// Package backdrop is the moving pictures behind a screen: a sea, sunlight
// through leaves, dunes going by. Each is a Scene in the Scenes table, drawn by a painter
// in a file of its own; fading, timing, mixing with the terminal's
// background and turning pixels into text are shared.
//
// They share their light and film (optics.go), randomness (noise.go), the
// sky at each hour (sky.go), soft-edged drawing (brush.go) and birds
// (wings.go).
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
	Hover    bool                     // it follows the mouse: see Point
	new      func(pw, ph int) painter // a painter for a screen of pw×ph pixels
}

// painter works out a scene's pixels, in rows from the top. It's made anew when the screen's size changes, so what
// only depends on that is worked out once. Only one paint runs at a time.
type painter interface {
	paint(px []colorful.Color, m moment)
}

// moment is when a frame is of.
type moment struct {
	t    float64 // seconds into the day, in UTC
	hour float64 // of the day, with its fraction, where you are
	year float64 // how far through the year it is, 0–1
	// seconds since the last Nudge and Cheer, or long ago if never
	nudge, cheer float64
	hand         hand
}

// hand is where the mouse is, in heights of the screen from the top left,
// and how long it's been still: longAgo if it's never been there.
type hand struct{ x, y, still float64 }

// here is how much the mouse is there, 0–1: it's forgotten when it stops,
// as a terminal doesn't say when it has left.
func (h hand) here() float64 { return 1 - smooth(6, 10, h.still) }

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
	Meadow   = "meadow"
	Dunes    = "dunes"
	Jungle   = "jungle"
	Globe    = "globe"
	Terraces = "terraces"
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
	{ID: Meadow, Name: "Meadow", Icon: "🌾", About: "long grass; at dusk, fireflies that follow your mouse", Strength: 0.65, Hover: true, new: newMeadow},
	{ID: Dunes, Name: "Dunes", Icon: "🐪", About: "flying low over the Sahara, at your time of day", Strength: 0.6, new: newDunes},
	{ID: Jungle, Name: "Jungle", Icon: "🦜", About: "drifting through the flooded Amazon, at your time of day", Strength: 0.65, new: newJungle},
	{ID: Terraces, Name: "Sa Pa", Icon: "🍚", About: "up a valley of rice terraces, at your time of day", Strength: 0.6, new: newTerraces},
	{ID: Globe, Name: "Globe", Icon: "🌍", About: "the Earth right now, with its real sun, clouds and storms", Strength: 0.7, Hover: true, new: newGlobe},
}

// today is what Auto shows from each hour on.
var today = []struct {
	from int
	id   string
}{{0, Aurora}, {5, Clouds}, {7, Jungle}, {9, Terraces}, {10, Canopy}, {11, Reef}, {12, Globe}, {13, Ocean}, {15, Dunes}, {18, Meadow}, {21, Campfire}, {23, Rain}}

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
	mouseX, mouseY  int
	moved           time.Time // when the mouse last did

	mu      sync.Mutex
	w, h    int
	frame   string
	busy    bool // a frame is being worked out
	painter painter
	px      []colorful.Color // the frame being worked out

	// on a stage
	want         string  // Show, as the app last drew it
	power        float64 // and Strength
	atW, atH     int     // and its size
	hole         string
	holeW, holeH int
	cells        []pair
}

// Nudge is something small done: a gust, a wave, a burst of sparks.
func (b *Backdrop) Nudge() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nudged = ui.Now()
}

// Cheer is good news: a shooting star, fireworks, the sun coming out.
func (b *Backdrop) Cheer() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cheered = ui.Now()
}

// Point says the mouse is over a cell of the screen. Scenes that follow it
// see where it is on their next frame, so it costs nothing to call often.
func (b *Backdrop) Point(x, y int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.mouseX, b.mouseY, b.moved = x, y, ui.Now()
}

// Hovers is whether what's showing follows the mouse.
func (b *Backdrop) Hovers() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.scene.Hover
}

const fadeFor = 600 * time.Millisecond

// Still skips the fade, for screenshots: the scene is there at once.
var Still bool

// View is the scene, w×h cells, or "" when there's nothing to show.
//
// With a Stage that's a hole, and the stage shows the scene through it.
// Without, it's the latest frame, at once: the next is worked out in the
// background, and shows on the redraw after it's done. Drawing that keeps the
// app animating.
func (b *Backdrop) View(w, h int) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.power = b.Strength // the stage reads it while the app may be setting it
	if stage != nil && !Still && stage.takes(b, w, h) {
		b.want, b.atW, b.atH = b.Show, w, h
		if w <= 0 || h <= 0 || b.Show == Off && b.scene.ID == Off {
			return ""
		}
		if b.holeW != w || b.holeH != h {
			b.hole, b.holeW, b.holeH = hole(w, h), w, h
		}
		return b.hole
	}
	now := ui.Now()
	shown, on := b.step(now, b.Show)
	if !on {
		if b.Show != Off {
			ui.KeepAnimating() // the next is on its way
		}
		return ""
	}
	if w <= 0 || h <= 0 {
		return ""
	}
	ui.KeepAnimating()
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
	p, m, strength := b.painter, b.now(now), b.strength(shown)
	work := func() string {
		b.paint(p, m, w, h)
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

// step moves the fade on to now, towards showing a scene, and is how much of
// it shows, if any does.
func (b *Backdrop) step(now time.Time, show string) (shown float64, on bool) {
	// ease the fade towards on or off, over fadeFor; the first step of
	// a fade is from now, not from whenever the last one ended
	step := 0.0
	if !b.seen.IsZero() {
		step = max(0, float64(now.Sub(b.seen))/float64(fadeFor))
	}
	b.seen = now
	want, on := Find(At(show, now.Hour()))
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
		return 0, false
	}
	if !on { // fading out eases in: lingering, then gone
		p := 1 - b.fade
		return 1 - p*p*p, true
	}
	// fading in eases out: quick, then settling
	return 1 - (1-b.fade)*(1-b.fade)*(1-b.fade), true
}

// strength is how strongly to show the scene, so far faded in.
func (b *Backdrop) strength(shown float64) float64 {
	if b.power != 0 {
		return b.power * shown
	}
	return b.scene.Strength * shown
}

// now is what a scene is told of a time.
func (b *Backdrop) now(now time.Time) moment {
	since := func(at time.Time) float64 {
		if at.IsZero() {
			return longAgo
		}
		return now.Sub(at).Seconds()
	}
	return moment{
		t:     float64(now.UnixMilli()%(24*3_600_000)) / 1000,
		hour:  float64(now.Hour()) + float64(now.Minute())/60,
		year:  float64(now.UTC().YearDay()) / 365.25,
		nudge: since(b.nudged), cheer: since(b.cheered),
		hand: hand{(float64(b.mouseX) + 0.5) / float64(b.h*2), (float64(b.mouseY) + 0.5) / float64(b.h), since(b.moved)},
	}
}

// paint works out a frame. Only one is at a time.
func (b *Backdrop) paint(p painter, m moment, w, h int) {
	if len(b.px) != w*h*2 {
		b.px = make([]colorful.Color, w*h*2)
	}
	p.paint(b.px, m)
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

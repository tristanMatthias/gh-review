package backdrop

import (
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/lucasb-eyer/go-colorful"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// clocked is a backdrop and a way to draw it after some time has passed.
func clocked(t *testing.T, show string) (*Backdrop, func(time.Duration) string) {
	at := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	was := ui.Now
	t.Cleanup(func() { ui.Now = was })
	ui.Now = func() time.Time { return at }
	ui.SetBackground(color.Black)
	b := &Backdrop{Show: show}
	return b, func(d time.Duration) string {
		at = at.Add(d)
		v := b.View(40, 10)
		for range 1000 { // a scene's painter is made in the background
			b.mu.Lock()
			made := b.scene.ID == Off || b.painter != nil
			b.mu.Unlock()
			if made {
				break
			}
			time.Sleep(5 * time.Millisecond)
			b.View(40, 10) // the last scene may have been busy
		}
		return v
	}
}

// TestFades: shown, it fades in over fadeFor, from nothing, even after a
// long time off; off, it fades out, then draws nothing.
func TestFades(t *testing.T) {
	b, step := clocked(t, Ocean)
	step(0)
	if b.fade != 0 {
		t.Fatalf("starts at %v, want 0", b.fade)
	}
	step(fadeFor / 2)
	if b.fade <= 0 || b.fade >= 1 {
		t.Fatalf("halfway in: %v", b.fade)
	}
	step(fadeFor)
	b.Show = Off
	step(0)
	step(fadeFor / 2)
	if b.fade <= 0 || b.fade >= 1 {
		t.Fatalf("halfway out: %v", b.fade)
	}
	if v := step(fadeFor); v != "" || b.fade != 0 {
		t.Fatalf("gone: %v, %q", b.fade, v[:min(10, len(v))])
	}
	b.Show = Ocean
	step(time.Hour) // a long time off
	if step(fadeFor / 4); b.fade > 0.3 {
		t.Fatalf("jumped back in: %v", b.fade)
	}
}

// TestSwitches: from one scene to another, the first fades out before the
// second fades in.
func TestSwitches(t *testing.T) {
	b, step := clocked(t, Ocean)
	step(0)
	step(fadeFor)
	b.Show = Canopy
	if step(fadeFor / 2); b.scene.ID != Ocean || b.fade >= 1 {
		t.Fatalf("halfway out: %s at %v", b.scene.ID, b.fade)
	}
	step(fadeFor)
	step(0)
	if step(fadeFor / 2); b.scene.ID != Canopy || b.fade <= 0 || b.fade >= 1 {
		t.Fatalf("halfway in: %s at %v", b.scene.ID, b.fade)
	}
}

// TestUnknown: a scene this version doesn't have draws nothing.
func TestUnknown(t *testing.T) {
	_, step := clocked(t, "lava lamp")
	if step(0); step(fadeFor) != "" {
		t.Fatal("drew something")
	}
}

// TestAuto: Auto has a scene for every hour, and shows each at some time.
func TestAuto(t *testing.T) {
	shown := map[string]bool{}
	for hour := range 24 {
		id := At(Auto, hour)
		if _, ok := Find(id); !ok {
			t.Errorf("%d:00 shows %q", hour, id)
		}
		shown[id] = true
	}
	for _, s := range Scenes {
		if !shown[s.ID] {
			t.Errorf("never shows %s", s.ID)
		}
		if At(s.ID, 3) != s.ID {
			t.Errorf("%s isn't itself", s.ID)
		}
	}
}

// TestScenes: every scene fills screens of any size with real colours, and
// moves.
func TestScenes(t *testing.T) {
	ids := map[string]bool{Off: true}
	for _, s := range Scenes {
		if ids[s.ID] || s.Name == "" || s.Icon == "" || s.About == "" {
			t.Errorf("%q: needs an ID of its own, a name, an icon and a description", s.ID)
		}
		ids[s.ID] = true
		for _, size := range [][2]int{{1, 1}, {3, 2}, {8, 24}, {120, 2}, {48, 12}} {
			w, h := size[0], size[1]
			p := s.new(w, h*2)
			a, b := make([]colorful.Color, w*h*2), make([]colorful.Color, w*h*2)
			p.paint(a, moment{t: 1000, hour: 12, nudge: longAgo, cheer: longAgo, hand: hand{0.5, 0.5, 0}})
			for hour := 0.5; hour < 24 && w == 48; hour += 4.7 { // each time of day, and both kinds of news
				p.paint(b, moment{t: 1000 + hour, hour: hour, nudge: hour / 10, cheer: hour / 5, hand: hand{0.5, 0.5, 0}})
				for i := range b {
					if !b[i].IsValid() {
						t.Fatalf("%s at %v: pixel %d is %v", s.ID, hour, i, b[i])
					}
				}
			}
			p.paint(b, moment{t: 1001, hour: 12, nudge: 0.5, cheer: 0.5, hand: hand{0.5, 0.5, 0}})
			moved := false
			for i := range a {
				if !a[i].IsValid() {
					t.Fatalf("%s %dx%d: pixel %d is %v", s.ID, w, h, i, a[i])
				}
				moved = moved || a[i] != b[i]
			}
			if w == 48 && !moved {
				t.Errorf("%s: nothing moved", s.ID)
			}
			if got := strings.Count(encode(a, w, h, colorful.Color{}, 1), "▀"); got != w*h {
				t.Errorf("%s: %d cells, want %d", s.ID, got, w*h)
			}
		}
	}
}

// TestFireflies: they gather round the mouse, and go home once it's still.
func TestFireflies(t *testing.T) {
	c := newMeadow(96, 48).(*meadow)
	px := make([]colorful.Color, 96*48)
	near := func() (n int) {
		for _, f := range c.things {
			if math.Hypot(f.x-0.4, f.y-0.6) < 0.25 {
				n++
			}
		}
		return
	}
	at := 1000.0
	run := func(still float64) int {
		for range 80 {
			at += 0.06
			c.paint(px, moment{t: at, hour: 22, nudge: longAgo, cheer: longAgo, hand: hand{0.4, 0.6, still}})
		}
		return near()
	}
	alone := run(longAgo)
	if got := run(0); got < alone*3/2 {
		t.Errorf("%d near the mouse, %d without it", got, alone)
	} else if after := run(longAgo); after >= got {
		t.Errorf("%d still there after it stopped, of %d", after, got)
	}
}

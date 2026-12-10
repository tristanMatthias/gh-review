package backdrop

import (
	"image/color"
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
	return b, func(d time.Duration) string { at = at.Add(d); return b.View(40, 10) }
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

// TestScenes: every scene fills screens of any size with real colours, and
// moves.
func TestScenes(t *testing.T) {
	ids := map[string]bool{Off: true}
	for _, s := range Scenes {
		if ids[s.ID] || s.Name == "" || s.Icon == "" || s.About == "" {
			t.Errorf("%q: needs an ID of its own, a name, an icon and a description", s.ID)
		}
		ids[s.ID] = true
		for _, size := range [][2]int{{1, 1}, {3, 2}, {20, 60}, {300, 5}, {120, 40}} {
			w, h := size[0], size[1]
			p := s.new(w, h*2)
			a, b := make([]colorful.Color, w*h*2), make([]colorful.Color, w*h*2)
			p.paint(a, 1000, 12)
			p.paint(b, 1001, 12)
			moved := false
			for i := range a {
				if !a[i].IsValid() {
					t.Fatalf("%s %dx%d: pixel %d is %v", s.ID, w, h, i, a[i])
				}
				moved = moved || a[i] != b[i]
			}
			if w > 100 && !moved {
				t.Errorf("%s: nothing moved", s.ID)
			}
			if got := strings.Count(encode(a, w, h, colorful.Color{}, 1), "▀"); got != w*h {
				t.Errorf("%s: %d cells, want %d", s.ID, got, w*h)
			}
		}
	}
}

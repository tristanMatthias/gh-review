package ui

import (
	"testing"
	"time"
)

// TestOceanFades: on, it fades in over oceanFade, from nothing, even
// after a long time off; off, it fades out, then draws nothing.
func TestOceanFades(t *testing.T) {
	at := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	defer func(n func() time.Time) { Now = n }(Now)
	Now = func() time.Time { return at }
	learned.bg.Store(true)
	o := &Ocean{On: true}
	step := func(d time.Duration) string { at = at.Add(d); return o.View(40, 10) }

	step(0)
	if o.fade != 0 {
		t.Fatalf("starts at %v, want 0", o.fade)
	}
	step(oceanFade / 2)
	if o.fade <= 0 || o.fade >= 1 {
		t.Fatalf("halfway in: %v", o.fade)
	}
	step(oceanFade)
	o.On = false
	step(0)
	step(oceanFade / 2)
	if o.fade <= 0 || o.fade >= 1 {
		t.Fatalf("halfway out: %v", o.fade)
	}
	if v := step(oceanFade); v != "" || o.fade != 0 {
		t.Fatalf("gone: %v, %q", o.fade, v[:min(10, len(v))])
	}
	at = at.Add(time.Hour) // a long time off
	o.On = true
	step(0)
	if step(oceanFade / 4); o.fade > 0.3 {
		t.Fatalf("jumped back in: %v", o.fade)
	}
}

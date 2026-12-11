package e2e

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/app"
	"github.com/tristanmatthias/gh-review/internal/state"
)

// The background is picked from a list, changes at once, and is remembered.
func TestPickBackdrop(t *testing.T) {
	s := Start(t, t.TempDir())
	saved := state.Setting[string]{Key: "updates.backdrop"}
	frame := func() string { return s.App.Model.View().Content }
	ocean := frame()
	s.Press("w")
	s.Contains("Background", "Ocean", "Canopy", "Rain", "Aurora", "Reef", "Clouds", "Campfire", "Meadow", "Dunes", "Jungle", "Sa Pa", "Globe", "Auto", "None")
	s.Press("j")
	if got := saved.Get("?"); got != "?" {
		t.Fatalf("looking at one saved %q", got)
	}
	s.Press("esc")
	if frame() != ocean {
		t.Fatal("cancelling changed it")
	}
	s.Press("w", "j", "enter")
	canopy := frame()
	if got := saved.Get("?"); got != "canopy" || canopy == ocean {
		t.Fatalf("picked the canopy: saved %q, changed %v", got, canopy != ocean)
	}
	s.Press("w", "G", "enter") // the last: none
	if got := saved.Get("?"); got != "" || len(frame()) >= len(ocean)/2 {
		t.Fatalf("picked none: saved %q, %d bytes drawn", got, len(frame()))
	}
}

// Whoever turned the sea off before there were others still has none.
func TestSeaWasOff(t *testing.T) {
	dir := t.TempDir()
	s := Start(t, dir)
	with := len(s.App.Model.View().Content)
	state.Setting[bool]{Key: "updates.sea"}.Set(false)
	if got := len(s.App.Model.View().Content); got >= with/2 {
		t.Fatalf("still drawn: %d bytes of %d", got, with)
	}
}

// Only a scene that follows the mouse asks the terminal where it is, and
// its moves never reach the app, which would redraw for each.
func TestHover(t *testing.T) {
	s := Start(t, t.TempDir())
	if got := s.App.Model.View().MouseMode; got != tea.MouseModeCellMotion {
		t.Fatalf("the ocean wants mouse mode %v", got)
	}
	state.Setting[string]{Key: "updates.backdrop"}.Set("meadow")
	s.App.Model.View()
	if got := s.App.Model.View().MouseMode; got != tea.MouseModeAllMotion {
		t.Fatalf("the meadow wants mouse mode %v", got)
	}
	if msg := app.Filter(s.App.Model, tea.MouseMotionMsg{X: 40, Y: 10}); msg != nil {
		t.Fatalf("a move got through: %v", msg)
	}
	if msg := app.Filter(s.App.Model, tea.MouseClickMsg{}); msg == nil {
		t.Fatal("a click didn't")
	}
}

package ui

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestDrawer(t *testing.T) {
	const w, h = 90, 10
	d := Drawer{Head: "Files", Zone: "tree", Keys: []HelpItem{{Key: "t", Desc: "close"}}}
	behind := lipgloss.NewLayer(strings.Repeat("behind ", 12))
	comp := lipgloss.NewCompositor(d.Layer(behind, FitLines([]string{"one", "two"}, d.Width(w), d.BodyH(h)), w, h))
	got := ansi.Strip(lipgloss.NewCanvas(w, h).Compose(comp).Render())
	lines := strings.Split(got, "\n")
	if len(lines) != h || !strings.HasPrefix(lines[0], "Files ") || !strings.Contains(lines[0], "behind") || !strings.HasPrefix(lines[2], "one") || !strings.Contains(lines[h-1], "t close") {
		t.Errorf("drawn wrong:\n%s", got)
	}
	for _, c := range []struct {
		x, y int
		zone string
	}{{1, 3, "tree"}, {1, 0, "drawer"}, {1, h - 1, "drawer"}, {d.Width(w) + 5, 0, DrawerShade}} {
		if k, _ := ParseZone(comp.Hit(c.x, c.y).ID()); k != c.zone {
			t.Errorf("%d,%d is %q, want %q", c.x, c.y, k, c.zone)
		}
	}
}

// The bar's always as wide as asked, shows anything done, and only fills
// when everything is, however far through its move.
func TestProgressRule(t *testing.T) {
	was := Now
	defer func() { Now = was }()
	at := time.Now()
	fill := func(p ProgressRule, after time.Duration) int {
		Now = func() time.Time { return at.Add(after) }
		s := ansi.Strip(p.Render(40))
		if n := len([]rune(s)); n != 40 {
			t.Errorf("%+v after %v: %d wide", p, after, n)
		}
		return strings.Count(s, "━")
	}
	for _, c := range []struct{ done, want int }{{0, 0}, {1, 1}, {500, 20}, {999, 39}, {1000, 40}} {
		if n := fill(ProgressRule{Done: c.done, Total: 1000}, 0); n != c.want {
			t.Errorf("%d of 1000 fills %d, want %d", c.done, n, c.want)
		}
	}
	p := ProgressRule{From: 250, Done: 750, Total: 1000, Moved: at}
	start, mid, end := fill(p, 0), fill(p, 200*time.Millisecond), fill(p, time.Hour)
	if start != 10 || mid <= start || mid >= end || end != 30 {
		t.Errorf("grows %d, %d, %d; want 10 to 30", start, mid, end)
	}
}

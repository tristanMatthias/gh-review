package ui

import (
	"testing"

	"charm.land/lipgloss/v2"
)

func TestSkeletonsFitAndAnimate(t *testing.T) {
	BeginFrame()
	if Animating() {
		t.Fatal("nothing drawn yet")
	}
	for name, lines := range map[string][]string{
		"bar":   {SkelBar(30, 0)},
		"text":  {SkelText(30, 0)},
		"lines": SkelLines(30, 3, 0),
		"tree":  SkelTree(30, 5, 0),
		"list":  SkelList(30, 4, 0),
		"table": SkelTable([]int{5, -1, 10}, 2, 3, 0),
	} {
		for _, l := range lines {
			if w := lipgloss.Width(l); w > 30 {
				t.Errorf("%s: %d wide, want at most 30", name, w)
			}
		}
	}
	if !Animating() {
		t.Error("drawing a skeleton should ask for frames")
	}
	if a, b := SkelText(40, 3), SkelText(40, 3); a != b {
		t.Error("a skeleton should keep its shape within a frame")
	}
}

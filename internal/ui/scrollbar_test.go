package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A scrollbar shows only when there's more than fits, with its thumb at
// the top, then the bottom, as the window moves down.
func TestScrollbar(t *testing.T) {
	if Scrollbar(10, 0, 10) != nil {
		t.Fatal("a bar when everything fits")
	}
	thumb := func(bar []string) (first, last int) {
		first = -1
		for i, c := range bar {
			if strings.Contains(c, "┃") {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
		return
	}
	if f, _ := thumb(Scrollbar(100, 0, 10)); f != 0 {
		t.Errorf("at the top, the thumb starts at %d", f)
	}
	if _, l := thumb(Scrollbar(100, 90, 10)); l != 9 {
		t.Errorf("at the bottom, the thumb ends at %d", l)
	}
	view := Scrolled("a\nb", 5, 2, 4, 0)
	for _, l := range strings.Split(view, "\n") {
		if ansi.StringWidth(l) != 5 {
			t.Errorf("line %q isn't 5 wide", ansi.Strip(l))
		}
	}
}

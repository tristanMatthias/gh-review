package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// It's the same size all the way through, so the box doesn't jump.
// There's water in it at every width.
func TestMergingKeepsItsSize(t *testing.T) {
	for _, w := range []int{36, 70, 96} {
		for _, at := range []struct {
			merged bool
			gone   float64
		}{{false, 0}, {true, 0}, {true, 0.5}, {true, 1}, {true, 3}} {
			ls := Merging(w, at.merged, at.gone)
			if len(ls) != mergeRows {
				t.Fatalf("%d rows", len(ls))
			}
			all := ""
			for _, l := range ls {
				s := ansi.Strip(l.Render(w, nil))
				if got := ansi.StringWidth(s); got != w {
					t.Fatalf("%d wide, not %d", got, w)
				}
				all += s
			}
			if !strings.ContainsAny(all, "∼≈≋") {
				t.Fatal("no water")
			}
		}
	}
}

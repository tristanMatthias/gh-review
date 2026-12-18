package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestKeycaps(t *testing.T) {
	caps := Keycaps([]string{"⏎", "^t"}, " or ", Blue)
	var got []string
	for _, l := range caps {
		got = append(got, ansi.Strip(l.Render(l.Width(), nil)))
	}
	want := []string{"▗▄▄▄▖    ▗▄▄▄▄▖", "▐ ⏎ ▌ or ▐ ^t ▌", "▝▀▀▀▘    ▝▀▀▀▀▘"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

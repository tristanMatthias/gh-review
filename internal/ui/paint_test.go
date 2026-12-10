package ui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Painting a match keeps the text and its styles, and marks only the match.
func TestPaintMatches(t *testing.T) {
	line := FgS(Red).Render("Rate ") + FgS(Blue).Render("limiting")
	got := PaintMatches(line, "TE LIM")
	if ansi.Strip(got) != "Rate limiting" {
		t.Fatalf("text changed: %q", ansi.Strip(got))
	}
	if got == line {
		t.Fatal("nothing marked")
	}
	if PaintMatches(line, "zzz") != line || PaintMatches(line, "") != line {
		t.Fatal("marked without a match")
	}
}

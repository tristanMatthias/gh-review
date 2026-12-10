package ui

import (
	"image/color"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

// Colours come from the terminal: no code outside the palette's fallback
// may name one. The docs tools (which draw screenshots) and the simulated
// GitHub's sample data are exempt.
func TestNoHardcodedColours(t *testing.T) {
	colour := regexp.MustCompile(`#[0-9a-fA-F]{6}\b|lipgloss\.Color\(|Default(Dark|Light)Styles|WithStandardStyle|(textinput|textarea)\.New\(`)
	allowed := map[string]bool{"internal/ui/theme.go": true, "internal/ui/fields.go": true}
	root := "../.."
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() && (strings.HasPrefix(rel, "internal/tools") || strings.HasPrefix(rel, "internal/github/sim") || strings.HasPrefix(rel, ".") && rel != ".") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || allowed[rel] {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			if colour.MatchString(line) {
				t.Errorf("%s:%d names a colour; use the ui palette: %s", rel, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func lum(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	f := func(v uint32) float64 {
		x := float64(v) / 65535
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*f(r) + 0.7152*f(g) + 0.0722*f(b)
}

func contrastOf(a, b color.Color) float64 {
	x, y := lum(a), lum(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func rgb(h string) color.Color { return hex(h) }

// Grey text stays readable whatever the terminal's theme.
func TestPaletteFollowsTerminal(t *testing.T) {
	defer func() { palette.Store(&fallback); ThemeVersion.Add(1) }()
	for _, th := range []struct{ name, bg, fg, blue string }{
		{"tokyo night", "#1a1b26", "#c0caf5", "#7aa2f7"},
		{"solarized light", "#fdf6e3", "#657b83", "#268bd2"},
		{"github light", "#ffffff", "#1f2328", "#0969da"},
		{"gruvbox dark", "#282828", "#ebdbb2", "#458588"},
	} {
		learned.fg.Store(false)
		palette.Store(&fallback)
		Answer(uv.UnknownOscEvent("\x1b]4;4;rgb:" + osc(th.blue) + "\x1b\\"))
		SetBackground(rgb(th.bg))
		SetForeground(rgb(th.fg))
		p := palette.Load()
		if p.ansi[4].Hex() != th.blue {
			t.Errorf("%s: OSC 4 reply not taken in: blue is %s", th.name, p.ansi[4].Hex())
		}
		if c := contrastOf(Muted, rgb(th.bg)); c < 4.5 && c < contrastOf(rgb(th.fg), rgb(th.bg))-0.01 {
			t.Errorf("%s: muted text %.1f:1 against the background", th.name, c)
		}
		if Dark() != (th.name == "tokyo night" || th.name == "gruvbox dark") {
			t.Errorf("%s: dark = %v", th.name, Dark())
		}
	}
}

// osc writes "#rrggbb" the way terminals answer: rrrr/gggg/bbbb.
func osc(h string) string {
	h = strings.TrimPrefix(h, "#")
	return h[0:2] + h[0:2] + "/" + h[2:4] + h[2:4] + "/" + h[4:6] + h[4:6]
}

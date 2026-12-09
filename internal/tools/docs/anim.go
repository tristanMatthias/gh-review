package main

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tristanmatthias/gh-review/internal/e2e"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Timing of an animation's frames, in milliseconds.
const (
	keyMs   = 900  // after a key press
	typeMs  = 220  // after a typed word
	firstMs = 1200 // the screen before anything is pressed
	lastMs  = 3000 // the result, before it loops
)

var svgRoot = regexp.MustCompile(`(?s)<svg ([^>]*)>(.*)</svg>`)

// animate renders frames into one SVG that plays them in a loop: each
// frame is a group shown for its slot by a CSS animation, with the key
// just pressed in a corner. No script, so it plays in an <img>.
func animate(frames []e2e.Frame, dst string) error {
	frames = dedupe(frames)
	tmp, err := os.MkdirTemp("", "gh-review-anim-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	durs := make([]int, len(frames))
	total := 0
	for i, f := range frames {
		switch {
		case i == len(frames)-1:
			durs[i] = lastMs
		case i == 0:
			durs[i] = firstMs
		case f.Key == "":
			durs[i] = typeMs
		default:
			durs[i] = keyMs
		}
		total += durs[i]
	}

	var attrs string
	var body, css strings.Builder
	at := 0
	for i, f := range frames {
		out := filepath.Join(tmp, fmt.Sprintf("%d.svg", i))
		if err := render(f.View, out, fmt.Sprintf("%d.ansi", i), tmp); err != nil {
			return err
		}
		b, err := os.ReadFile(out)
		if err != nil {
			return err
		}
		m := svgRoot.FindStringSubmatch(string(b))
		if m == nil {
			return fmt.Errorf("%s: not an svg", out)
		}
		attrs = m[1]
		fmt.Fprintf(&body, "<g class=\"f%d\">%s%s</g>\n", i, m[2], badge(attrs, f.Key))
		fmt.Fprintf(&css, ".f%d{animation:k%d %dms step-end infinite}@keyframes k%d{0%%{visibility:hidden}%s%%{visibility:visible}%s%%{visibility:hidden}}\n",
			i, i, total, i, pct(at, total), pct(at+durs[i], total))
		at += durs[i]
	}
	svg := fmt.Sprintf("<svg %s>\n<style>g[class]{visibility:hidden}\n%s</style>\n%s</svg>\n", attrs, css.String(), body.String())
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, []byte(svg), 0o644)
}

func pct(ms, total int) string { return fmt.Sprintf("%.3f", float64(ms)*100/float64(total)) }

// dedupe drops typed frames that look like the one before; a key press
// keeps its frame even if nothing changed, so the press still shows.
func dedupe(frames []e2e.Frame) []e2e.Frame {
	out := frames[:1:1]
	for _, f := range frames[1:] {
		if f.Key == "" && f.View == out[len(out)-1].View {
			continue
		}
		out = append(out, f)
	}
	return out
}

var dims = regexp.MustCompile(`width="([\d.]+)" height="([\d.]+)"`)

// badge is the key just pressed, drawn over the frame's bottom-right
// corner like a screencast's keystroke overlay.
func badge(attrs, key string) string {
	if key == "" {
		return ""
	}
	label := ui.PrettyKey(key)
	var w, h float64
	if m := dims.FindStringSubmatch(attrs); m != nil {
		_, _ = fmt.Sscan(m[1], &w)
		_, _ = fmt.Sscan(m[2], &h)
	}
	bw := 28 + 13*float64(len([]rune(label)))
	x, y := w-bw-28, h-92
	return fmt.Sprintf(`<g><rect x="%.1f" y="%.1f" width="%.1f" height="44" rx="9" fill="#16161e" stroke="#bb9af7" stroke-width="2"/>`+
		`<text x="%.1f" y="%.1f" text-anchor="middle" font-family="%s" font-size="22" font-weight="bold" fill="#bb9af7">%s</text></g>`,
		x, y, bw, x+bw/2, y+30, html.EscapeString(fontStack), html.EscapeString(label))
}

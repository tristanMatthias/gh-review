package tutorial

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// menuWidth is the most the list of stories is across.
const menuWidth = 100

// MenuView is the list of stories: a card for each, two across, green once
// you've done it, with where you're up to on the one you're on. It fits in
// h: on a short screen, the cards say less, then the words at the top go.
func (t *Tour) MenuView(w, h int) string {
	fits := []struct {
		pitch, intro int
		tight        bool
	}{{2, 2, false}, {1, 2, false}, {1, 0, false}, {0, 0, false}, {0, 0, true}}
	for i, fit := range fits {
		if v := t.stories(w, fit.pitch, fit.intro, fit.tight); lipgloss.Height(v) <= h || i == len(fits)-1 {
			return v
		}
	}
	return ""
}

// stories is the list of them with pitch lines on each card, and intro
// lines at the top. tight leaves out the space between things.
func (t *Tour) stories(w, pitch, intro int, tight bool) string {
	box := ui.Panel{Sheen: true, PadX: 3, PadY: 1}
	if tight {
		box.PadY = 0
	}
	outer := min(w-2, menuWidth)
	inner := box.Inner(outer)

	var out []string
	put := func(l ui.Line) { out = append(out, l.Render(inner, nil)) }
	head := ui.L(ui.S("✦ Learn gh-review ✦", ui.FgS(ui.Teal).Bold(true)))
	done := ui.L(ui.S(fmt.Sprintf("%d of %d done", t.count(), len(t.Stories)), ui.Soft))
	out = append(out, ui.Spread(append(ui.L(ui.Gap((inner-head.Width())/2)), head...), done, inner, nil))
	put(ui.L())
	if intro > 0 {
		for _, l := range ui.Clamp("Short stories, each a few keys long, on a pretend project: nothing you do here goes to GitHub. A card says what to press, and moves on once you have.", inner, intro) {
			put(ui.L(ui.S(l, ui.Soft)))
		}
		put(ui.L())
	}
	out = append(out, ui.ProgressRule{Done: t.count(), Total: len(t.Stories)}.Render(inner))
	if !tight {
		put(ui.L())
	}

	gap := 2
	cw := (inner - gap) / 2
	for r := range (len(t.Stories) + 1) / 2 {
		var pair []string
		for c := range 2 {
			if i := r*2 + c; i < len(t.Stories) {
				if c > 0 {
					pair = append(pair, strings.Repeat(" ", gap))
				}
				pair = append(pair, t.card(i, cw, pitch))
			}
		}
		out = append(out, strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, pair...), "\n")...)
	}
	if !tight {
		put(ui.L())
	}

	start := "start"
	if t.sel == t.story && !t.cheer {
		start = "carry on"
	} else if t.Done(t.Stories[t.sel].ID) {
		start = "again"
	}
	keys := ui.Hints(ui.Hint{Key: "h/j/k/l", Label: "move"}, ui.Hint{Key: ui.K.Nav.Enter.Label(), Label: start}, ui.Hint{Key: "esc", Label: "close"}, ui.Hint{Key: "q", Label: "leave the tour"})
	put(keys)
	return box.Render(out, outer)
}

// card is story i's, w across: its icon and title, what it's for in n
// lines, and a pip for each step.
func (t *Tour) card(i, w, n int) string {
	s := t.Stories[i]
	done, here, sel := t.Done(s.ID), i == t.story && !t.cheer, i == t.sel
	p := ui.Panel{PadX: 1, Edge: ui.Border}
	title, mark := ui.FgS(s.Hue).Bold(true), ui.L(ui.S(fmt.Sprintf("%d steps", len(s.Steps)), ui.Dim))
	var fill color.Color
	switch {
	case done:
		p.Edge, title, fill = ui.EdgeGreen, ui.FgS(ui.Green).Bold(true), ui.TintGreen
		mark = ui.L(ui.S("✓ done", ui.FgS(ui.Green).Bold(true)))
	case here:
		p.Edge = s.Hue
		mark = ui.L(ui.S(fmt.Sprintf("step %d of %d", t.step+1, len(s.Steps)), ui.FgS(s.Hue)))
	}
	if sel {
		p.Sheen = true
		if !done {
			fill = ui.BgRaised
		}
	}
	p.Fill = fill
	inner := p.Inner(w)
	var lines []string
	put := func(l ui.Line) { lines = append(lines, l.Render(inner, fill)) }
	num := ui.S(fmt.Sprintf("%d ", i+1), ui.Dim)
	head := ui.L(num, ui.Raw(s.Icon+" "), ui.S(s.Title, title))
	if head.Width()+1+mark.Width() > inner && !done { // the pips say how many steps
		mark = nil
	}
	lines = append(lines, ui.Spread(head, mark, inner, fill))
	pitch := ui.Clamp(s.Pitch, inner, n)
	for len(pitch) < n {
		pitch = append(pitch, "")
	}
	pitch = pitch[:n]
	for _, l := range pitch {
		put(ui.L(ui.S(l, ui.Soft)))
	}
	put(t.pips(i))
	return p.Render(lines, w)
}

// pips are a dot for each of story i's steps: green once done, the one
// you're on bright.
func (t *Tour) pips(i int) ui.Line {
	s := t.Stories[i]
	var l ui.Line
	for j := range s.Steps {
		dot := ui.S("○ ", ui.FgS(ui.Border))
		switch {
		case t.Done(s.ID) && i != t.story, i == t.story && (j < t.step || t.cheer):
			dot = ui.S("● ", ui.FgS(ui.Green))
		case i == t.story && j == t.step:
			dot = ui.S("◉ ", ui.FgS(s.Hue).Bold(true))
		}
		l = append(l, dot)
	}
	return l
}

// cardWidth is how wide the card that says what to do is.
const cardWidth = 50

// CardView is the card that hovers over the app: what to do now, and the
// keys for it; or well done, once the story's over.
func (t *Tour) CardView(w int) string {
	p := ui.Panel{Sheen: true, PadX: 2, PadY: 1, Fill: ui.BgRaised}
	outer := min(w-2, cardWidth)
	inner := p.Inner(outer)
	s := t.Stories[t.story]
	var out []string
	put := func(l ui.Line) { out = append(out, l.Render(inner, ui.BgRaised)) }
	words := func(text string) {
		code := false // `keys` can't go over two lines, but just in case
		for _, l := range ui.Clamp(text, inner, 8) {
			var line ui.Line
			line, code = keys(l, code)
			put(line)
		}
	}

	if t.cheer {
		put(ui.L(ui.Raw("🎉 "), ui.S(s.Title+": done!", ui.FgS(ui.Green).Bold(true))))
		put(confetti(inner))
		words(s.Then)
		put(ui.L())
		out = append(out, ui.Spread(ui.L(ui.S(fmt.Sprintf("%d of %d stories done", t.count(), len(t.Stories)), ui.Soft)), t.pips(t.story), inner, ui.BgRaised))
		out = append(out, ui.ProgressRule{Done: t.count(), Total: len(t.Stories)}.Render(inner))
		put(ui.L())
		next := ui.Hint{Key: ui.K.Nav.Enter.Label(), Label: "all the stories"}
		if !t.all() {
			n := t.Stories[t.next(t.story)]
			next.Label = "next: " + n.Icon + " " + n.Title
		}
		put(ui.Hints(next))
		put(ui.Hints(ui.Hint{Key: "esc", Label: "play around"}, ui.Hint{Key: ui.K.App.Tour.Label(), Label: "all the stories"}))
		return p.Render(out, outer)
	}

	step := s.Steps[t.step]
	where := ui.L(ui.S(fmt.Sprintf("%d / %d", t.step+1, len(s.Steps)), ui.Dim))
	out = append(out, ui.Spread(ui.L(ui.Raw(s.Icon+" "), ui.S(s.Title, ui.FgS(s.Hue).Bold(true))), where, inner, ui.BgRaised))
	put(ui.L())
	words(step.Say)
	if len(step.Keys) > 0 {
		put(ui.L())
		for _, l := range caps(step.Keys) {
			put(l)
		}
	}
	put(ui.L())
	out = append(out, ui.Spread(t.pips(t.story), ui.Hints(ui.Hint{Key: ui.K.App.Tour.Label(), Label: "stories"}), inner, ui.BgRaised))
	return p.Render(out, outer)
}

// caps are the step's keys as keycaps that pulse, "▸ press" by them.
func caps(keys []ui.Key) [3]ui.Line {
	c := ui.Pulse(ui.Blue, ui.Magenta, 1400*time.Millisecond)
	labels := make([]string, len(keys))
	for i, k := range keys {
		labels[i] = keyName(k)
	}
	out := ui.Keycaps(labels, " or ", c)
	out[0] = append(ui.L(ui.Gap(8)), out[0]...)
	out[1] = append(ui.L(ui.S("▸ ", ui.FgS(c).Bold(true)), ui.S("press ", ui.Soft)), out[1]...)
	out[2] = append(ui.L(ui.Gap(8)), out[2]...)
	return out
}

// keyName is how a key's shown on the card: as everywhere else, but the
// tabs' digits as "1-9".
func keyName(k ui.Key) string {
	if len(k) == 0 {
		return ""
	}
	if k[0] == "1" && len(k) == 9 { // the tabs' digits
		return "1-9"
	}
	return k.Label()
}

// confetti is a line of sparkles in every colour, w across, for a story
// that's done. They twinkle.
func confetti(w int) ui.Line {
	ui.KeepAnimating()
	marks, hues := []string{"✦", "·", "✧", "·", "⋆", "·"}, []color.Color{ui.Blue, ui.Teal, ui.Magenta, ui.Yellow, ui.Green, ui.Orange}
	at := int(ui.Now().UnixMilli() / 250)
	var l ui.Line
	for i := 0; i < w/2; i++ {
		l = append(l, ui.S(marks[(i+at)%len(marks)]+" ", ui.FgS(hues[(i+at/2)%len(hues)])))
	}
	return l
}

// keys is a line of a card's words with what's in `backticks` shown as
// keys. code is whether it starts in some, and then whether it ends in some.
func keys(text string, code bool) (ui.Line, bool) {
	var l ui.Line
	for i, part := range strings.Split(text, "`") {
		if i > 0 {
			code = !code
		}
		if part == "" {
			continue
		}
		if code {
			l = append(l, ui.S(part, ui.FgS(ui.Teal).Bold(true)))
		} else {
			l = append(l, ui.S(part, ui.FgS(ui.Fg)))
		}
	}
	return l, code
}

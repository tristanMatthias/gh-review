package ui

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Showcase is a box that shows things off, a page each: a clip of it
// working, playing over and over, and a few words on what it is.
//
//	s := ui.NewShowcase(slides)
//	done := s.Update(key) // K.Showcase steps through them, then closes it
//	s.View(w, h)
type Showcase struct {
	Slides []Slide
	at     int
	off    int       // how far down a long text is
	since  time.Time // the slide came up: its clip plays from here
}

// Slide is one page of a Showcase. Text is markdown. One without a clip has
// the clip's room for its text too, and scrolls.
type Slide struct {
	Icon, Title, Text string
	In                string // the version it came in
	Repo              string // the URL of the one #12 in Text is in
	Clip              Clip
}

// Clip is a recording of part of the screen.
type Clip struct{ Frames []ClipFrame }

// ClipFrame is what's shown for a while, the key that led to it, and a word
// on what that did.
type ClipFrame struct {
	Lines    []string
	Key, Say string
	For      time.Duration
}

// At is the frame after d of playing it over and over.
func (c Clip) At(d time.Duration) ClipFrame {
	var all time.Duration
	for _, f := range c.Frames {
		all += f.For
	}
	if all <= 0 {
		return ClipFrame{}
	}
	d %= all
	for _, f := range c.Frames {
		if d -= f.For; d < 0 {
			return f
		}
	}
	return c.Frames[len(c.Frames)-1]
}

// Size is how much room the biggest frame takes.
func (c Clip) Size() (w, h int) {
	for _, f := range c.Frames {
		h = max(h, len(f.Lines))
		for _, l := range f.Lines {
			w = max(w, ansi.StringWidth(l))
		}
	}
	return
}

func NewShowcase(slides []Slide) *Showcase { return &Showcase{Slides: slides, since: Now()} }

// Slide is the number of the one that's up.
func (s *Showcase) Slide() int { return s.at }

// Update is true once it's to close.
func (s *Showcase) Update(k tea.KeyPressMsg) bool {
	to := s.at
	switch {
	case K.Showcase.Close.Matches(k):
		return true
	case K.Showcase.Next.Matches(k):
		if to++; to == len(s.Slides) {
			return K.Nav.Enter.Matches(k) // the arrows stop there
		}
	case K.Showcase.Prev.Matches(k):
		to = max(0, to-1)
	case K.Nav.Down.Matches(k):
		s.off++ // View stops it at the end
	case K.Nav.Up.Matches(k):
		s.off = max(0, s.off-1)
	}
	if to != s.at {
		s.at, s.off, s.since = to, 0, Now()
	}
	return false
}

// showcaseText is as wide as the words and clips get.
const showcaseText = 76

func showcasePanel() Panel {
	return Panel{Sheen: true, PadX: 3, PadY: 1}
}

// ShowcaseInner is the room for a clip on a screen w wide.
func ShowcaseInner(w int) int {
	p := showcasePanel()
	return p.Inner(min(w-4, showcaseText+2+2*p.PadX))
}

// View draws it for a screen w×h. Every page is the same size, so it stays
// put as you turn them; without the room for clips, it's only the words.
func (s *Showcase) View(w, h int) string {
	KeepAnimating()
	inner := ShowcaseInner(w)
	words := make([][]string, len(s.Slides))
	clipH, textH, listH := 0, 0, 0 // the tallest clip, text under one, and text alone
	for i, sl := range s.Slides {
		words[i] = Markdown{Repo: sl.Repo}.Lines(sl.Text, inner)
		cw, ch := sl.Clip.Size()
		if ch == 0 {
			listH = max(listH, len(words[i]))
			continue
		}
		textH = max(textH, len(words[i]))
		if cw <= inner {
			clipH = max(clipH, ch)
		}
	}
	const around = 2 + 2 + 2 + 1 + 2 // border, padding, heading, title, footer
	const caption = 3                // the clip's, and the space around it
	room := max(3, h-around-2)
	if clipH > 0 && clipH+caption+textH > room {
		clipH = 0
	}
	body := textH // what's between the heading and the footer, but for the title
	if clipH > 0 {
		body += clipH + caption
	} else {
		body = max(body, listH)
	}
	body = min(max(body, min(listH, 16)), room)

	var out []string
	put := func(l Line) { out = append(out, l.Render(inner, nil)) }
	sl, text := s.Slides[s.at], words[s.at]

	what := "New feature"
	if len(s.Slides) > 1 {
		what = "New features"
	}
	if sl.In != "" {
		what += " in " + sl.In
	}
	head, count := S("✦ "+what+" ✦", FgS(Teal).Bold(true)), L()
	if len(s.Slides) > 1 {
		count = L(S(strconv.Itoa(s.at+1)+" of "+strconv.Itoa(len(s.Slides)), Dim))
	}
	out = append(out, Spread(L(Gap((inner-L(head).Width())/2), head), count, inner, nil))
	put(L())

	title := L(Raw(sl.Icon+" "), S(sl.Title, Title))
	scrolls := false
	if cw, ch := sl.Clip.Size(); clipH > 0 && ch > 0 {
		out = append(out, s.stage(sl.Clip, cw, ch, inner, body-caption-textH)...)
		put(title)
		out = append(out, text...)
		for range textH - len(text) {
			put(L())
		}
	} else {
		put(title)
		if sl.Clip.Frames == nil && body > 3 { // a list starts with a heading of its own
			put(L())
			body--
		}
		s.off = min(s.off, max(0, len(text)-body))
		scrolls = len(text) > body
		shown := text[s.off:min(len(text), s.off+body)]
		out = append(out, shown...)
		for range body - len(shown) {
			put(L())
		}
	}
	put(L())

	var dots Line
	next, hints := "done", []Hint{}
	if scrolls {
		hints = append(hints, Hint{K.Nav.Down.Label() + "/" + K.Nav.Up.Label(), "scroll"})
	}
	if len(s.Slides) > 1 {
		for i := range s.Slides {
			dot := S("○ ", Dim)
			if i == s.at {
				dot = S("● ", FgS(Teal))
			}
			dots = append(dots, dot)
		}
		hints = append(hints, Hint{K.Showcase.Prev.Label() + "/" + PrettyKey(K.Showcase.Next[1]), "turn"})
		if s.at < len(s.Slides)-1 {
			next = "next"
		}
	}
	hints = append(hints, Hint{K.Nav.Enter.Label(), next}, Hint{K.Showcase.Close.Label(), "close"})
	out = append(out, Spread(dots, Hints(hints...), inner, nil))
	return showcasePanel().Render(out, inner+2+2*showcasePanel().PadX)
}

// stage is the clip as it is now, cw×ch at most, in the middle of w×h, with
// the key that was pressed and what it did under it.
func (s *Showcase) stage(c Clip, cw, ch, w, h int) []string {
	f := ClipFrame{}
	if cw <= w {
		f = c.At(Now().Sub(s.since))
	}
	var out []string
	top, left := (h-ch)/2, strings.Repeat(" ", max(0, w-cw)/2)
	for y := range h {
		line := ""
		if i := y - top; i >= 0 && i < len(f.Lines) {
			line = left + f.Lines[i]
		}
		out = append(out, line+strings.Repeat(" ", max(0, w-ansi.StringWidth(line))))
	}
	blank := L().Render(w, nil)
	return append(out, blank, f.Caption(w), blank)
}

// Caption is the key that led to a frame and what it did, centred in w.
func (f ClipFrame) Caption(w int) string {
	l := L()
	if f.Key != "" {
		l = L(S(" "+f.Key+" ", FgS(Bg).Background(Blue).Bold(true)), Gap(1))
	}
	l = append(l, S(f.Say, Soft))
	return append(L(Gap(max(0, w-l.Width())/2)), l...).Render(w, nil)
}

// sheen is colours round a border that drift, like light on water.
func sheen(st lipgloss.Style, w, h int) lipgloss.Style {
	KeepAnimating()
	p := palette.Load()
	low, blue, teal, pink := Border.Color(), p.ansi[4], p.ansi[6], p.ansi[5]
	return st.BorderForegroundBlend(blue, teal, low, low, pink, blue, low, low, blue).
		BorderForegroundBlendOffset(int(phase(Now(), 9*time.Second) * float64(2*(w+h))))
}

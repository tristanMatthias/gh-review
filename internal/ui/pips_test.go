package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// at sets the clock for one test.
func clockAt(t *testing.T) *time.Time {
	was, at := Now, time.Unix(1000, 0)
	Now = func() time.Time { return at }
	t.Cleanup(func() { Now = was })
	return &at
}

func TestPips(t *testing.T) {
	at := clockAt(t)
	for _, c := range []struct {
		p     Pips
		want  string
		moves bool
	}{
		{Pips{Level: 1, Of: 5}, "●  ○  ○  ○  ○", false},
		{Pips{Level: 2, Of: 5, Next: 0.5}, "●  ●  ◑  ○  ○", false},
		{Pips{Level: 5, Of: 5, Next: 0.9}, "●  ●  ●  ●  ●", true},
	} {
		BeginFrame()
		if got := c.p.Line().Text(); got != c.want || Animating() != c.moves {
			t.Errorf("%+v = %s, animating %v", c.p, got, Animating())
		}
	}
	top := Pips{Level: 5, Of: 5}
	before := top.Line().Render(13, nil)
	*at = at.Add(300 * time.Millisecond)
	if top.Line().Render(13, nil) == before {
		t.Error("the top level doesn't pulse")
	}
}

// A new level is a wave along the circles, up to the one just filled.
func TestPipsWave(t *testing.T) {
	at := clockAt(t)
	p := Pips{Level: 4, Of: 5, Up: *at}
	for i, want := range []string{
		"●  ●  ●  ◕  ○",
		"•  ●  ●  ◕  ○",
		"·  ●  ●  ◕  ○",
		"   •  ●  ◕  ○",
		"•  ·  ●  ◕  ○",
		"⬤     •  ◕  ○",
		"⏺  •  ·  ◕  ○",
		"●  ⬤     •  ○",
		"●  ⏺  •  ·  ○",
		"●  ●  ⬤     ○",
		"●  ●  ⏺  •  ○",
		"●  ●  ●  ⬤  ○",
		"●  ●  ●  ⏺  ○",
		"●  ●  ●  ●  ○",
	} {
		want = strings.ReplaceAll(want, "⏺", pipSettling)
		BeginFrame()
		if l := p.Line(); l.Text() != want || l.Width() != 13 || Animating() != (i < 13) {
			t.Errorf("step %d: %q, want %q (%d wide, animating %v)", i, l.Text(), want, l.Width(), Animating())
		}
		*at = at.Add(pipStep)
	}
}

func TestSpread3(t *testing.T) {
	a, b, c := L(S("left", Plain)), L(S("mid", Plain)), L(S("right!", Plain))
	if got := ansi.Strip(Spread3(a, b, c, 21, nil)); got != "left     mid   right!" {
		t.Errorf("%q", got)
	}
	if got := ansi.Strip(Spread3(a, b, c, 14, nil)); got != "left    right!" { // no room: the middle goes
		t.Errorf("%q", got)
	}
}

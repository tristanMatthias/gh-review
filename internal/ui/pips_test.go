package ui

import (
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestPips(t *testing.T) {
	was := Now
	defer func() { Now = was }()
	at := time.Unix(1000, 0)
	Now = func() time.Time { return at }
	for _, c := range []struct {
		p     Pips
		want  string
		moves bool
	}{
		{Pips{Level: 1, Of: 5}, "● ○ ○ ○ ○", false},
		{Pips{Level: 2, Of: 5, Next: 0.5}, "● ● ◑ ○ ○", false},
		{Pips{Level: 3, Of: 5, Next: 0.99, Up: at}, "● ● ● ◕ ○", true},
		{Pips{Level: 5, Of: 5, Next: 0.9}, "● ● ● ● ●", true},
	} {
		BeginFrame()
		if got := c.p.Line().Text(); got != c.want || Animating() != c.moves {
			t.Errorf("%+v = %s, animating %v", c.p, got, Animating())
		}
	}
	top := Pips{Level: 5, Of: 5}
	before := top.Line().Render(9, nil)
	at = at.Add(300 * time.Millisecond)
	if top.Line().Render(9, nil) == before {
		t.Error("the top level doesn't pulse")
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

package feedback

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// The box opens on the kinds, as cards: pick one, and its form opens. They
// go four across when there's room, else two, else one.

const (
	cardsW   = 116 // the most the box is across while picking: four in a row
	cardMin  = 24  // the narrowest a card can be
	cardGapX = 2   // between cards across
	cardGapY = 1   // and down
	// cardsTop is the lines of the box above the cards: its border and
	// padding, the title and the gap under it, the question and its gap.
	cardsTop = 6
	// cardsLeft is the columns of the box left of the cards: its border and
	// padding.
	cardsLeft = 3
	// cardsRest is the lines of the box besides the cards: those above, the
	// keys and the gap over them, the padding and border under them.
	cardsRest = cardsTop + 4
)

var cardKeys = ui.Keymap[*Box]{
	{Key: ui.K.Nav.Left, Do: func(b *Box) tea.Cmd { b.moveCard(-1, 0); return nil }},
	{Key: ui.K.Nav.Right, Do: func(b *Box) tea.Cmd { b.moveCard(1, 0); return nil }},
	{Key: ui.K.Nav.Up, Do: func(b *Box) tea.Cmd { b.moveCard(0, -1); return nil }},
	{Key: ui.K.Nav.Down, Do: func(b *Box) tea.Cmd { b.moveCard(0, 1); return nil }},
	{Key: ui.K.Nav.Enter, Do: func(b *Box) tea.Cmd { return b.pick(b.card) }},
	{Key: ui.K.Tabs.Jump, DoKey: func(b *Box, k tea.KeyPressMsg) tea.Cmd { return b.pick(ui.Digit(k)) }},
	{Key: ui.K.Nav.Cancel, Do: (*Box).close},
}

// grid is how the cards are laid out: how many go across, how wide each
// is, how tall, and the lines of room inside each above and below.
type grid struct{ cols, w, h, pad int }

// grid is the cards' layout on the screen there is: as many across as
// fit, and roomy if there's height for it.
func (b *Box) grid() grid {
	w := b.cardsModal().Inner(b.w)
	g := grid{cols: 1}
	for _, c := range []int{4, 2} {
		if c*cardMin+(c-1)*cardGapX <= w && len(Kinds)%c == 0 {
			g.cols = c
			break
		}
	}
	g.w = (w - (g.cols-1)*cardGapX) / g.cols
	lines := 1
	for _, k := range Kinds {
		lines = max(lines, len(wrapped(k.For, cardPanel(false).Inner(g.w))))
	}
	rows := (len(Kinds) + g.cols - 1) / g.cols
	tall := func(pad int) int { return 2*pad + 2 + lines } // the name, a gap, what it's for
	g.pad = 1
	if cardsRest+rows*tall(1)+(rows-1)*cardGapY > b.h-1 { // it's a line off the top
		g.pad = 0
	}
	g.h = tall(g.pad)
	return g
}

// moveCard moves the pick across (dx) or down (dy) the grid, staying in it.
func (b *Box) moveCard(dx, dy int) {
	g := b.grid()
	col, row := b.card%g.cols+dx, b.card/g.cols+dy
	if col < 0 || col >= g.cols || row < 0 {
		return
	}
	if i := row*g.cols + col; i < len(Kinds) {
		b.card = i
	}
}

func (b *Box) cardsModal() ui.Modal {
	return ui.Modal{Width: cardsW, Edge: ui.Blue, Title: ui.L(ui.S("✎ ", ui.FgS(ui.Yellow)), ui.S("Feedback", ui.Title))}
}

func cardPanel(sel bool) ui.Panel {
	p := ui.Panel{Fill: ui.BgRaised, PadX: 2, Card: true}
	if sel {
		p.Edge, p.Fill = ui.Blue, ui.GlowBlue
	}
	return p
}

// cards is the kinds to pick from.
func (b *Box) cards() string {
	m := b.cardsModal()
	w := m.Inner(b.w)
	g := b.grid()
	m.Body = []string{ui.L(ui.S("What would you like to tell us?", ui.Soft)).Render(w, nil), ""}
	var row []string
	for i, k := range Kinds {
		if len(row) > 0 {
			row = append(row, strings.Repeat(" ", cardGapX))
		}
		row = append(row, card(k, i, i == b.card, g))
		if (i+1)%g.cols == 0 || i == len(Kinds)-1 {
			if i >= g.cols {
				m.Body = append(m.Body, make([]string, cardGapY)...)
			}
			m.Body = append(m.Body, strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, row...), "\n")...)
			row = nil
		}
	}
	m.Keys = []ui.Hint{{Key: "hjkl", Label: "move"}, {Key: ui.K.Nav.Enter.Label(), Label: "pick"},
		{Key: fmt.Sprintf("1-%d", len(Kinds)), Label: "pick that one"}, {Key: ui.K.Nav.Cancel.Label(), Label: "close"}}
	return m.Render(b.w)
}

// card is one kind, g.w×g.h.
func card(k Kind, i int, sel bool, g grid) string {
	p := cardPanel(sel)
	p.PadY = g.pad
	in := p.Inner(g.w)
	name := ui.L(ui.S(k.Icon+" ", ui.Plain), ui.S(k.Name, ui.Title))
	lines := []string{ui.Spread(name, ui.L(ui.S(strconv.Itoa(i+1), ui.Dim)), in, p.Fill), ui.L().Render(in, p.Fill)}
	for _, l := range wrapped(k.For, in) {
		lines = append(lines, ui.L(ui.S(l, ui.Soft)).Render(in, p.Fill))
	}
	for len(lines) < g.h-2*g.pad {
		lines = append(lines, ui.L().Render(in, p.Fill))
	}
	return p.Render(lines, g.w)
}

// Click picks the card at x, y of the box, if there's one there; on the
// preview, it opens or closes what goes with it.
func (b *Box) Click(x, y int) tea.Cmd {
	switch b.step {
	case reading:
		return b.page.Click(y - readingTop)
	case choosing:
	default:
		return nil
	}
	g := b.grid()
	x, y = x-cardsLeft, y-cardsTop
	col, row := x/(g.w+cardGapX), y/(g.h+cardGapY)
	if x < 0 || y < 0 || col >= g.cols || x%(g.w+cardGapX) >= g.w || y%(g.h+cardGapY) >= g.h {
		return nil
	}
	return b.pick(row*g.cols + col)
}

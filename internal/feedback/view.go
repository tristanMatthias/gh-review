package feedback

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// boxW is the most the box is across.
const boxW = 84

// View draws the box for a screen w×h.
func (b *Box) View() string {
	m := ui.Modal{Width: boxW, Edge: ui.Blue}
	inner := m.Inner(b.w)
	room := max(8, b.h-2) // it's centred, a line off the top at least
	switch {
	case b.step == reading:
		return b.reading(m, inner, room)
	case b.step == sending:
		return b.sending(m, inner, room)
	}
	m.Title = b.heading(inner)
	m.Body = b.form(inner, room-4-2-2) // the border and padding, the title, the keys
	m.Keys = b.hints()
	return m.Render(b.w)
}

// heading is the title, with what kind it is beside it.
func (b *Box) heading(w int) ui.Line {
	title := ui.L(ui.S("✎ ", ui.FgS(ui.Yellow)), ui.S("Feedback", ui.Title))
	var kinds ui.Line
	for _, k := range Kinds {
		st := ui.Soft
		if k.ID == b.draft.Of().ID {
			st = ui.Title.Background(ui.BgSelect)
			if b.focus == "kind" {
				st = ui.FgS(ui.Bg).Background(ui.Blue).Bold(true)
			}
		}
		kinds = append(kinds, ui.Gap(1), ui.S(" "+k.Icon+" "+k.Name+" ", st))
	}
	if title.Width()+kinds.Width() > w { // narrow: only the one it is
		k := b.draft.Of()
		kinds = ui.L(ui.S(" ← "+k.Icon+" "+k.Name+" → ", ui.Title.Background(ui.BgSelect)))
	}
	return ui.L(ui.Raw(ui.Spread(title, kinds, w, nil)))
}

// form is everything to fill in, in about h lines: the field with the keys
// gets whatever's left over.
func (b *Box) form(w, h int) []string {
	title := ui.TextBox(b.title.View(), w, b.focus == "title", "title")
	matches := b.matchLines(w)
	facts := b.factLines(w)
	prompts := b.draft.Of().Prompts

	// every prompt's box is a line high, but the one being written in
	spare := h - lipgloss.Height(title) - len(matches) - len(facts) - 1 - len(prompts)*(ui.TextBoxH+1)
	for spare < 0 && len(matches) > 2 { // too little room: fewer matches, the best kept
		matches = matches[:len(matches)-1]
		spare++
	}
	tall := max(1, min(12, 1+spare))
	if !strings.HasPrefix(b.focus, "prompt:") { // none is: the first is a little taller
		tall = max(1, min(3, 1+spare))
	}

	out := []string{title}
	out = append(out, matches...)
	for i, p := range prompts {
		ta := b.field(p)
		on := b.focus == "prompt:"+p.ID
		lines := 1
		if on || !strings.HasPrefix(b.focus, "prompt:") && i == 0 {
			lines = tall
		}
		ta.SetWidth(w - 4)
		ta.SetHeight(lines)
		label := p.Ask
		if p.Optional {
			label += " (if you like)"
		}
		out = append(out, ui.TextBox(ta.View(), w, on, label))
	}
	return append(append(out, ""), facts...)
}

// matchLines are the issues like it that are open already.
func (b *Box) matchLines(w int) []string {
	if len(gh.SearchWords(b.title.Value())) == 0 || b.found == nil {
		return nil
	}
	if !b.found.Has {
		if b.found.Loading() {
			return []string{append(ui.L(ui.Gap(1)), ui.Busy("looking for issues like it")...).Render(w, nil)}
		}
		return nil
	}
	ms := b.matches()
	if len(ms) == 0 {
		return []string{ui.L(ui.S(" ✓ nothing like it yet", ui.Dim)).Render(w, nil)}
	}
	out := []string{ui.L(ui.S(" Asked already? ", ui.Soft.Bold(true)), ui.S("👍 one, rather than filing it again", ui.Dim)).Render(w, nil)}
	for i, is := range ms {
		sel := b.focus == "matches" && i == min(b.row["matches"], len(ms)-1)
		bg, bar := ui.Selected(sel)
		up := ui.S(fmt.Sprintf("👍 %d", is.ThumbsUp), ui.Dim)
		if is.Mine.Has(gh.ReactThumbsUp) {
			up = ui.S(fmt.Sprintf("👍 %d", is.ThumbsUp), ui.FgS(ui.Green).Bold(true))
		}
		right := ui.L(up, ui.S(fmt.Sprintf("  💬 %d ", is.Comments), ui.Dim))
		num := ui.S(fmt.Sprintf("#%d ", is.Number), ui.FgS(ui.Teal))
		left := ui.L(bar, num, ui.S(ui.Truncate(is.Title, w-right.Width()-ui.L(bar, num).Width()-2), ui.Plain))
		out = append(out, ui.Spread(left, right, w, bg))
	}
	return out
}

// factLines are what goes with it: what always does in a line, then what
// you choose, ticked or not.
func (b *Box) factLines(w int) []string {
	var always []string
	for _, f := range Facts {
		if f.Share == Always && b.draft.Shares(f) {
			always = append(always, f.Of(b.draft.About))
		}
	}
	out := []string{ui.L(ui.S(" With it: ", ui.Soft), ui.S(ui.Truncate(strings.Join(always, " · "), w-10), ui.Dim)).Render(w, nil)}
	var chips []ui.Line
	for i, f := range b.draft.Choosable() {
		box, st := "☐ ", ui.Soft
		if b.draft.Shares(f) {
			box, st = "☑ ", ui.Plain
		}
		chip := ui.L(ui.S(box+f.About, st))
		if b.focus == "facts" && i == min(b.row["facts"], len(b.draft.Choosable())-1) {
			chip = ui.L(ui.S(" "+box+f.About+" ", ui.FgS(ui.Bg).Background(ui.Blue).Bold(true)))
		} else {
			chip = append(ui.L(ui.Gap(1)), append(chip, ui.Gap(1))...)
		}
		chips = append(chips, chip)
	}
	line := ui.L(ui.Gap(1))
	for _, c := range chips { // as many to a line as fit
		if line.Width()+c.Width()+1 > w && len(line) > 1 {
			out = append(out, line.Render(w, nil))
			line = ui.L(ui.Gap(1))
		}
		line = append(append(line, c...), ui.Gap(1))
	}
	if len(chips) > 0 {
		out = append(out, line.Render(w, nil))
	}
	return out
}

// hints are the keys for what has them.
func (b *Box) hints() []ui.Hint {
	var hs []ui.Hint
	for _, h := range b.cur().hints {
		hs = append(hs, ui.Hint{Key: h.Key, Label: h.Desc})
	}
	return append(hs,
		ui.Hint{Key: ui.K.Feedback.Next.Label(), Label: "next"},
		ui.Hint{Key: ui.K.Write.Send.Label(), Label: "look it over"},
		ui.Hint{Key: ui.K.Nav.Cancel.Label(), Label: "keep for later"})
}

// reading is exactly what will be posted, to look over before it is.
func (b *Box) reading(m ui.Modal, w, h int) string {
	in := b.draft.Issue()
	m.Edge = ui.Yellow
	m.Title = ui.L(ui.S("👀 ", ui.Plain), ui.S("This is what will be posted", ui.Title), ui.S("  for anyone to see", ui.Dim))
	var lines []string
	lines = append(lines, ui.L(ui.S(in.Title, ui.Title)).Render(w-4, nil), "")
	for _, l := range wrapped(in.Body, w-4) {
		lines = append(lines, ui.L(ui.S(l, ui.Soft)).Render(w-4, nil))
	}
	b.page.SetLines(lines)
	b.page.Resize(max(3, min(len(lines), h-4-2-2-2)))
	where := fmt.Sprintf("on github.com/%s", Repo)
	if me := b.store.Me.Data.Login; me != "" {
		where += ", as @" + me
	}
	m.Body = append([]string{ui.L(ui.S(where, ui.Dim)).Render(w, nil), ""}, strings.Split(b.page.View(w), "\n")...)
	m.Keys = []ui.Hint{{Key: ui.K.Write.Send.Label(), Label: "send it"}, {Key: "j/k", Label: "scroll"}, {Key: ui.K.Nav.Cancel.Label(), Label: "back to it"}}
	return m.Render(b.w)
}

// sending is the water running while it's filed, then what became of it.
func (b *Box) sending(m ui.Modal, w, h int) string {
	m.Edge = b.send.Edge()
	m.Title = ui.L(ui.S("✎ ", ui.FgS(ui.Yellow)), ui.S("Feedback", ui.Title), ui.S("  "+ui.Truncate(b.posting, w-12), ui.Soft))
	var keys []ui.HelpItem
	switch {
	case b.send.Busy():
		keys = []ui.HelpItem{{Key: ui.K.Nav.Cancel.Label(), Desc: "close, and let it carry on"}}
	case b.send.Failed():
		keys = []ui.HelpItem{{Key: ui.K.Nav.Enter.Label(), Desc: "back to it"}, {Key: ui.K.Feedback.Browser.Label(), Desc: "fill it in on GitHub"},
			{Key: ui.K.App.CopyLink.Label(), Desc: "copy the error"}, {Key: ui.K.Nav.Cancel.Label(), Desc: "keep for later"}}
	case b.send.Since() < stillFor:
		keys = b.sentKeys()
	default:
		return b.thanks(m, w)
	}
	m.Body = b.send.Lines(w, h-4-2-6, float64(b.send.Since())/float64(stillFor), keys)
	return m.Render(b.w)
}

// thanks is once it's filed.
func (b *Box) thanks(m ui.Modal, w int) string {
	is := b.filed
	m.Edge = ui.Green
	m.Title = ui.L(ui.S("✓ ", ui.FgS(ui.Green).Bold(true)), ui.S(fmt.Sprintf("Filed #%d", is.Number), ui.Title), ui.S("  thank you!", ui.Soft))
	m.Body = []string{
		ui.L(ui.S(ui.Truncate(is.Title, w), ui.Plain)).Render(w, nil),
		ui.L(ui.Raw(ui.Hyperlink(ui.Truncate(is.URL, w), is.URL, ui.FgS(ui.Teal)))).Render(w, nil),
		"",
		ui.L(ui.S("When someone answers, it shows in your Updates.", ui.Dim)).Render(w, nil),
	}
	for _, k := range b.sentKeys() {
		m.Keys = append(m.Keys, ui.Hint{Key: k.Key, Label: k.Desc})
	}
	return m.Render(b.w)
}

func (b *Box) sentKeys() []ui.HelpItem {
	return []ui.HelpItem{{Key: ui.K.App.CopyLink.Label(), Desc: "copy the link"}, {Key: ui.K.App.Open.Label(), Desc: "open it"}, {Key: ui.K.Nav.Cancel.Label(), Desc: "close"}}
}

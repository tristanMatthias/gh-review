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

// views draw the box at each step.
var views = map[step]func(*Box) string{
	choosing: (*Box).cards,
	writing:  (*Box).writing,
	reading:  (*Box).reading,
	sending:  (*Box).sending,
	failed:   (*Box).failure,
	sent:     (*Box).thanks,
}

// View draws the box for a screen w×h.
func (b *Box) View() string { return views[b.step](b) }

// frame is the box, how wide it is inside, and how tall it may be.
func (b *Box) frame() (m ui.Modal, w, h int) {
	m = ui.Modal{Width: boxW, Edge: ui.Blue, Title: b.heading()}
	return m, m.Inner(b.w), max(8, b.h-2) // it's centred, a line off the top at least
}

// writing is the form.
func (b *Box) writing() string {
	m, w, h := b.frame()
	m.Body = b.form(w, h-4-2-2) // the border and padding, the title, the keys
	m.Keys = b.hints()
	return m.Render(b.w)
}

// heading is the title: what you're writing.
func (b *Box) heading() ui.Line {
	k := b.draft.Of()
	return ui.L(ui.S(k.Icon+" ", ui.Plain), ui.S(k.Heading, ui.Title))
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
		ui.Hint{Key: ui.K.Nav.Cancel.Label(), Label: "back"})
}

// readingTop is the lines of the box above the preview's text: its border
// and padding, its title and the gap under it, then the issue's title,
// where it goes and a gap.
const readingTop = 7

// reading is exactly what will be posted, as GitHub will show it, to look
// over before it is.
func (b *Box) reading() string {
	m, w, h := b.frame()
	in := b.draft.Issue()
	m.Edge = ui.Yellow
	m.Title = ui.L(ui.S("👀 ", ui.Plain), ui.S("This is what will be posted", ui.Title), ui.S("  for anyone to see", ui.Dim))
	b.page.SetTexts(b.preview.Lines(w-4), []ui.PlacedText{{View: b.preview}}) // less the pager's gutter and scrollbar
	b.page.Resize(max(3, min(len(b.page.Lines()), h-readingTop-5)))
	where := fmt.Sprintf("on github.com/%s", Repo)
	if me := b.store.Me.Data.Login; me != "" {
		where += ", as @" + me
	}
	m.Body = append([]string{
		ui.L(ui.S(ui.Truncate(in.Title, w), ui.Title)).Render(w, nil),
		ui.L(ui.S(where, ui.Dim)).Render(w, nil),
		"",
	}, strings.Split(b.page.View(w), "\n")...)
	m.Keys = []ui.Hint{{Key: ui.K.Write.Send.Label(), Label: "send it"}, {Key: "j/k", Label: "scroll"}}
	if b.page.HasParts() {
		m.Keys = append(m.Keys, ui.Hint{Key: ui.K.Nav.NextGroup.Label() + " " + ui.K.List.Fold.Label(), Label: "open the details"})
	}
	m.Keys = append(m.Keys, ui.Hint{Key: ui.K.Nav.Cancel.Label(), Label: "back to it"})
	return m.Render(b.w)
}

// sending is a spinner while it's filed.
func (b *Box) sending() string {
	m, w, _ := b.frame()
	m.Body = []string{
		ui.L(ui.S(ui.Truncate(b.posting, w), ui.Plain)).Render(w, nil),
		"",
		ui.Busy("Sending…").Render(w, nil),
	}
	m.Keys = []ui.Hint{{Key: ui.K.Nav.Cancel.Label(), Label: "close, and let it carry on"}}
	return m.Render(b.w)
}

// failure is all of why GitHub wouldn't take it, and what to do instead.
func (b *Box) failure() string {
	m, w, h := b.frame()
	m.Edge = ui.Red
	ui.ShowsError(b.err)
	var lines []string
	for _, l := range wrapped(strings.TrimSpace(b.err), w-4) { // less the pager's gutter and scrollbar
		lines = append(lines, ui.L(ui.S(l, ui.Plain)).Render(w-4, nil))
	}
	b.errPage.SetLines(lines)
	b.errPage.Resize(min(len(lines), max(4, h-4-2-2-2)))
	m.Body = append([]string{ui.L(ui.S("✗ That didn't work", ui.FgS(ui.Red).Bold(true))).Render(w, nil), ""},
		strings.Split(b.errPage.View(w), "\n")...)
	m.Keys = []ui.Hint{{Key: ui.K.Nav.Enter.Label(), Label: "edit"}, {Key: ui.K.Feedback.Browser.Label(), Label: "fill it in on GitHub"},
		{Key: ui.K.App.CopyLink.Label(), Label: "copy the error"}}
	if b.errPage.Percent() < 100 || b.errPage.Offset() > 0 {
		m.Keys = append(m.Keys, ui.Hint{Key: "j/k", Label: "scroll"})
	}
	m.Keys = append(m.Keys, ui.Hint{Key: ui.K.Nav.Cancel.Label(), Label: "keep for later"})
	return m.Render(b.w)
}

// thanks is once it's filed.
func (b *Box) thanks() string {
	m, w, _ := b.frame()
	is := b.filed
	m.Edge = ui.Green
	m.Title = ui.L(ui.S("✓ ", ui.FgS(ui.Green).Bold(true)), ui.S(fmt.Sprintf("Filed #%d", is.Number), ui.Title), ui.S("  thank you!", ui.Soft))
	m.Body = []string{
		ui.L(ui.S(ui.Truncate(is.Title, w), ui.Plain)).Render(w, nil),
		ui.L(ui.Raw(ui.Hyperlink(ui.Truncate(is.URL, w), is.URL, ui.FgS(ui.Teal)))).Render(w, nil),
		"",
		ui.L(ui.S("When someone answers, it shows in your Updates.", ui.Dim)).Render(w, nil),
	}
	m.Keys = []ui.Hint{{Key: ui.K.App.CopyLink.Label(), Label: "copy the link"}, {Key: ui.K.App.Open.Label(), Label: "open it"}, {Key: ui.K.Nav.Cancel.Label(), Label: "close"}}
	return m.Render(b.w)
}

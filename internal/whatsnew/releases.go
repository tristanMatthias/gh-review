package whatsnew

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/update"
)

// releases is every release, in a box: enter opens what's new in one.
type releases struct {
	all     []update.Release
	err     error
	loading bool
	opening string // the tag whose clips are being recorded
	on      string // the version that's running
	list    ui.List
}

const (
	releasesShown = 14
	releasesWidth = 92
)

var releasesTable = ui.Table[update.Release]{MinFlex: 20, Columns: []ui.Column[update.Release]{
	{Title: "VERSION", Width: 10, Cell: func(r update.Release) ui.Line { return ui.L(ui.S(r.Tag, ui.FgS(ui.Teal).Bold(true))) }},
	{Title: "RELEASED", Width: 12, Cell: func(r update.Release) ui.Line { return ui.L(ui.S(r.At.Local().Format("2 Jan 2006"), ui.Soft)) }},
	{Title: "", Width: 4, Shed: 1, Cell: func(r update.Release) ui.Line { return ui.Age(r.At) }},
	{Title: "WHAT'S NEW", Cell: func(r update.Release) ui.Line { return ui.L(ui.S(summary(r), ui.Plain)) }},
}}

func (l *releases) set(rs []update.Release, err error) {
	l.loading, l.all, l.err = false, rs, err
	l.list.Layout(len(rs), nil)
	for i, r := range rs {
		if r.Tag == l.on {
			l.list.Set(i)
		}
	}
}

// update takes a key: picked is the release to open, closed whether the box
// goes.
func (l *releases) update(k tea.KeyPressMsg) (picked *update.Release, closed bool) {
	switch {
	case ui.K.Showcase.Close.Matches(k), ui.K.Updates.Releases.Matches(k):
		return nil, true
	case l.opening != "" || l.list.Empty():
	case ui.K.Nav.Open.Matches(k):
		r := l.all[l.list.Cursor]
		l.opening = r.Tag
		return &r, false
	case ui.K.Nav.Down.Matches(k):
		l.list.Move(1)
	case ui.K.Nav.Up.Matches(k):
		l.list.Move(-1)
	case ui.K.Nav.HalfDown.Matches(k):
		l.list.Move(l.list.Page())
	case ui.K.Nav.HalfUp.Matches(k):
		l.list.Move(-l.list.Page())
	case ui.K.Nav.Top.Matches(k):
		l.list.Set(0)
	case ui.K.Nav.Bottom.Matches(k):
		l.list.Set(l.list.Len() - 1)
	}
	return nil, false
}

func (l *releases) view(w, h int) string {
	m := ui.Modal{Title: ui.L(ui.S("✦ Releases", ui.FgS(ui.Teal).Bold(true))), Sheen: true, Width: releasesWidth,
		Keys: []ui.Hint{{Key: "j/k", Label: "move"}, {Key: ui.K.Nav.Enter.Label(), Label: "what's new"}, {Key: ui.K.Showcase.Close.Label(), Label: "close"}}}
	inner := m.Inner(w)
	const mark = 2 // the bar down the side of the selected row
	tall := max(3, min(releasesShown, h-12))
	l.list.Resize(min(tall, max(1, l.list.Len())))
	rw := l.list.Inner(inner)
	ws := releasesTable.Widths(rw - mark)
	m.Body = []string{strings.Repeat(" ", mark) + releasesTable.Header(ws), ""}
	switch {
	case l.loading:
		m.Body = append(m.Body, releasesTable.Skeleton(ws, tall, 1)...)
	case l.err != nil:
		m.Body = append(m.Body, ui.Failed(l.err, inner))
	case l.list.Empty():
		m.Body = append(m.Body, ui.Empty("no releases yet", inner))
	default:
		m.Body = append(m.Body, strings.Split(l.list.View(inner, func(i int, sel bool) []string {
			r := l.all[i]
			bg, bar := ui.Selected(sel)
			return []string{ui.L(bar, ui.Gap(1)).Render(mark, bg) + releasesTable.Row(ws, r, bg)}
		}), "\n")...)
	}
	note := ui.L()
	switch {
	case l.opening != "":
		note = ui.Busy("opening " + l.opening)
	case l.on != "" && !l.loading:
		note = ui.L(ui.S("you're on "+l.on, ui.Dim))
	}
	m.Body = append(m.Body, "", note.Render(inner, nil))
	return m.Render(w)
}

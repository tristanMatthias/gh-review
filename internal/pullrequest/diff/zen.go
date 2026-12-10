package diff

import (
	"fmt"
	"path"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Zen mode is one file on an otherwise empty screen, and a quiet game of
// reading all of it. Changed lines you read score, times your flow, which
// grows as you read and is lost by skimming: there's nothing to win by
// going fast. Stopping to think costs nothing.

const (
	zenWidth      = 120 // the widest the code gets, so lines stay readable
	zenWidthSplit = 200

	flowMax  = 5    // the highest multiplier
	flowStep = 12.0 // lines read for each step of it
	pace     = 10.0 // changed lines a second that still count as reading
	paceRoom = 40.0 // lines in hand after a pause: a screenful at once is fine
	noteWins = 10   // points for a comment, times flow
)

type zen struct {
	on     bool
	opened ui.Folds // threads opened here: they start folded

	since  time.Time     // when this sitting began
	before time.Duration // in earlier ones

	hand   float64   // lines that may be read now without skimming
	last   time.Time // when hand was last topped up
	flow   float64   // lines read since it was last lost
	best   int       // the highest multiplier reached
	points int
	notes  int
	skims  int
	lost   bool     // flow was just lost
	finish bool     // the end card is up
	sea    ui.Ocean // behind it
}

func (z *zen) times() int { return min(flowMax, 1+int(z.flow/flowStep)) }

// score takes n newly read lines.
func (z *zen) score(n int) {
	now := ui.Now()
	z.hand = min(paceRoom, z.hand+now.Sub(z.last).Seconds()*pace)
	z.last = now
	if z.hand -= float64(n); z.hand < 0 {
		if !z.lost { // one long skim is one
			z.skims++
		}
		z.hand, z.flow, z.lost = 0, 0, true
		z.points += n
		return
	}
	z.lost = false
	z.flow += float64(n)
	z.best = max(z.best, z.times())
	z.points += n * z.times()
}

// note scores a comment: finding something is the point of reading.
func (z *zen) note() {
	if z.on {
		z.notes++
		z.points += noteWins * z.times()
	}
}

func (z *zen) spent() time.Duration { return z.before + ui.Now().Sub(z.since) }

// Zen is whether the diff is in zen mode, and has the screen to itself.
func (m *Model) Zen() bool { return m.zen.on }

// SetZen turns zen mode on or off, staying on the same line.
func (m *Model) SetZen(on bool) {
	z := &m.zen
	if z.on == on {
		return
	}
	now := ui.Now()
	if on {
		z.since, z.last, z.best = now, now, max(1, z.best)
		z.hand = paceRoom
		if z.opened == nil {
			z.opened = ui.Folds{}
		}
	} else {
		z.before = z.spent()
		m.saveReading(true)
	}
	var at *row
	if r := m.cur(); r != nil {
		c := *r
		at = &c
	}
	z.on, z.finish, z.lost = on, false, false
	m.inTree, m.visual = false, -1
	m.folds++ // threads fold differently: lay it out again
	m.ensure()
	if at == nil {
		return
	}
	for i, r := range m.rows {
		same := r.kind == at.kind && r.old == at.old && r.new == at.new
		if at.kind == rowBlock {
			same = r.kind == rowBlock && r.draft == at.draft && r.thread != nil == (at.thread != nil) && (r.thread == nil || r.thread.ID == at.thread.ID)
		}
		if same {
			m.moveTo(i)
			m.keep(i)
			return
		}
	}
}

// track marks what a key moved over read. Moving further than a screen is
// a jump, not reading: only where it lands counts.
func (m *Model) track(file, from int, msg tea.KeyPressMsg) {
	if len(m.rows) == 0 || m.inTree || m.file != file {
		return
	}
	to := m.scroll.Cursor
	if to == from && !ui.K.Nav.Down.Matches(msg) && !ui.K.Nav.HalfDown.Matches(msg) {
		return
	}
	if abs(to-from) > m.paneH() {
		from = to
	}
	n := m.readRows(from, to)
	if n == 0 {
		return
	}
	if m.zen.on {
		m.zen.score(n)
		if m.allRead() {
			m.moved, m.marked = ui.Now(), false
		}
	}
	m.saveReading(false)
}

// allRead is whether every changed line of the file has been read.
func (m *Model) allRead() bool {
	f := m.s.Files[m.file]
	return m.reading(f).count() == m.lines(f).n
}

// nextLeft moves to the next file not viewed yet, going round to the
// start; false if there's none.
func (m *Model) nextLeft() bool {
	o := m.order()
	at := 0
	for i, f := range o {
		if f == m.file {
			at = i
		}
	}
	for d := 1; d < len(o); d++ {
		if f := o[(at+d)%len(o)]; !m.viewed(f) {
			m.selectFile(f)
			return true
		}
	}
	return false
}

// ---- view ----

// zenView is the file, centred, between its name and the progress bar.
func (m *Model) zenView() *lipgloss.Layer {
	root := ui.Canvas(m.h)
	switch {
	case m.zen.finish:
		return m.zenFinish(root)
	case m.inTree:
		return m.zenTree(root)
	}
	return m.zenFile(root)
}

// zenTree is the file list as a drawer over the dimmed file.
func (m *Model) zenTree(root *lipgloss.Layer) *lipgloss.Layer {
	w := min(m.w, max(32, min(46, m.w/3)))
	root.AddLayers(lipgloss.NewLayer(ui.Dimmed(m.zenFile(ui.Canvas(m.h)), m.w, m.h)).ID(ui.Zone("shade", 0)))
	head := ui.Spread(ui.L(ui.S(" Files", ui.Title)), ui.L(ui.S(fmt.Sprintf("%d/%d viewed ", m.viewedCount(), len(m.s.Files)), ui.Dim)), w, nil)
	switch {
	case m.promptKind != "":
		head = ui.FitLines([]string{m.promptLine(w)}, w, 1)
	case m.filter != "":
		head = ui.Spread(ui.L(ui.S(" files: ", ui.Dim), ui.S(m.filter, ui.Soft)), ui.L(ui.S(ui.K.Nav.Cancel.Label()+" clears ", ui.Dim)), w, nil)
	}
	keys := ui.HelpLine([]ui.HelpItem{{Key: ui.K.List.Search.Label(), Desc: "find"}, {Key: ui.K.Diff.HideViewed.Label(), Desc: "hide viewed"}, {Key: ui.K.Diff.Tree.Label(), Desc: "close"}}, w-1)
	gap := ui.L().Render(w, nil)
	root.AddLayers(
		lipgloss.NewLayer(ui.FitLines([]string{head, gap}, w, zenTop)).Z(1).ID(ui.Zone("drawer", 0)),
		lipgloss.NewLayer(m.renderTree(w)).Y(zenTop).Z(1).ID(ui.Zone("tree", 0)),
		lipgloss.NewLayer(ui.FitLines([]string{gap, append(ui.L(ui.Gap(1)), keys...).Render(w, nil)}, w, 2)).Y(m.h-2).Z(1).ID(ui.Zone("drawer", 0)),
		lipgloss.NewLayer(ui.Divider(m.h)).X(w).Z(1))
	return root
}

func (m *Model) zenFile(root *lipgloss.Layer) *lipgloss.Layer {
	w := m.diffW()
	x := (m.w - w) / 2
	root.AddLayers(lipgloss.NewLayer(m.zenHeader(w)).X(x))
	var lines []string
	from, to := m.code().Visible()
	for i := from; i < to; i++ {
		lines = append(lines, m.renderRow(i, w))
	}
	root.AddLayers(lipgloss.NewLayer(ui.FitLines(lines, w, m.paneH())).X(x).Y(zenTop).ID(ui.Zone("diff", 0)))
	done, total := m.Progress()
	root.AddLayers(lipgloss.NewLayer(m.Bar().Render(w)).X(x).Y(m.h - 2))
	foot := m.zenFoot(w, done, total)
	if !m.inTree && m.promptKind != "" || m.status() != "" {
		foot = m.promptLine(w)
	}
	return root.AddLayers(lipgloss.NewLayer(foot).X(x).Y(m.h - 1))
}

// zenTop and zenChrome are the lines above the code, and all that aren't it.
const zenTop, zenChrome = 2, 4

func (m *Model) zenHeader(w int) string {
	f := m.s.Files[m.file]
	add, del := stats(f)
	dir, base := path.Split(pathOf(f))
	l := append(ui.L(ui.Gap(1), ui.S(dir, ui.Dim), ui.S(base+"  ", ui.Title)), ui.Diffstat(add, del)...)
	var r ui.Line
	if m.visual >= 0 {
		r = append(r, ui.S("range  ", ui.FgS(ui.Magenta)))
	}
	if n := len(m.s.Drafts); n > 0 {
		r = append(r, ui.S(fmt.Sprintf("✎ %d  ", n), ui.FgS(ui.Yellow)))
	}
	if m.viewed(m.file) {
		r = append(r, ui.S("✓ viewed  ", ui.FgS(ui.Green)))
	}
	r = append(r, ui.S(fmt.Sprintf("%d of %s ", m.place1(), ui.Plural(len(m.s.Files), "file")), ui.Dim))
	return ui.Spread(l, r, w, nil)
}

// place1 is the file's place in the list, from 1.
func (m *Model) place1() int {
	for i, f := range m.order() {
		if f == m.file {
			return i + 1
		}
	}
	return 1
}

func (m *Model) zenFoot(w, done, total int) string {
	f := m.s.Files[m.file]
	z := &m.zen
	var l ui.Line
	switch n := m.lines(f).n; {
	case m.viewed(m.file):
		l = ui.L(ui.S(" "+ui.K.Diff.NextUnviewed.Label(), ui.Accent), ui.S(" next file", ui.Dim))
	case m.allRead():
		l = ui.L(ui.S(" ✓ all read  ", ui.FgS(ui.Green)), ui.S(ui.K.Diff.FileViewed.Label(), ui.Accent), ui.S(" done with this file", ui.Dim))
	default:
		l = ui.L(ui.S(fmt.Sprintf(" %d of %s", m.reading(f).count(), ui.Plural(n, "line")), ui.Dim))
	}
	var r ui.Line
	if total > 0 {
		r = append(r, ui.S(fmt.Sprintf("%d%%", done*100/total), ui.Dim))
	}
	switch t := z.times(); {
	case z.lost:
		r = append(r, ui.S("   skimming, flow back to ×1", ui.Dim))
	case t > 1:
		r = append(r, ui.S(fmt.Sprintf("   flow ×%d", t), ui.FgS(ui.Teal)))
	}
	r = append(r, ui.S(fmt.Sprintf("   %d ", z.points), ui.Soft))
	return ui.Spread(l, r, w, nil)
}

// zenFinish is the end card, over a calm sea.
func (m *Model) zenFinish(root *lipgloss.Layer) *lipgloss.Layer {
	z := &m.zen
	z.sea.On, z.sea.Strength = true, seaStrength
	if sea := z.sea.View(m.w, m.h); sea != "" {
		root.AddLayers(lipgloss.NewLayer(sea))
	}
	read, total := 0, 0
	for _, f := range m.s.Files {
		read += m.reading(f).count()
		total += m.lines(f).n
	}
	skims := "never skimmed"
	if z.skims > 0 {
		skims = "skimmed " + map[bool]string{true: "once", false: fmt.Sprintf("%d times", z.skims)}[z.skims == 1]
	}
	lines := "every changed line read"
	if read < total {
		lines = fmt.Sprintf("%d of %s read", read, ui.Plural(total, "changed line"))
	}
	card := ui.Modal{Edge: ui.EdgeGreen, Width: 46,
		Title: ui.L(ui.S("That's all of it", ui.Title)),
		Keys:  []ui.Hint{{Key: ui.K.PR.Submit.Label(), Label: "submit review"}, {Key: ui.K.Nav.Cancel.Label(), Label: "leave zen"}}}
	in := card.Inner(m.w)
	for _, s := range []struct {
		won  bool
		text string
	}{{true, "every file viewed"}, {read >= total, lines}, {z.skims == 0, skims}} {
		star := ui.S("☆ ", ui.Dim)
		if s.won {
			star = ui.S("★ ", ui.FgS(ui.Yellow))
		}
		card.Body = append(card.Body, ui.L(star, ui.S(s.text, ui.Soft)).Render(in, nil))
	}
	took := "under a minute"
	if d := int(z.spent().Minutes()); d > 0 {
		took = ui.Plural(d, "minute")
	}
	card.Body = append(card.Body, "",
		ui.L(ui.S(ui.Plural(z.points, "point"), ui.FgS(ui.Teal)), ui.S(fmt.Sprintf(" · best flow ×%d", z.best), ui.Dim)).Render(in, nil),
		ui.L(ui.S(took+" · "+ui.Plural(z.notes, "comment"), ui.Dim)).Render(in, nil))
	return root.AddLayers(ui.Center(card.Render(m.w), m.w, m.h, 5, "zen"))
}

// seaStrength keeps the sea behind the end card faint.
const seaStrength = 0.35

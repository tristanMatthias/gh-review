// Package activity is your todo list: every comment on the pull requests
// you wrote or review, grouped by pull request, each one to do, viewed (👀)
// or done. The marks are GitHub's own: a 👀 reaction for viewed; for done,
// a resolved review thread, or a 👍 on anything that can't be resolved. So
// the list is the same on every machine, and your teammates see where you
// are.
package activity

import (
	"cmp"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest"
	statedir "github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

const refreshEvery = 2 * time.Minute

type (
	loadedMsg struct {
		acts []gh.Activity
		me   string
		err  error
	}
	tickMsg    struct{}
	changedMsg struct{ text string }
	// failedMsg undoes a mark GitHub refused.
	failedMsg struct {
		err  error
		undo func()
	}
)

// status is where a comment stands on your list.
type status int

const (
	todo status = iota
	viewed
	done
)

// item is one comment, review or thread comment on the list.
type item struct {
	gh.Activity
	why    *reason
	reply  bool // a reply in a thread, nested under its first comment
	mine   bool // you wrote it: nothing to do
	status status
}

// statusOf reads a comment's marks: done when you wrote it, its thread is
// resolved or you gave it a 👍; viewed when you gave it a 👀.
func statusOf(a gh.Activity, me string) status {
	switch {
	case a.Author == me, a.Thread != nil && a.Thread.IsResolved, a.Mine.Has(gh.ReactThumbsUp):
		return done
	case a.Mine.Has(gh.ReactEyes):
		return viewed
	}
	return todo
}

// group is a pull request and its comments, in conversation order.
type group struct {
	pr     gh.PullRequest
	items  []item
	latest time.Time // its newest comment still on your list
}

// row is a line of the list: a pull request (item -1) or one of its items.
type row struct {
	group, item int
	context     bool // done, but shown so the replies under it make sense
}

type Model struct {
	gh       *gh.Client
	acts     []gh.Activity
	me       string
	groups   []group
	rows     []row
	folded   map[string]bool // pull request ID → its comments are hidden
	showDone bool
	scroll   ui.Scroll
	loading  bool
	err      error
	spin     spinner.Model
	w, h     int
}

// Remembered across runs.
var showDoneSetting = statedir.Setting[bool]{Key: "activity.showDone"}

func New(c *gh.Client) *Model {
	return &Model{gh: c, loading: true, folded: map[string]bool{}, showDone: showDoneSetting.Get(false),
		spin: spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(ui.FgS(ui.Blue)))}
}

var keys = ui.Keymap[*Model]{
	{Keys: []string{"j", "down"}, Label: "j/k", Help: "move", Icon: "↕️", Doc: "Moves through the list, pull requests and comments alike.", Do: func(m *Model) tea.Cmd { m.move(1); return nil }},
	{Keys: []string{"k", "up"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-1); return nil }},
	{Keys: []string{"ctrl+d", "pgdown"}, Label: "^d/^u", Help: "half page", Icon: "⏬", Doc: "Moves half a screen at a time. `ctrl+u` goes back up.", Hidden: true, Do: func(m *Model) tea.Cmd { m.move(m.listRows() / 2); return nil }},
	{Keys: []string{"ctrl+u", "pgup"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-m.listRows() / 2); return nil }},
	{Keys: []string{"g", "home"}, Label: "g/G", Help: "top / bottom", Icon: "⏫", Doc: "Jumps to the top or the bottom of the list.", Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-1 << 20); return nil }},
	{Keys: []string{"G", "end"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(1 << 20); return nil }},
	{Keys: []string{"]"}, Label: "]/[", Help: "next PR", Icon: "⏭️", Hidden: true, Doc: "Jumps to the next pull request in the list. `[` goes back.", Do: func(m *Model) tea.Cmd { m.nextGroup(1); return nil }},
	{Keys: []string{"["}, Hidden: true, Do: func(m *Model) tea.Cmd { m.nextGroup(-1); return nil }},
	{Keys: []string{"v"}, Help: "viewed", Icon: "👀", When: (*Model).hasSelection, Do: (*Model).toggleViewed, Shot: "activity-viewed",
		Doc: "Marks the comment viewed: you've read it but haven't dealt with it yet. It's a 👀 reaction on GitHub, so the author sees it too, and it's how gh-review remembers. Press `v` again to take it back. On a pull request's line, it marks all its comments."},
	{Keys: []string{"x"}, Help: "done", Icon: "✅", When: (*Model).hasSelection, Do: (*Model).toggleDone, Shot: "activity-done",
		Featured: "Every comment on your PRs as a todo list: 👀 when you've read it, done when it's dealt with.",
		Doc:      "Marks the comment done and takes it off the list. A review comment's thread is resolved, as on github.com; anything else that can't be resolved, like a comment on the pull request, gets a 👍. Press `x` again to undo it. On a pull request's line, it marks all its comments. A new reply puts the conversation back on your list."},
	{Keys: []string{"H"}, Help: "show done", Icon: "🙈", Shot: "activity-show-done", Do: func(m *Model) tea.Cmd {
		m.showDone = !m.showDone
		showDoneSetting.Set(m.showDone)
		m.layout()
		return ui.Toast(map[bool]string{true: "showing done", false: "done hidden"}[m.showDone])
	}, Doc: "Shows what's done as well, greyed out, or hides it again. gh-review remembers this choice."},
	{Keys: []string{"space", "z"}, Help: "fold", Icon: "📁", When: (*Model).hasSelection, Do: (*Model).toggleFold, Doc: "Folds a pull request's comments away under its line, or unfolds them."},
	{Keys: []string{"enter", "l"}, Help: "open", Icon: "📂", Label: "⏎", When: (*Model).hasSelection, Do: (*Model).open, Shot: "activity-open",
		Doc: "Opens the pull request, with the [conversation](@pullrequest/conversation) scrolled to the comment."},
	{Keys: []string{"r"}, Help: "reply", Icon: "↩️", When: (*Model).onItem, Do: (*Model).reply, Shot: "activity-reply", Featured: "Answer a comment straight from your list, without opening anything.", ShotType: "Thanks, that looks right to me.",
		Doc: "Replies without leaving the list: in the thread for review comments, on the pull request otherwise. `ctrl+s` posts."},
	{Keys: []string{"o"}, Help: "browser", Icon: "🌐", Doc: "Opens the comment, or the pull request, on github.com.", When: (*Model).hasSelection, Do: func(m *Model) tea.Cmd { u, _ := m.Link(); return browse(u) }},
	{Keys: []string{"R"}, Help: "refresh", Icon: "🔄", Doc: "Reloads the list now. It also refreshes by itself every couple of minutes.", Do: (*Model).load},
	{Keys: []string{"q"}, Help: "quit", Icon: "🚪", Doc: "Quits gh-review.", Do: func(*Model) tea.Cmd { return tea.Quit }},
}

func browse(u string) tea.Cmd {
	return func() tea.Msg {
		if err := gh.OpenInBrowser(u); err != nil {
			return ui.ToastMsg{Text: err.Error(), Err: true}
		}
		return nil
	}
}

// ---- lifecycle ----

func (m *Model) Init() tea.Cmd { return m.load() }

func (m *Model) load() tea.Cmd {
	m.loading = true
	return tea.Batch(m.spin.Tick, func() tea.Msg {
		me, _ := m.gh.Viewer()
		acts, err := m.gh.Activity()
		return loadedMsg{acts, me, err}
	})
}

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case loadedMsg:
		m.loading, m.err = false, msg.err
		if msg.err == nil {
			m.acts, m.me = msg.acts, msg.me
			m.build()
		}
		return tea.Tick(refreshEvery, func(time.Time) tea.Msg { return tickMsg{} })
	case tickMsg:
		return m.load()
	case changedMsg:
		return ui.Toast("✓ " + msg.text)
	case failedMsg:
		msg.undo()
		m.rebuild()
		return ui.Fail(msg.err)
	case spinner.TickMsg:
		if !m.loading {
			return nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return cmd
	case tea.KeyPressMsg:
		cmd, _ := keys.Handle(m, msg)
		return cmd
	case ui.ClickMsg:
		if msg.Kind == "afeed" {
			m.scroll.Set(m.scroll.Offset+msg.Y, len(m.rows), m.listRows())
			if msg.Double {
				return m.open()
			}
		}
	case ui.WheelMsg:
		m.scroll.Wheel(msg.Delta, len(m.rows), m.listRows())
		m.scroll.Cursor = max(m.scroll.Offset, min(m.scroll.Cursor, m.scroll.Offset+m.listRows()-1))
	}
	return nil
}

// ---- state ----

// build groups the activity by pull request: threads in the order they
// started, each followed by its replies.
func (m *Model) build() {
	ctx := newContext(m.me, m.acts)
	byPR := map[string]*group{}
	var order []string
	for _, a := range m.acts {
		g := byPR[a.PR.ID]
		if g == nil {
			g = &group{pr: a.PR}
			byPR[a.PR.ID] = g
			order = append(order, a.PR.ID)
		}
		g.items = append(g.items, item{Activity: a, why: why(ctx, a), reply: a.Thread != nil && a.Index > 0, mine: a.Author == m.me})
	}
	m.groups = m.groups[:0]
	for _, id := range order {
		g := byPR[id]
		start := func(it item) time.Time { // when its conversation began
			if it.Thread != nil && len(it.Thread.Comments) > 0 {
				return it.Thread.Comments[0].CreatedAt
			}
			return it.At
		}
		slices.SortStableFunc(g.items, func(a, b item) int {
			return cmp.Or(start(a).Compare(start(b)), strings.Compare(threadID(a), threadID(b)), a.At.Compare(b.At))
		})
		m.groups = append(m.groups, *g)
	}
	m.rebuild()
}

func threadID(it item) string {
	if it.Thread != nil {
		return it.Thread.ID
	}
	return it.ID
}

// rebuild works out each item's status again (after a mark) and the rows.
func (m *Model) rebuild() {
	for gi := range m.groups {
		g := &m.groups[gi]
		g.latest = time.Time{}
		for i := range g.items {
			it := &g.items[i]
			it.status = statusOf(it.Activity, m.me)
			if it.status != done && it.At.After(g.latest) {
				g.latest = it.At
			}
		}
	}
	slices.SortStableFunc(m.groups, func(a, b group) int { // the most recent comment still on your list first
		return cmp.Or(b.latest.Compare(a.latest), b.pr.UpdatedAt.Compare(a.pr.UpdatedAt))
	})
	m.layout()
}

// layout is the rows shown: each pull request with something on your list
// (or anything, with done shown), then its comments unless it's folded.
func (m *Model) layout() {
	keep, was := m.curKey(), m.scroll.Cursor
	m.rows = m.rows[:0]
	for gi, g := range m.groups {
		var rows []row
		for i, it := range g.items {
			if it.status == done && !m.showDone {
				continue
			}
			if it.reply { // a reply needs its thread's first comment above it
				root := slices.IndexFunc(g.items, func(x item) bool { return x.Thread != nil && x.Thread.ID == it.Thread.ID && !x.reply })
				if root >= 0 && !slices.ContainsFunc(rows, func(r row) bool { return r.item == root }) {
					rows = append(rows, row{group: gi, item: root, context: true})
				}
			}
			rows = append(rows, row{group: gi, item: i})
		}
		if len(rows) == 0 && !m.showDone {
			continue
		}
		m.rows = append(m.rows, row{group: gi, item: -1})
		if !m.folded[g.pr.ID] {
			m.rows = append(m.rows, rows...)
		}
	}
	cursor := min(was, max(0, len(m.rows)-1)) // gone (say, done): the one that took its place
	for i, r := range m.rows {
		if m.keyOf(r) == keep {
			cursor = i
		}
	}
	m.scroll.Set(cursor, len(m.rows), m.listRows())
}

func (m *Model) keyOf(r row) string {
	if r.item < 0 {
		return m.groups[r.group].pr.ID
	}
	return m.groups[r.group].items[r.item].ID
}

func (m *Model) curKey() string {
	if !m.hasSelection() {
		return ""
	}
	return m.keyOf(m.rows[m.scroll.Cursor])
}

func (m *Model) move(d int)         { m.scroll.Move(d, len(m.rows), m.listRows()) }
func (m *Model) hasSelection() bool { return m.scroll.Cursor < len(m.rows) }
func (m *Model) cur() row           { return m.rows[m.scroll.Cursor] }
func (m *Model) onItem() bool       { return m.hasSelection() && m.cur().item >= 0 }

func (m *Model) curItem() *item {
	r := m.cur()
	return &m.groups[r.group].items[r.item]
}

func (m *Model) nextGroup(d int) {
	for i := m.scroll.Cursor + d; i >= 0 && i < len(m.rows); i += d {
		if m.rows[i].item < 0 {
			m.scroll.Set(i, len(m.rows), m.listRows())
			return
		}
	}
}

func (m *Model) toggleFold() tea.Cmd {
	id := m.groups[m.cur().group].pr.ID
	m.folded[id] = !m.folded[id]
	m.layout()
	if m.folded[id] { // the cursor stays on the pull request
		for i, r := range m.rows {
			if r.item < 0 && m.groups[r.group].pr.ID == id {
				m.scroll.Set(i, len(m.rows), m.listRows())
			}
		}
	}
	return nil
}

// Badge is the count on the page tab: comments you haven't looked at yet.
func (m *Model) Badge() string {
	n := 0
	for _, g := range m.groups {
		for _, it := range g.items {
			if it.status == todo {
				n++
			}
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// ---- marks ----

// targets is what a mark applies to: the selected comment, or on a pull
// request's line, its comments that aren't yet at least where to.
func (m *Model) targets(least status) []*item {
	r := m.cur()
	g := &m.groups[r.group]
	if r.item >= 0 {
		return []*item{&g.items[r.item]}
	}
	var out []*item
	for i := range g.items {
		if it := &g.items[i]; !it.mine && it.status < least {
			out = append(out, it)
		}
	}
	return out
}

// toggleViewed adds or removes your 👀.
func (m *Model) toggleViewed() tea.Cmd {
	ts := m.targets(viewed)
	if len(ts) == 1 && ts[0].mine {
		return ui.Toast("that's your own comment")
	}
	if len(ts) == 0 {
		return ui.Toast("nothing left to view here")
	}
	on := !ts[0].Mine.Has(gh.ReactEyes)
	var cmds []tea.Cmd
	for _, it := range ts {
		if it.mine {
			continue
		}
		cmds = append(cmds, m.react(it, gh.ReactEyes, on))
	}
	m.rebuild()
	return tea.Batch(append(cmds, ui.Toast(map[bool]string{true: "👀 viewed", false: "no longer viewed"}[on]))...)
}

// toggleDone resolves review threads and gives other comments a 👍, or
// undoes either.
func (m *Model) toggleDone() tea.Cmd {
	ts := m.targets(done)
	if len(ts) == 1 && ts[0].mine && ts[0].Thread == nil {
		return ui.Toast("that's your own comment")
	}
	if len(ts) == 0 {
		return ui.Toast("all done here")
	}
	on := ts[0].status != done
	var cmds []tea.Cmd
	resolved := map[string]bool{}
	for _, it := range ts {
		switch {
		case it.mine:
		case it.Thread != nil:
			if t := it.Thread; !resolved[t.ID] && t.IsResolved != on {
				resolved[t.ID] = true
				cmds = append(cmds, m.resolve(t, on))
			}
		default:
			cmds = append(cmds, m.react(it, gh.ReactThumbsUp, on))
		}
	}
	m.rebuild()
	return tea.Batch(append(cmds, ui.Toast(map[bool]string{true: "✓ done", false: "back on your list"}[on]))...)
}

// react changes a reaction here at once, and on GitHub in the background.
func (m *Model) react(it *item, r gh.Reaction, on bool) tea.Cmd {
	set := func(it *item, on bool) {
		it.Mine = slices.DeleteFunc(slices.Clone(it.Mine), func(x gh.Reaction) bool { return x == r })
		if on {
			it.Mine = append(it.Mine, r)
		}
	}
	if it.Mine.Has(r) == on {
		return nil
	}
	set(it, on)
	id := it.ID
	return func() tea.Msg {
		if err := m.gh.React(id, r, on); err != nil {
			return failedMsg{err, func() {
				if x := m.find(id); x != nil {
					set(x, !on)
				}
			}}
		}
		return nil
	}
}

// resolve resolves or reopens a review thread, here at once and on GitHub
// in the background.
func (m *Model) resolve(t *gh.Thread, on bool) tea.Cmd {
	t.IsResolved = on
	id := t.ID
	return func() tea.Msg {
		if err := m.gh.SetResolved(id, on); err != nil {
			return failedMsg{err, func() { t.IsResolved = !on }}
		}
		return nil
	}
}

func (m *Model) find(id string) *item {
	for gi := range m.groups {
		for i := range m.groups[gi].items {
			if m.groups[gi].items[i].ID == id {
				return &m.groups[gi].items[i]
			}
		}
	}
	return nil
}

// ---- actions ----

// open shows the PR, scrolled to this comment.
func (m *Model) open() tea.Cmd {
	r := m.cur()
	if r.item < 0 {
		return ui.Push(pullrequest.New(m.gh, m.groups[r.group].pr))
	}
	e := m.curItem()
	key := e.ID
	switch {
	case e.Thread != nil:
		key = e.Thread.ID
	case e.Kind == gh.ActReview:
		key = "review:" + e.ID
	}
	return ui.Push(pullrequest.New(m.gh, e.PR).FocusComment(key, e.ID))
}

func (m *Model) reply() tea.Cmd {
	e := *m.curItem()
	cw := ui.ComposerInner(m.w)
	ctx := []string{ui.BylineIn(e.Author, e.At, e.why.Color).Render(cw, nil)}
	for _, l := range ui.Clamp(ui.Excerpt(e.Body), cw-2, 4) {
		ctx = append(ctx, ui.FgS(ui.Border).Render("│ ")+ui.Soft.Render(l))
	}
	where := fmt.Sprintf("%s#%d", e.PR.Repo, e.PR.Number)
	if t := e.Thread; t != nil {
		return ui.Compose(ui.ComposeRequest{
			Title:   fmt.Sprintf("Reply on %s · %s:%d", where, t.Path, t.Line),
			Context: ctx,
			Actions: []ui.ComposeAction{{Key: "ctrl+s", Label: "reply", Do: func(b string) tea.Cmd {
				return m.write("reply posted", func() error { return m.gh.Reply(t.ID, b) })
			}}},
		})
	}
	// top-level comments aren't threaded on GitHub: reply by quoting
	var quote strings.Builder
	quote.WriteString("> @" + e.Author + " wrote:\n")
	for _, l := range strings.Split(strings.TrimSpace(e.Body), "\n") {
		quote.WriteString("> " + l + "\n")
	}
	return ui.Compose(ui.ComposeRequest{
		Title:   "Reply on " + where,
		Initial: quote.String() + "\n",
		Actions: []ui.ComposeAction{{Key: "ctrl+s", Label: "comment", Do: func(b string) tea.Cmd {
			return m.write("comment posted", func() error { return m.gh.Comment(e.PR.ID, b) })
		}}},
	})
}

// write runs a write, then reloads: a reply is new activity.
func (m *Model) write(done string, f func() error) tea.Cmd {
	return func() tea.Msg {
		if err := f(); err != nil {
			return ui.ToastMsg{Text: err.Error(), Err: true}
		}
		return changedMsg{done}
	}
}

// ---- view ----

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h }
func (m *Model) Crumb() string    { return "activity" }

// Shots: the list itself, then the tagged keys.
func (m *Model) Shots() []ui.Shot {
	return append([]ui.Shot{{Name: "activity", Title: "To do", Icon: "📋", Pkg: ui.PkgOf(m),
		Featured: "Every comment on your PRs as one todo list, grouped by pull request.",
		Doc:      "Every comment, review and review-thread reply on the pull requests you wrote or review, grouped under its pull request, the most recent first. Replies sit under the comment that started their thread. Each is ○ to do, 👀 viewed or ✓ done; done ones are hidden until you press `H`."}},
		keys.Shots(m)...)
}

func (m *Model) Typing() bool           { return false }
func (m *Model) Help() []ui.HelpSection { return []ui.HelpSection{keys.Section(m, "Activity")} }

func (m *Model) listTop() int  { return 1 }
func (m *Model) listRows() int { return max(1, m.h-m.listTop()) }

func (m *Model) View() *lipgloss.Layer {
	root := lipgloss.NewLayer(strings.Repeat("\n", max(0, m.h-1)))
	w := m.w - 2
	root.AddLayers(lipgloss.NewLayer(m.summary(w)).X(1))
	var lines []string
	switch {
	case m.err != nil:
		lines = append(lines, ui.L(ui.S("  ✗ "+m.err.Error(), ui.FgS(ui.Red))).Render(w, nil))
	case m.loading && len(m.groups) == 0:
		lines = append(lines, ui.L(ui.S("  "+m.spin.View()+" ", lipgloss.NewStyle()), ui.S("gathering the comments on your pull requests…", ui.Dim)).Render(w, nil))
	case len(m.rows) == 0:
		lines = append(lines, "", ui.L(ui.S("  all done ✨  nothing on your list", ui.Dim)).Render(w, nil))
	}
	from, to := m.scroll.Window(len(m.rows), m.listRows())
	for i := from; i < to; i++ {
		lines = append(lines, m.line(m.rows[i], i == m.scroll.Cursor, w))
	}
	return root.AddLayers(lipgloss.NewLayer(ui.FitLines(lines, w, m.h-m.listTop())).X(1).Y(m.listTop()).ID(ui.Zone("afeed", 0)))
}

// summary is the line above the list: how much is left.
func (m *Model) summary(w int) string {
	var n [3]int
	for _, g := range m.groups {
		for _, it := range g.items {
			if !it.mine {
				n[it.status]++
			}
		}
	}
	l := ui.L(ui.S(fmt.Sprintf(" %d to do", n[todo]), ui.Bold), ui.S(fmt.Sprintf(" · %d viewed", n[viewed]), ui.Soft), ui.S(fmt.Sprintf(" · %d done", n[done]), ui.Dim))
	right := ui.L(ui.S(map[bool]string{true: "showing done (H) ", false: "done hidden (H) "}[m.showDone], ui.Dim))
	if m.loading && len(m.groups) > 0 {
		right = append(ui.L(ui.S(m.spin.View()+" refreshing  ", ui.Dim)), right...)
	}
	return ui.Spread(l, right, w, nil)
}

var marks = map[status]ui.Seg{
	todo:   ui.S("○ ", ui.FgS(ui.Blue)),
	viewed: ui.S("👀", lipgloss.NewStyle()),
	done:   ui.S("✓ ", ui.FgS(ui.Green)),
}

func (m *Model) line(r row, selected bool, w int) string {
	var bg color.Color
	bar := ui.S(" ", lipgloss.NewStyle())
	if selected {
		bg, bar = ui.BgSelect, ui.S("▌", ui.FgS(ui.Blue))
	}
	g := m.groups[r.group]
	if r.item < 0 {
		return m.prLine(g, bar, bg, w)
	}
	it := g.items[r.item]
	dim := it.status == done || r.context
	text := ui.Soft
	if dim {
		text = ui.Dim
	}
	indent := "   "
	if it.reply {
		indent = "     └ "
	}
	mark := marks[it.status]
	if it.mine {
		mark = ui.S("· ", ui.Dim)
	}
	who := ui.FgS(it.why.Color).Bold(true)
	if dim {
		who = ui.Dim.Bold(true)
	}
	l := ui.L(bar, ui.S(indent, lipgloss.NewStyle()), mark, ui.S(" "+kindEmoji(it.Activity)+" ", lipgloss.NewStyle()), ui.S("@"+it.Author, who))
	if it.why.Label != "" && !it.mine {
		l = append(l, ui.S(" "+it.why.Label, ui.Dim))
	}
	l = append(l, ui.S("  ", lipgloss.NewStyle()))
	if t := it.Thread; t != nil && !it.reply {
		l = append(l, ui.S(fmt.Sprintf("%s:%d ", t.Path[strings.LastIndex(t.Path, "/")+1:], t.Line), ui.FgS(ui.Teal)))
	}
	body := ui.Excerpt(it.Body)
	if body == "" && it.Kind == gh.ActReview {
		body = ui.Lookup(ui.ReviewBadges, it.Review).Label
	}
	l = append(l, ui.S(strings.Join(strings.Fields(body), " "), text))
	return ui.Spread(l, ui.L(ui.S(" "+ui.Ago(it.At)+" ", ui.Dim)), w, bg)
}

func (m *Model) prLine(g group, bar ui.Seg, bg color.Color, w int) string {
	fold := "▾ "
	if m.folded[g.pr.ID] {
		fold = "▸ "
	}
	var n [3]int
	for _, it := range g.items {
		if !it.mine {
			n[it.status]++
		}
	}
	l := ui.L(bar, ui.S(fold, ui.Dim), ui.S(fmt.Sprintf("%s#%d", shortRepo(g.pr.Repo), g.pr.Number), ui.FgS(ui.Cyan).Bold(true)),
		ui.S(" "+g.pr.Title, ui.Title))
	if g.pr.Author == m.me {
		l = append(l, ui.S("  yours", ui.Dim))
	} else {
		l = append(l, ui.S("  @"+g.pr.Author, ui.Dim))
	}
	var right ui.Line
	if n[todo] > 0 {
		right = append(right, ui.S(fmt.Sprintf("%d to do", n[todo]), ui.FgS(ui.Blue).Bold(true)))
	}
	if n[viewed] > 0 {
		if len(right) > 0 {
			right = append(right, ui.S(" · ", ui.Dim))
		}
		right = append(right, ui.S(fmt.Sprintf("%d viewed", n[viewed]), ui.Soft))
	}
	if len(right) == 0 {
		right = ui.L(ui.S("✓ all done", ui.FgS(ui.Green)))
	}
	right = append(right, ui.S(" ", lipgloss.NewStyle()))
	if bg == nil {
		bg = ui.BgRaised
	}
	return ui.Spread(l, right, w, bg)
}

func shortRepo(r string) string { return r[strings.Index(r, "/")+1:] }

// Link is the selected comment's, or pull request's, for y.
func (m *Model) Link() (string, string) {
	if !m.hasSelection() {
		return "", ""
	}
	if r := m.cur(); r.item < 0 {
		return m.groups[r.group].pr.URL, "pull request"
	}
	return m.curItem().URL, "comment"
}

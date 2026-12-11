// Package inbox is your todo list: every comment on the pull requests
// you wrote or review, grouped by pull request, each one to do, viewed (👀)
// or done. The marks are GitHub's own: a 👀 reaction for viewed; for done,
// a resolved review thread, or a 👍 on anything that can't be resolved. So
// the list is the same on every machine, and your teammates see where you
// are.
package inbox

import (
	"cmp"
	"fmt"
	"image/color"
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest"
	statedir "github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

type (
	loadedMsg struct {
		acts []gh.Inbox
		me   string
		err  error
	}
	allDoneMsg []string // item IDs, once you've said yes
	changedMsg struct{ text string }
	editedMsg  struct{ id, body string }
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
	gh.Inbox
	why    *reason
	mine   bool // you wrote it: nothing to do
	status status
}

// statusOf reads a comment's marks: done when you wrote it, its thread is
// resolved or you gave it a 👍; viewed when you gave it a 👀.
func statusOf(a gh.Inbox, me string) status {
	switch {
	case a.Author == me, a.Thread != nil && a.Thread.IsResolved, a.Mine.Has(gh.ReactThumbsUp):
		return done
	case a.Mine.Has(gh.ReactEyes):
		return viewed
	}
	return todo
}

// conv is a conversation: a comment, or a thread's first comment, and the
// replies under it, newest first.
type conv struct {
	root    int
	replies []int
	latest  time.Time
}

// group is a pull request and its conversations, the most recent first.
type group struct {
	pr     gh.PullRequest
	items  []item
	convs  []conv
	latest time.Time // its newest comment still on your list
}

// row is a line of the list: a pull request (item -1) or one of its items.
type row struct {
	group, item int
	conv        int  // the conversation the item is in
	context     bool // hidden, but shown so the replies under it make sense
	last        bool // the last reply shown under its comment
	flat        bool // by time: on its own, so it says where it is
}

type Model struct {
	gh       *gh.Client
	acts     []gh.Inbox
	me       string
	groups   []group
	rows     []row
	folded   ui.Folds // pull request or conversation ID → folded away
	showDone bool
	byTime   bool // one list, newest first, instead of by pull request
	list     ui.List

	// selection: shift+j/k picks a run of comments to mark at once
	sel    map[string]bool
	base   map[string]bool // what was picked before this run
	anchor int             // the row the run started on, -1 when none

	search ui.Search

	reload ui.Reload
	err    error
	w, h   int
}

// Remembered across runs.
var (
	showDoneSetting = statedir.Setting[bool]{Key: "inbox.showDone"}
	byTimeSetting   = statedir.Setting[bool]{Key: "inbox.byTime"}
)

func New(c *gh.Client) *Model {
	return &Model{gh: c, reload: ui.Reload{Loading: true}, folded: ui.Folds{}, sel: map[string]bool{}, anchor: -1,
		search:   ui.NewSearch("search", "comments, people, files and pull requests"),
		showDone: showDoneSetting.Get(false), byTime: byTimeSetting.Get(false)}
}

var keys = append(ui.ListKeys(func(m *Model) *ui.List { return &m.list }, "list, pull requests and comments alike", (*Model).clearSel), ui.Keymap[*Model]{
	{Key: ui.K.Mark.PickDown, Label: "J/K", Help: "select", Icon: "☑️", Shot: "inbox-select", ShotSetup: []string{"j"}, ShotThen: []string{"J", "J"},
		Doc: "Holding shift, picks a run of comments, skipping over the pull requests between them, so `v` and `x` mark them all at once. Moving without shift, or `esc`, lets go.",
		Do:  func(m *Model) tea.Cmd { m.extend(1); return nil }},
	{Key: ui.K.Mark.PickUp, Hidden: true, Do: func(m *Model) tea.Cmd { m.extend(-1); return nil }},
	{Key: ui.K.Nav.NextGroup, Label: "]/[", Help: "next PR", Icon: "⏭️", Hidden: true, When: (*Model).grouped, Doc: "Jumps to the next pull request in the list. `[` goes back.", Do: func(m *Model) tea.Cmd { m.nextGroup(1); return nil }},
	{Key: ui.K.Nav.PrevGroup, Hidden: true, When: (*Model).grouped, Do: func(m *Model) tea.Cmd { m.nextGroup(-1); return nil }},
	{Key: ui.K.Mark.Viewed, Help: "viewed", Icon: "👀", When: (*Model).hasSelection, Do: (*Model).toggleViewed, Shot: "inbox-viewed",
		Doc: "Marks the comment viewed: you've read it but haven't dealt with it yet. It's a 👀 reaction on GitHub, so the author sees it too, and it's how gh-review remembers. Press `v` again to take it back. On a pull request's line, it marks all its comments; with comments picked (`J`/`K`), all of those. It works the same in a pull request's conversation and on threads in the diff."},
	{Key: ui.K.Mark.Done, Help: "done", Icon: "✅", When: (*Model).hasSelection, Do: (*Model).toggleDone, Shot: "inbox-done",
		Featured: "Every comment on your PRs as a todo list: 👀 when you've read it, done when it's dealt with.",
		Doc:      "Marks the comment done and takes it off the list. A review comment's thread is resolved, as on github.com; anything else that can't be resolved, like a comment on the pull request, gets a 👍. Press `x` again to undo it. On a pull request's line, it marks all its comments; with comments picked (`J`/`K`), all of those. A new reply puts the conversation back on your list."},
	{Key: ui.K.Mark.AllDone, Help: "all done", Icon: "🧹", Shot: "inbox-all-done", Do: (*Model).allDone,
		Doc: "Marks everything on the list done (just what matches, while searching), after asking: it says how many threads it will resolve and how many comments get a 👍."},
	{Key: ui.K.Mark.ShowDone, Help: "show done", Icon: "🙈", Shot: "inbox-show-done", Do: func(m *Model) tea.Cmd {
		m.showDone = !m.showDone
		showDoneSetting.Set(m.showDone)
		m.layout(m.curKey())
		return ui.Toast(map[bool]string{true: "showing done", false: "done hidden"}[m.showDone])
	}, Doc: "Shows what's done as well, struck through, or hides it again. gh-review remembers this choice."},
	{Key: ui.K.Inbox.ByTime, Help: "by time", Icon: "🕐", Shot: "inbox-by-time", Do: func(m *Model) tea.Cmd {
		m.byTime = !m.byTime
		byTimeSetting.Set(m.byTime)
		m.clearSel()
		m.layout(m.curKey())
		return ui.Toast(map[bool]string{true: "newest first", false: "by pull request"}[m.byTime])
	}, Featured: "Your inbox by pull request, or simply newest first.",
		Doc: "Shows every comment in one list, the newest first, each saying which pull request it's on. Press `T` again to group them by pull request. gh-review remembers this choice."},
	{Key: ui.K.List.Fold, Help: "fold", Icon: "📁", When: func(m *Model) bool { return m.hasSelection() && m.grouped() }, Do: (*Model).toggleFold, Shot: "inbox-fold", ShotSetup: []string{"j"},
		Doc: "Folds the replies under a comment away, or a whole pull request on its line. Press again to unfold."},
	{Key: ui.K.List.Search, Help: "search", Icon: "🔎", Shot: "inbox-search", ShotType: "mira", Do: func(m *Model) tea.Cmd { cmd := m.search.Open(); m.resize(); return cmd }, Doc: "Narrows the list as you type, to comments whose text, author or file matches, and pull requests whose title or number does. `enter` keeps the search, `esc` clears it."},
	{Key: ui.K.Nav.Cancel, Hidden: true, When: func(m *Model) bool { return len(m.sel) > 0 || m.search.Query() != "" }, Do: func(m *Model) tea.Cmd {
		if len(m.sel) > 0 {
			m.clearSel()
		} else {
			m.search.Clear()
			m.resize()
			m.layout(m.curKey())
		}
		return nil
	}},
	{Key: ui.K.Nav.Open, Help: "open", Icon: "📂", Label: "⏎", When: (*Model).hasSelection, Do: (*Model).open, Shot: "inbox-open",
		Doc: "Opens the pull request, with the [conversation](@pullrequest/conversation) scrolled to the comment."},
	{Key: ui.K.Write.Reply, Help: "reply", Icon: "↩️", When: (*Model).onItem, Do: (*Model).reply, Shot: "inbox-reply", ShotSetup: []string{"j"}, Featured: "Answer a comment straight from your list, without opening anything.", ShotType: "Thanks, that looks right to me.",
		Doc: "Replies without leaving the list: in the thread for review comments, on the pull request otherwise. `ctrl+s` posts."},
	{Key: ui.K.Write.Edit, Help: "edit", Icon: "✏️", When: func(m *Model) bool {
		return m.onItem() && m.curItem().CanEdit && strings.TrimSpace(m.curItem().Body) != ""
	}, Do: (*Model).edit,
		Doc: "Edits the selected comment, if GitHub lets you: your own, or anyone's where you maintain the repository. `ctrl+s` saves, `esc` cancels."},
	{Key: ui.K.List.Refresh, Help: "refresh", Icon: "🔄", Doc: "Reloads the list now. It also refreshes by itself every couple of minutes.", Do: (*Model).load},
	{Key: ui.K.App.Quit, Help: "quit", Icon: "🚪", Doc: "Quits gh-review.", Do: func(*Model) tea.Cmd { return tea.Quit }},
}...)

// ---- lifecycle ----

func (m *Model) Init() tea.Cmd { return m.load() }

func (m *Model) load() tea.Cmd { return m.reload.Start(m.fetch) }

func (m *Model) fetch() tea.Msg {
	me, _ := m.gh.Viewer()
	acts, err := m.gh.Inbox()
	return loadedMsg{acts, me, err}
}

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case loadedMsg:
		m.err = msg.err
		if msg.err == nil {
			m.acts, m.me = msg.acts, msg.me
			m.build()
		}
		return m.reload.Done(m.fetch)
	case ui.ReloadMsg:
		if m.reload.Due(msg) {
			return m.load()
		}
		return nil
	case ui.WroteMsg:
		if msg.Marks { // they're made here, and shown already
			return nil
		}
		return m.load()
	case editedMsg:
		for i := range m.acts {
			if m.acts[i].ID == msg.id {
				m.acts[i].Body = msg.body
			}
		}
		m.build()
		return ui.Toast("✓ comment saved")
	case changedMsg:
		return ui.Toast("✓ " + msg.text)
	case allDoneMsg:
		var ts []*item
		for _, id := range msg {
			if it := m.find(id); it != nil {
				ts = append(ts, it)
			}
		}
		cmds := m.markDone(ts, true)
		m.rebuild()
		return tea.Batch(append(cmds, ui.Toast(plural(len(ts), "comment", "done ✓")))...)
	case failedMsg:
		msg.undo()
		m.rebuild()
		return ui.Fail(msg.err)
	case tea.KeyPressMsg:
		if m.search.Typing() {
			cmd, changed := m.search.Update(msg)
			m.resize()
			if changed {
				m.layout(m.curKey())
			}
			return cmd
		}
		cmd, _ := keys.Handle(m, msg)
		return cmd
	case ui.ClickMsg:
		if msg.Kind == "afeed" {
			m.clearSel()
			m.list.Click(msg.Y)
			if msg.Double {
				return m.open()
			}
		}
	case ui.WheelMsg:
		m.list.Wheel(msg.Delta)
	}
	if m.search.Typing() { // the cursor's blink
		cmd, _ := m.search.Update(msg)
		return cmd
	}
	return nil
}

// ---- state ----

// partOf: pull requests you wrote, were asked to review, or have said
// something on. Mentions alone don't put a pull request on your list.
func (m *Model) partOf(g *group) bool {
	if g.pr.Author == m.me || g.pr.Roles&(gh.RoleAuthor|gh.RoleReviewer) != 0 {
		return true
	}
	return slices.ContainsFunc(g.items, func(it item) bool { return it.mine })
}

// build groups the inbox by pull request, and each pull request's into
// conversations: a comment, or a thread with its replies.
func (m *Model) build() {
	keep := m.curKey() // before the rows stop matching the groups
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
		g.items = append(g.items, item{Inbox: a, why: why(ctx, a), mine: a.Author == m.me})
	}
	m.groups = m.groups[:0]
	for _, id := range order {
		g := byPR[id]
		if !m.partOf(g) {
			continue
		}
		threads := map[string]int{}                                                                                // thread ID → its conversation
		slices.SortStableFunc(g.items, func(a, b item) int { return cmp.Or(a.Index-b.Index, a.At.Compare(b.At)) }) // a thread's first comment first
		for i, it := range g.items {
			if it.Thread != nil {
				if c, ok := threads[it.Thread.ID]; ok {
					g.convs[c].replies = append(g.convs[c].replies, i)
					g.convs[c].latest = later(g.convs[c].latest, it.At)
					continue
				}
				threads[it.Thread.ID] = len(g.convs)
			}
			g.convs = append(g.convs, conv{root: i, latest: it.At})
		}
		for _, c := range g.convs {
			slices.SortFunc(c.replies, func(a, b int) int { return g.items[b].At.Compare(g.items[a].At) })
		}
		slices.SortStableFunc(g.convs, func(a, b conv) int { return b.latest.Compare(a.latest) })
		m.groups = append(m.groups, *g)
	}
	m.rebuildKeeping(keep)
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func (m *Model) rebuild() { m.rebuildKeeping(m.curKey()) }

// rebuildKeeping works out each item's status again (after a mark), then
// the order of the pull requests and the rows.
func (m *Model) rebuildKeeping(keep string) {
	for gi := range m.groups {
		g := &m.groups[gi]
		g.latest = time.Time{}
		for i := range g.items {
			it := &g.items[i]
			it.status = statusOf(it.Inbox, m.me)
			if it.status != done {
				g.latest = later(g.latest, it.At)
			}
		}
	}
	slices.SortStableFunc(m.groups, func(a, b group) int {
		return cmp.Or(b.latest.Compare(a.latest), b.pr.UpdatedAt.Compare(a.pr.UpdatedAt))
	})
	m.layout(keep)
}

// matches is whether the search finds the item.
func (m *Model) matches(it item) bool {
	if it.Thread != nil {
		return m.search.Match("@"+it.Author, it.Body, it.Thread.Path)
	}
	return m.search.Match("@"+it.Author, it.Body)
}

func (m *Model) prMatches(pr gh.PullRequest) bool {
	return m.search.Match(fmt.Sprintf("%s#%d", pr.Repo, pr.Number), pr.Title)
}

// layout is the rows shown: each pull request with something on your list
// (or anything, with done shown), then its conversations unless folded. By
// time, it's only the comments, newest first.
func (m *Model) layout(keep string) {
	was := m.list.Cursor
	m.anchor = -1
	m.rows = m.rows[:0]
	for gi, g := range m.groups {
		all := m.prMatches(g.pr)
		shown := func(i int) bool {
			it := g.items[i]
			return (m.showDone || it.status != done) && (all || m.matches(it))
		}
		var rows []row
		for ci, c := range g.convs {
			var replies []row
			for _, i := range c.replies {
				if shown(i) {
					replies = append(replies, row{group: gi, item: i, conv: ci})
				}
			}
			if !shown(c.root) && len(replies) == 0 {
				continue
			}
			rows = append(rows, row{group: gi, item: c.root, conv: ci, context: !shown(c.root)})
			if len(replies) > 0 {
				replies[len(replies)-1].last = true
			}
			if !m.folded[g.items[c.root].ID] {
				rows = append(rows, replies...)
			}
		}
		if len(rows) == 0 {
			continue
		}
		if m.byTime {
			for ci, c := range g.convs {
				for _, i := range append([]int{c.root}, c.replies...) {
					if shown(i) {
						m.rows = append(m.rows, row{group: gi, item: i, conv: ci, flat: true})
					}
				}
			}
			continue
		}
		m.rows = append(m.rows, row{group: gi, item: -1})
		if !m.folded[g.pr.ID] {
			m.rows = append(m.rows, rows...)
		}
	}
	if m.byTime {
		at := func(r row) time.Time { return m.groups[r.group].items[r.item].At }
		slices.SortStableFunc(m.rows, func(a, b row) int { return cmp.Or(at(b).Compare(at(a)), cmp.Compare(m.keyOf(a), m.keyOf(b))) })
	}
	cursor := min(was, max(0, len(m.rows)-1)) // gone (say, done): the one that took its place
	for i, r := range m.rows {
		if m.keyOf(r) == keep {
			cursor = i
		}
	}
	m.list.Layout(len(m.rows), nil)
	m.list.Set(cursor)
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
	return m.keyOf(m.rows[m.list.Cursor])
}

func (m *Model) grouped() bool      { return !m.byTime }
func (m *Model) hasSelection() bool { return m.list.Cursor < len(m.rows) }
func (m *Model) cur() row           { return m.rows[m.list.Cursor] }
func (m *Model) onItem() bool       { return m.hasSelection() && m.cur().item >= 0 }

func (m *Model) curItem() *item {
	r := m.cur()
	return &m.groups[r.group].items[r.item]
}

func (m *Model) nextGroup(d int) {
	m.clearSel()
	m.list.Seek(d, func(i int) bool { return m.rows[i].item < 0 })
}

// extend moves to the next comment, skipping pull requests, picking every
// comment from where the run started.
func (m *Model) extend(d int) {
	if m.anchor < 0 {
		m.base = maps.Clone(m.sel)
		m.anchor = m.list.Cursor
	}
	for i := m.list.Cursor + d; i >= 0 && i < len(m.rows); i += d {
		if m.rows[i].item >= 0 {
			m.list.Set(i)
			break
		}
	}
	m.sel = maps.Clone(m.base)
	lo, hi := min(m.anchor, m.list.Cursor), max(m.anchor, m.list.Cursor)
	for i := lo; i <= hi; i++ {
		if r := m.rows[i]; r.item >= 0 && !r.context {
			m.sel[m.keyOf(r)] = true
		}
	}
}

func (m *Model) clearSel() {
	clear(m.sel)
	m.anchor = -1
}

func (m *Model) toggleFold() tea.Cmd {
	r := m.cur()
	g := m.groups[r.group]
	id := g.pr.ID
	if r.item >= 0 {
		c := g.convs[r.conv]
		if len(c.replies) == 0 {
			return ui.Toast("no replies to fold")
		}
		id = g.items[c.root].ID
	}
	m.folded.Toggle(id)
	m.layout(id) // the cursor lands on what was folded
	return nil
}

// Badge is the count on the page tab: comments you haven't looked at yet.
func (m *Model) Badge() string {
	if n := m.count()[todo]; n > 0 {
		return fmt.Sprint(n)
	}
	return ""
}

// count is how many comments, not yours, stand at each status.
func (m *Model) count() (n [3]int) {
	for _, g := range m.groups {
		for _, it := range g.items {
			if !it.mine {
				n[it.status]++
			}
		}
	}
	return n
}

// ---- marks ----

// targets is what a mark applies to: the picked comments, the selected
// one, or on a pull request's line its comments that aren't yet at least
// where to.
func (m *Model) targets(least status) []*item {
	var out []*item
	if len(m.sel) > 0 {
		for gi := range m.groups {
			for i := range m.groups[gi].items {
				if it := &m.groups[gi].items[i]; m.sel[it.ID] && !it.mine {
					out = append(out, it)
				}
			}
		}
		return out
	}
	r := m.cur()
	g := &m.groups[r.group]
	if r.item >= 0 {
		return []*item{&g.items[r.item]}
	}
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
	on := slices.ContainsFunc(ts, func(it *item) bool { return !it.Mine.Has(gh.ReactEyes) })
	var cmds []tea.Cmd
	for _, it := range ts {
		if !it.mine {
			cmds = append(cmds, m.react(it, gh.ReactEyes, on))
		}
	}
	m.clearSel()
	m.rebuild()
	return tea.Batch(append(cmds, ui.Toast(map[bool]string{true: plural(len(cmds), "👀 viewed", ""), false: "no longer viewed"}[on]))...)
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
	on := slices.ContainsFunc(ts, func(it *item) bool { return it.status != done })
	cmds := m.markDone(ts, on)
	m.clearSel()
	m.rebuild()
	return tea.Batch(append(cmds, ui.Toast(map[bool]string{true: "✓ done", false: "back on your list"}[on]))...)
}

func (m *Model) markDone(ts []*item, on bool) []tea.Cmd {
	var cmds []tea.Cmd
	resolved := map[string]bool{}
	for _, it := range ts {
		switch {
		case it.Thread != nil:
			if t := it.Thread; !resolved[t.ID] && t.IsResolved != on {
				resolved[t.ID] = true
				cmds = append(cmds, m.resolve(t, on))
			}
		case it.mine:
		default:
			cmds = append(cmds, m.react(it, gh.ReactThumbsUp, on))
		}
	}
	return cmds
}

// allDone marks everything shown done, once you've said yes.
func (m *Model) allDone() tea.Cmd {
	var ts []*item
	threads, reacts, prs := map[string]bool{}, 0, map[string]bool{}
	for _, r := range m.rows {
		if r.item < 0 || r.context {
			continue
		}
		it := &m.groups[r.group].items[r.item]
		if it.mine || it.status == done {
			continue
		}
		ts = append(ts, it)
		prs[it.PR.ID] = true
		if it.Thread != nil {
			threads[it.Thread.ID] = true
		} else {
			reacts++
		}
	}
	if len(ts) == 0 {
		return ui.Toast("nothing left to do ✨")
	}
	var what []string
	if len(threads) > 0 {
		what = append(what, plural(len(threads), "review thread", "resolved"))
	}
	if reacts > 0 {
		what = append(what, plural(reacts, "comment", "marked done with a 👍"))
	}
	body := fmt.Sprintf("%s across %s. Anyone watching them on GitHub will see it.",
		strings.Join(what, ", and "), plural(len(prs), "pull request", ""))
	ids := make([]string, len(ts))
	for i, it := range ts {
		ids[i] = it.ID
	}
	return ui.Confirm(fmt.Sprintf("Mark all %d done?", len(ts)), body, func() tea.Msg { return allDoneMsg(ids) })
}

// plural is "3 comments done", or "1 comment done".
func plural(n int, noun, rest string) string {
	return strings.TrimSpace(ui.Plural(n, noun) + " " + rest)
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
			Actions: []ui.ComposeAction{{Key: ui.K.Write.Send, Label: "reply", Do: func(b string) tea.Cmd {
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
		Actions: []ui.ComposeAction{{Key: ui.K.Write.Send, Label: "comment", Do: func(b string) tea.Cmd {
			return m.write("comment posted", func() error { return m.gh.Comment(e.PR.ID, b) })
		}}},
	})
}

func (m *Model) edit() tea.Cmd {
	e := *m.curItem()
	save := map[gh.InboxKind]func(id, body string) error{gh.ActComment: m.gh.EditComment, gh.ActReview: m.gh.EditReview, gh.ActThread: m.gh.EditThreadComment}[e.Kind]
	return ui.Edit(ui.EditRequest{
		Title: fmt.Sprintf("Edit %s on %s#%d", ui.Whose(e.Yours, e.Author, "comment"), e.PR.Repo, e.PR.Number),
		Text:  e.Body,
		Save:  func(b string) error { return save(e.ID, b) },
		Saved: func(b string) tea.Msg { return editedMsg{e.ID, b} },
	})
}

func (m *Model) write(done string, f func() error) tea.Cmd {
	return func() tea.Msg {
		if err := f(); err != nil {
			return ui.ToastMsg{Text: err.Error(), Err: true}
		}
		return changedMsg{done}
	}
}

// ---- view ----

func (m *Model) Crumb() string { return "inbox" }

// Shots: the list itself, then the tagged keys.
func (m *Model) Shots() []ui.Shot {
	return append([]ui.Shot{{Name: "inbox", Title: "To do", Icon: "📋", Pkg: ui.PkgOf(m),
		Featured: "Every comment on your PRs as one todo list, grouped by pull request.",
		Doc:      "Every comment, review and review-thread reply on the pull requests you wrote, review or have commented on, grouped under its pull request, the most recent first. Replies sit under the comment that started their thread. Each is ○ to do, 👀 viewed (grey) or ✓ done (struck through); done ones are hidden until you press `H`. The bar on top is how far through it all you are."}},
		keys.Shots(m)...)
}

func (m *Model) Typing() bool           { return m.search.Typing() }
func (m *Model) Help() []ui.HelpSection { return []ui.HelpSection{keys.Section(m, "Inbox")} }

const headerH = 4

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h; m.search.SetWidth(w - 2); m.resize() }

// resize fits the list under the header and the search box, if shown.
func (m *Model) resize() { m.list.Resize(m.h - m.listTop()) }

func (m *Model) listTop() int {
	if m.search.Shown() {
		return headerH + m.search.Height()
	}
	return headerH
}

func (m *Model) View() *lipgloss.Layer {
	root := ui.Canvas(m.h)
	w := m.w - 2
	root.AddLayers(lipgloss.NewLayer(m.header(w)).X(1))
	if m.search.Shown() {
		root.AddLayers(lipgloss.NewLayer(m.search.View(w)).X(1).Y(headerH))
	}
	var body string
	switch {
	case m.err != nil:
		body = ui.Failed(m.err, w)
	case m.reload.Loading && len(m.groups) == 0:
		body = strings.Join(ui.SkelTree(w, min(m.list.Height(), 16), m.listTop()), "\n")
	case len(m.rows) == 0 && m.search.Query() != "":
		body = "\n" + ui.Empty("nothing matches", w)
	case len(m.rows) == 0:
		body = "\n" + ui.Empty("all done ✨  nothing on your list", w)
	default:
		body = m.list.View(w, func(i int, sel bool) []string {
			return []string{m.search.Paint(m.line(m.rows[i], sel, m.list.Inner(w)))}
		})
	}
	return root.AddLayers(lipgloss.NewLayer(body).X(1).Y(m.listTop()).ID(ui.Zone("afeed", 0)))
}

// header is the panel on top: how many are left, and a bar of how far
// through it all you are.
func (m *Model) header(w int) string {
	n := m.count()
	total := n[todo] + n[viewed] + n[done]
	panel := ui.Panel{PadX: 1}
	inner := panel.Inner(w)

	metric := ui.Metric{Value: fmt.Sprint(n[todo]), Label: "to do", Color: ui.Blue}
	if n[todo] == 0 {
		metric = ui.Metric{Value: "✓", Label: "all done", Color: ui.Green}
	}
	mw, block := metric.Width(), metric.Lines()
	rw := inner - mw - 2

	pct := 0
	if total > 0 {
		pct = n[done] * 100 / total
	}
	parts := []ui.Part{{N: n[done], Color: ui.Green, Label: "done"}, {N: n[viewed], Color: ui.Yellow, Label: "viewed"}, {N: n[todo], Color: ui.Blue, Label: "to do"}}
	if total == 0 {
		parts[0].N = 1 // nothing at all: a full green bar
	}
	label := ui.L(ui.S(fmt.Sprintf(" %3d%%", pct), ui.Bold), ui.S(" done", ui.Dim))
	bar := ui.Progress(parts, max(4, rw-label.Width()))
	legend := append(ui.Legend([]ui.Part{parts[2], parts[1], {N: n[done], Color: ui.Green, Label: "done"}}),
		ui.S(fmt.Sprintf("   · %s across %s", plural(total, "comment", ""), plural(len(m.groups), "open PR", "")), ui.Dim))
	right := ui.L(ui.S(map[bool]string{true: "T by pull request", false: "T by time"}[m.byTime]+" · "+map[bool]string{true: "H hide done", false: "H show done"}[m.showDone], ui.Dim))
	if m.reload.Loading && len(m.groups) > 0 {
		right = append(append(ui.Busy("refreshing"), ui.Gap(2)), right...)
	}
	if len(m.sel) > 0 {
		right = ui.L(ui.S(plural(len(m.sel), "comment", "picked"), ui.FgS(ui.Magenta).Bold(true)), ui.S(" · v / x marks them", ui.Dim))
	}
	if m.reload.Loading && len(m.groups) == 0 { // the same panel, its contents still to come
		block = [2]string{ui.SkelBar(mw, 1), ui.SkelBar(mw, 2)}
		bar, label = ui.L(ui.Raw(ui.SkelBar(rw, 1))), nil
		legend, right = ui.L(ui.Raw(ui.SkelText(rw*2/3, 2))), nil
	}
	return panel.Render([]string{
		block[0] + "  " + ui.Spread(bar, label, rw, nil),
		block[1] + "  " + ui.Spread(legend, right, rw, nil),
	}, w)
}

var marks = map[status]ui.Seg{
	todo:   ui.S("○ ", ui.FgS(ui.Blue)),
	viewed: ui.Raw("👀"),
	done:   ui.S("✓ ", ui.FgS(ui.Green)),
}

func (m *Model) line(r row, cursor bool, w int) string {
	bg, bar := ui.Selected(cursor)
	picked := r.item >= 0 && m.sel[m.keyOf(r)]
	switch {
	case cursor:
	case picked:
		bg, bar = ui.BgRaised, ui.Mark(ui.Magenta)
	}
	g := m.groups[r.group]
	if r.item < 0 {
		return m.prLine(g, bar, bg, w)
	}
	it := g.items[r.item]
	c := g.convs[r.conv]
	reply := c.root != r.item

	// to do stands out; viewed is grey; done is struck through
	who, text := ui.FgS(it.why.Color).Bold(true), ui.Plain
	mark := marks[it.status]
	switch {
	case it.mine:
		who, text, mark = ui.Dim.Bold(true), ui.Dim, ui.S("· ", ui.Dim)
	case it.status == viewed:
		who, text = ui.Soft.Bold(true), ui.Dim
	case it.status == done:
		who, text = ui.Dim.Strikethrough(true), ui.Dim.Strikethrough(true)
	}
	if picked {
		mark = ui.S("◆ ", ui.FgS(ui.Magenta))
	}
	l := ui.L(bar, ui.Gap(3))
	if r.flat {
		l = ui.L(bar, ui.Gap(1))
	}
	if reply && !r.flat {
		l = append(append(l, ui.Gap(2)), ui.TreeGuide(1, nil, r.last, true)...)
	}
	l = append(l, mark, ui.Raw(" "+kindEmoji(it.Inbox)+" "), ui.User(it.Author, who))
	if it.why.Label != "" && !it.mine && it.status == todo {
		l = append(l, ui.S(" "+it.why.Label, ui.Dim))
	}
	l = append(l, ui.Gap(2))
	if r.flat {
		l = append(l, ui.S(fmt.Sprintf("%s#%d ", shortRepo(g.pr.Repo), g.pr.Number), ui.FgS(ui.Cyan)))
	}
	if t := it.Thread; t != nil && (!reply || r.flat) {
		l = append(l, ui.S(fmt.Sprintf("%s:%d ", t.Path[strings.LastIndex(t.Path, "/")+1:], t.Line), ui.FgS(ui.Teal)))
	}
	body := ui.Excerpt(it.Body)
	if body == "" && it.Kind == gh.ActReview {
		body = ui.Lookup(ui.ReviewBadges, it.Review).Label
	}
	l = append(l, ui.S(strings.Join(strings.Fields(body), " "), text))
	right := ui.Age(it.At, true)
	if r.flat && w >= flatTitleW { // room to say what it's about, too
		right = append(ui.L(ui.S("  "+ui.Truncate(g.pr.Title, w/4)+"  ", ui.Dim)), right...)
	}
	if !reply && !r.flat && m.folded[it.ID] {
		right = append(ui.L(ui.S(fmt.Sprintf(" ▸ %s ", plural(len(c.replies), "reply", "")), ui.FgS(ui.Blue))), right...)
	}
	return ui.Spread(l, right, w, bg)
}

// flatTitleW is the narrowest list that has room for pull requests' titles
// beside the comments on them.
const flatTitleW = 110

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
	right = append(right, ui.Gap(1))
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

// PR is the selected pull request, or the selected comment's.
func (m *Model) PR() (gh.PullRequest, bool) {
	if !m.hasSelection() {
		return gh.PullRequest{}, false
	}
	return m.groups[m.cur().group].pr, true
}

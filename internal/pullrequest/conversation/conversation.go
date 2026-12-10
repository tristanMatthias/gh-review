// Package conversation is the PR's discussion as a filterable table of
// entries (description, comments, reviews, review threads). Each row shows
// its status and a short preview; ⏎ opens the entry in a reader that
// scrolls line by line.
package conversation

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/session"
	"github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

type Model struct {
	s        *session.Session
	items    []item
	filtered []int // indices into items
	filter   int
	toggled  ui.Folds // entry key → user flipped its default collapse

	// list layout: rows have different heights, so it scrolls by line
	rows []row
	list ui.List

	reading string                      // key of the item open in the reader; "" = list
	reader  ui.MarkdownPager            // the open item, when reading
	search  ui.Search                   // narrows the list
	texts   map[string]*ui.MarkdownView // by comment: what's folded and selected
	rstarts []int                       // first reader line of each comment
	rbuilt  [3]any                      // (key, version, width) the reader lines were built for

	focus *[2]string // pending Focus, applied once the PR has loaded

	version int
	w, h    int
}

// filterSetting remembers the filter you last chose, across PRs and runs.
var filterSetting = state.Setting[int]{Key: "conversation.filter"}

func New(s *session.Session) *Model {
	return &Model{s: s, version: -1, reader: ui.MarkdownPager{Pager: ui.NewPager()}, texts: map[string]*ui.MarkdownView{}, search: ui.NewSearch("search", "author, text, file…"), toggled: ui.Folds{}, filter: filterSetting.Get(0) % len(filters)}
}

// ---- keymaps: navigation differs per mode, actions are shared ----

var actions = ui.Keymap[*Model]{
	{Key: ui.K.Write.Reply, Help: "reply", Icon: "↩️", When: (*Model).hasItem, Do: (*Model).reply, Shot: "pr-reply", ShotType: "Done, pushed a fix with a test for the missing header.",
		Doc: "Replies to the selected thread, or comments on the pull request when a top-level comment or review is selected. The thread's code is shown above the text box. `ctrl+s` posts."},
	{Key: ui.K.Write.Edit, Help: "edit", Icon: "✏️", When: func(m *Model) bool { return m.editor() != nil }, Do: func(m *Model) tea.Cmd { return m.editor()() }, Shot: "pr-edit", ShotType: "\n\nRolls out behind the `rate_limit` flag.", Featured: "Fix a typo or tick a task: edit the description, comments and reviews in place.",
		Doc: "Edits what's selected: the description, a comment, a reply or a review's summary, if GitHub lets you (your own, or anyone's where you maintain the repository). While reading a thread, it's your latest comment in it. `ctrl+s` saves, `esc` cancels; if saving fails, what you wrote comes back. `E` edits the pull request's title."},
	{Key: ui.K.Mark.Done, Help: "resolve", Icon: "✅", Doc: "Resolves the selected thread, or reopens it if it's resolved.", When: (*Model).onThread, Do: func(m *Model) tea.Cmd { return m.s.ToggleResolved(*m.cur().thread) }},
	{Key: ui.K.Mark.Done, Help: "done", Icon: "👍", Doc: "On a comment or review, which can't be resolved: marks it done with a 👍, as in [Inbox](@inbox). Press again to undo.", When: func(m *Model) bool { return m.hasItem() && m.cur().thread == nil && m.cur().subject != "" }, Do: func(m *Model) tea.Cmd {
		it := m.cur()
		return m.s.React(it.subject, gh.ReactThumbsUp, !it.mine.Has(gh.ReactThumbsUp))
	}},
	{Key: ui.K.Mark.Viewed, Help: "viewed", Icon: "👀", Doc: "Marks the selected comment viewed with a 👀, as in [Inbox](@inbox); on a thread, its latest reply. Press again to undo.", When: func(m *Model) bool { return m.hasItem() && m.cur().subject != "" }, Do: func(m *Model) tea.Cmd {
		it := m.cur()
		return m.s.React(it.subject, gh.ReactEyes, !it.mine.Has(gh.ReactEyes))
	}},
	{Key: ui.K.Conversation.ShowInDiff, Help: "show in diff", Icon: "🎯", When: func(m *Model) bool { return m.hasItem() && m.cur().canJump() }, Do: func(m *Model) tea.Cmd {
		t := m.cur().thread
		return ui.Emit(session.JumpMsg{Path: t.Path, Line: t.Line, Side: t.Side})
	}, Shot: "pr-show-in-diff", Featured: "Jump from a review thread to the exact line it's about.",
		Doc: "Jumps to the thread's line in [Files changed](@pullrequest/diff), with the thread open beside the code."},
	{Key: ui.K.Write.Comment, Help: "comment", Icon: "💬", Do: (*Model).newComment, Shot: "pr-comment", ShotType: "Thanks for the reviews! All feedback is addressed.",
		Doc: "Adds a top-level comment to the pull request. Markdown works; `ctrl+s` posts, `esc` cancels."},
}

var listKeys = append(append(ui.ListKeys(func(m *Model) *ui.List { return &m.list }, "list, into threads and replies too"), ui.Keymap[*Model]{
	{Key: ui.K.Conversation.Read, Help: "read", Icon: "📖", When: (*Model).hasItem, Do: (*Model).open, Shot: "pr-reader", Featured: "Read long comments with their markdown rendered: code, tables and all.",
		Doc: "Opens the selected item full-width with its markdown rendered: code blocks, tables and all. `n`/`p` step through items without going back to the list."},
	{Key: ui.K.List.Fold, Help: "fold", Icon: "📁", Doc: "Folds the selected item to one line, or unfolds it.", When: (*Model).hasItem, Do: (*Model).toggleCollapse},
	{Key: ui.K.Nav.Left, Help: "fold · unfold", Icon: "🌳", Doc: "Walks the tree: `h` folds the item, or moves to its parent; `l` unfolds it, or moves to its first reply.", Label: "h/l", When: (*Model).hasItem, Do: (*Model).foldOrParent},
	{Key: ui.K.Nav.Right, Hidden: true, When: (*Model).hasItem, Do: (*Model).unfoldOrChild},
	{Key: ui.K.List.FoldAll, Help: "fold all", Icon: "🗜️", When: (*Model).hasItem, Do: (*Model).collapseAll, Shot: "pr-folded",
		Doc: "Folds every item to its first line, for a quick overview of a long discussion. `space` folds or unfolds just one; `h`/`l` walk in and out of threads."},
	{Key: ui.K.Filter.Next, Label: "f/F", Help: "filter", Icon: "🎚️", Doc: "Cycles the filters: All, Unresolved, Threads, Comments and Reviews. `F` goes backwards.", Do: func(m *Model) tea.Cmd { m.setFilter(m.filter + 1); return nil }},
	{Key: ui.K.Filter.Prev, Hidden: true, Do: func(m *Model) tea.Cmd { m.setFilter(m.filter - 1); return nil }},
	{Key: ui.K.List.Search, Help: "search", Icon: "🔍", ShotType: "limit", Do: func(m *Model) tea.Cmd { return m.search.Open() },
		Doc: "Narrows the list as you type, matching authors, comment text, replies and file paths, inside the current filter. `enter` keeps the search; `esc` clears it."},
	{Key: ui.K.Nav.Cancel, Help: "clear search", Icon: "🧹", ShotSetup: []string{"/", "l", "i", "m", "i", "t", "enter"}, Doc: "Clears the search and shows the whole list again.",
		When: func(m *Model) bool { return m.search.Query() != "" }, Do: func(m *Model) tea.Cmd { m.search.Clear(); m.refilter(m.curRow()); return nil }},
}...), actions...)

var readerKeys = append(slices.Concat(ui.MarkdownKeys(func(m *Model) *ui.MarkdownPager { return &m.reader }, (*Model).redraw), ui.PagerKeys(func(m *Model) *ui.Pager { return &m.reader.Pager }), ui.Keymap[*Model]{
	{Key: ui.K.Conversation.NextItem, Help: "next", Icon: "⏭️", Doc: "Reads the next item without going back to the list. `p` reads the previous one.", Label: "n/p", Do: func(m *Model) tea.Cmd { m.step(1); return nil }},
	{Key: ui.K.Conversation.PrevItem, Hidden: true, Do: func(m *Model) tea.Cmd { m.step(-1); return nil }},
	{Key: ui.K.Conversation.Close, Help: "list", Icon: "🔙", Doc: "Closes the reader and goes back to the list.", Label: "esc", Do: func(m *Model) tea.Cmd { m.reading = ""; return nil }},
}), actions...)

func (m *Model) keys() ui.Keymap[*Model] {
	if m.reading != "" {
		return readerKeys
	}
	return listKeys
}

func (m *Model) SetSize(w, h int) {
	if m.w != w || m.h != h {
		m.version = -1 // the description wraps to the width: lay out again
	}
	m.w, m.h = w, h
}

// Shots: every filter but the default, plus the tagged keys.
func (m *Model) Shots() []ui.Shot {
	var out []ui.Shot
	for i, f := range filters {
		if f.Shot != "" {
			out = append(out, ui.Shot{Name: f.Shot, Title: f.Title, Doc: f.Doc, Icon: f.Icon, KeyLabel: "f", Pkg: ui.PkgOf(m), Keys: ui.Repeat("f", i)})
		}
	}
	out = append(out, listKeys.Shots(m)...)
	reader := ui.Named(readerKeys.Shots(m), "reader")
	for i := range reader { // open the first item, then use the reader's keys
		reader[i].Before = append([]string{"enter"}, reader[i].Before...)
		reader[i].Ready = nil
	}
	return append(out, reader...)
}

func (m *Model) Help() []ui.HelpSection {
	m.ensure()
	if m.reading != "" {
		return []ui.HelpSection{readerKeys.Section(m, "Conversation · reader")}
	}
	return []ui.HelpSection{listKeys.Section(m, "Conversation")}
}

func (m *Model) Update(msg tea.Msg) (tea.Cmd, bool) {
	m.ensure()
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if m.reading != "" && m.reader.Typing() {
			return m.reader.Update(msg), true
		}
		if m.reading == "" && m.search.Typing() {
			cmd, changed := m.search.Update(msg)
			if changed {
				m.refilter(m.curRow())
			}
			return cmd, true
		}
		return m.keys().Handle(m, msg)
	case ui.ClickMsg:
		switch msg.Kind {
		case "cfilter":
			m.setFilter(msg.Index)
		case "cback":
			m.reading = ""
		case "creader":
			cmd := m.reader.Click(msg.Y)
			m.redraw()
			return cmd, true
		case "clist":
			m.list.Click(msg.Y)
			if msg.Double {
				return m.open(), true
			}
		default:
			return nil, false
		}
		return nil, true
	case ui.WheelMsg:
		if m.reading != "" {
			m.reader.ScrollBy(msg.Delta)
		} else {
			m.list.Wheel(msg.Delta)
		}
		return nil, true
	}
	return nil, false
}

// ---- state ----

// ensure rebuilds items when the session changes, keeping the cursor on the
// same entry.
func (m *Model) ensure() {
	if m.version != m.s.Version {
		m.version = m.s.Version
		keep := m.curRow()
		m.items = collect(m.s.Detail)
		m.refilter(keep)
	}
	if m.focus != nil && m.s.Detail != nil {
		m.applyFocus()
	}
	if m.reading != "" {
		key := [3]any{m.reading, m.version, m.w}
		if key != m.rbuilt {
			m.rbuilt = key
			if it, ok := m.find(m.reading); ok {
				p := m.renderReader(it)
				m.rstarts = p.starts
				m.reader.SetTexts(p.lines, p.texts)
			} else {
				m.reading = ""
			}
		}
		m.reader.Resize(m.readerH())
	}
}

// redraw draws the reader again, after something in it was selected, ticked
// or folded.
func (m *Model) redraw() {
	m.rbuilt = [3]any{}
	m.ensure()
}

func (m *Model) refilter(keep rowKey) {
	m.filtered = m.filtered[:0]
	for i, it := range m.items {
		if filters[m.filter].Match(it) && m.matches(it) {
			m.filtered = append(m.filtered, i)
		}
	}
	m.buildRows(keep)
}

func (m *Model) setFilter(i int) {
	m.filter = (i + len(filters)) % len(filters)
	filterSetting.Set(m.filter)
	m.refilter(m.curRow())
}

// collapsed: settled entries fold by default; the user can flip any of them.
func (m *Model) collapsed(it item) bool { return it.settled() != m.toggled[it.key] }

// Every node of the tree folds: entries by key, replies by key#n (replies
// start unfolded).
func foldKey(k rowKey) string {
	if k.reply == 0 {
		return k.key
	}
	return fmt.Sprintf("%s#%d", k.key, k.reply)
}

func (m *Model) replyFolded(key string, reply int) bool {
	return m.toggled[foldKey(rowKey{key, reply})]
}

// collapseAll folds everything, or unfolds everything if it's all folded.
func (m *Model) collapseAll() tea.Cmd {
	fold := false
	for _, r := range m.rows {
		if !r.fold {
			fold = true
		}
	}
	// keep the cursor on the top-level entry it's inside
	top := m.list.Cursor
	for top > 0 && m.rows[top].depth > 0 {
		top--
	}
	keep := rowKey{key: m.items[m.rows[top].item].key}
	clear(m.toggled) // replies back to their default (open)
	for _, it := range m.items {
		m.toggled[it.key] = fold != it.settled()
	}
	m.buildRows(keep)
	return nil
}

// toggleCollapse folds/unfolds the selected node, whatever its level.
func (m *Model) toggleCollapse() tea.Cmd {
	k := m.curRow()
	m.toggled.Toggle(foldKey(k))
	m.buildRows(k)
	return nil
}

// foldOrParent: fold the node; if it's already folded, go to its parent.
func (m *Model) foldOrParent() tea.Cmd {
	if r := m.rows[m.list.Cursor]; !r.fold {
		return m.toggleCollapse()
	}
	for i := m.list.Cursor - 1; i >= 0; i-- {
		if m.rows[i].depth < m.rows[m.list.Cursor].depth {
			m.list.Cursor = i
			m.list.Set(m.list.Cursor)
			break
		}
	}
	return nil
}

// unfoldOrChild: unfold the node; if it's already open, step into its first
// child.
func (m *Model) unfoldOrChild() tea.Cmd {
	if r := m.rows[m.list.Cursor]; r.fold {
		return m.toggleCollapse()
	}
	if next := m.list.Cursor + 1; next < len(m.rows) && m.rows[next].depth > m.rows[m.list.Cursor].depth {
		m.list.Cursor = next
		m.list.Set(m.list.Cursor)
	}
	return nil
}

func (m *Model) find(key string) (item, bool) {
	for _, it := range m.items {
		if it.key == key {
			return it, true
		}
	}
	return item{}, false
}

func (m *Model) curRow() rowKey {
	if m.list.Cursor < len(m.rows) {
		r := m.rows[m.list.Cursor]
		return rowKey{m.items[r.item].key, r.reply}
	}
	return rowKey{}
}

// curReply is the selected thread comment (0 = the opening comment).
func (m *Model) curReply() int {
	if m.reading == "" && m.list.Cursor < len(m.rows) {
		return m.rows[m.list.Cursor].reply
	}
	return 0
}

// cur is the reader's item when reading, else the list selection.
func (m *Model) cur() *item {
	if m.reading != "" {
		for i := range m.items {
			if m.items[i].key == m.reading {
				return &m.items[i]
			}
		}
	}
	if m.list.Cursor < len(m.rows) {
		return &m.items[m.rows[m.list.Cursor].item]
	}
	return nil
}

func (m *Model) hasItem() bool  { return m.cur() != nil }
func (m *Model) onThread() bool { return m.cur() != nil && m.cur().thread != nil }

// open shows the selected entry in the reader; on a nested reply it
// scrolls straight to that comment.
func (m *Model) open() tea.Cmd {
	if it := m.cur(); it != nil {
		reply := m.curReply()
		m.reading = it.key
		m.reader.Blur()
		m.reader.Top()
		m.ensure()
		if reply < len(m.rstarts) {
			m.reader.ScrollTo(m.rstarts[reply])
		}
	}
	return nil
}

// step moves the reader to the next/previous entry (skipping replies).
func (m *Model) step(d int) {
	m.reading = ""
	for i := m.list.Cursor + d; i >= 0 && i < len(m.rows); i += d {
		if m.rows[i].reply == 0 {
			m.list.Cursor = i
			break
		}
	}
	m.list.Set(m.list.Cursor)
	m.open()
}

// position is the reader's entry number within the current filter.
func (m *Model) position() int {
	for i, idx := range m.filtered {
		if m.items[idx].key == m.reading {
			return i + 1
		}
	}
	return 0
}

// ---- actions ----

func (m *Model) newComment() tea.Cmd {
	return ui.Compose(ui.ComposeRequest{
		Title:   fmt.Sprintf("Comment on #%d", m.s.PR.Number),
		Actions: []ui.ComposeAction{{Key: ui.K.Write.Send, Label: "comment", Do: m.s.Comment}},
	})
}

func (m *Model) reply() tea.Cmd {
	it := *m.cur()
	cw := ui.ComposerInner(m.w)
	if t := it.thread; t != nil {
		last := t.Comments[len(t.Comments)-1]
		if r := m.curReply(); r > 0 {
			last = t.Comments[r] // replying from a nested reply quotes that reply
		}
		return ui.Compose(ui.ComposeRequest{
			Title:   fmt.Sprintf("Reply on %s:%d", t.Path, t.Line),
			Context: quote(last.Author, last.CreatedAt, ui.Markdown{Repo: m.s.PR.RepoURL(), Path: t.Path, Was: t.Was()}.Lines(last.Body, cw-2), cw),
			Actions: []ui.ComposeAction{{Key: ui.K.Write.Send, Label: "reply", Do: func(b string) tea.Cmd { return m.s.Reply(t.ID, b) }}},
		})
	}
	// Top-level comments aren't threaded on GitHub: reply by quoting.
	var initial strings.Builder
	initial.WriteString("> @" + it.author + " wrote:\n")
	for _, l := range strings.Split(strings.TrimSpace(it.body), "\n") {
		initial.WriteString("> " + l + "\n")
	}
	initial.WriteString("\n")
	return ui.Compose(ui.ComposeRequest{
		Title:   "Reply to @" + it.author,
		Initial: initial.String(),
		Actions: []ui.ComposeAction{{Key: ui.K.Write.Send, Label: "comment", Do: m.s.Comment}},
	})
}

// editor edits the selected text, or is nil if you can't.
func (m *Model) editor() func() tea.Cmd {
	it, d := m.cur(), m.s.Detail
	if it == nil || d == nil {
		return nil
	}
	switch it.kind {
	case kindDescription:
		if d.CanUpdate {
			return m.s.EditDescription
		}
	case kindComment:
		for _, c := range d.IssueComments {
			if c.ID == it.subject && c.CanEdit {
				return func() tea.Cmd { return m.s.EditComment(c) }
			}
		}
	case kindReview:
		for _, r := range d.Reviews {
			if r.ID == it.subject && r.CanEdit && strings.TrimSpace(r.Body) != "" {
				return func() tea.Cmd { return m.s.EditReview(r) }
			}
		}
	case kindThread:
		c := it.thread.Comments[m.curReply()]
		can := c.CanEdit
		if m.reading != "" { // the whole thread is open, none of it selected
			c, can = it.thread.Latest()
		}
		if can {
			return func() tea.Cmd { return m.s.EditThreadComment(*it.thread, c) }
		}
	}
	return nil
}

func quote(author string, at time.Time, lines []string, w int) []string {
	out := []string{ui.Byline(author, at).Render(w, nil)}
	if len(lines) > 8 {
		lines = append(slices.Clone(lines[:8]), ui.Dim.Render("…"))
	}
	for _, l := range lines {
		out = append(out, ui.FgS(ui.Border).Render("│ ")+l)
	}
	return out
}

// ---- view ----

func (m *Model) View() *lipgloss.Layer {
	m.ensure()
	if m.s.Detail == nil {
		return lipgloss.NewLayer(ui.FitLines(skeleton(m.w, m.h), m.w, m.h))
	}
	if m.reading != "" {
		return m.viewReader()
	}
	return m.viewList()
}

// Focus opens the reader on an entry once the PR has loaded: key is the
// entry key ("review:ID", a comment ID or a thread ID); comment, for a
// thread, is the comment to scroll to.
func (m *Model) Focus(key, comment string) { m.focus = &[2]string{key, comment} }

func (m *Model) applyFocus() {
	k := rowKey{key: m.focus[0]}
	comment := m.focus[1]
	m.focus = nil
	it, ok := m.find(k.key)
	if !ok {
		return
	}
	if it.thread != nil {
		for i, c := range it.thread.Comments {
			if c.ID == comment {
				k.reply = i
			}
		}
	}
	m.filter = 0
	for _, fk := range []string{it.key, it.parent} { // unfold it and its review
		if p, ok := m.find(fk); ok && m.collapsed(p) {
			m.toggled.Toggle(fk)
		}
	}
	m.refilter(k)
	m.open()
}

// Goto opens the comment, review or thread a link goes to.
func (m *Model) Goto(p gh.Place) (tea.Cmd, bool) {
	if m.s.Detail == nil {
		return nil, false
	}
	m.ensure()
	is := func(url string) bool { return strings.HasSuffix(url, "#"+p.Anchor) }
	for _, it := range m.items {
		if it.thread != nil {
			for _, c := range it.thread.Comments {
				if is(c.URL) {
					m.Focus(it.key, c.ID)
				}
			}
		} else if is(it.url) {
			m.Focus(it.key, "")
		}
	}
	if m.focus == nil {
		return ui.Toast("that comment isn't here: it may have been deleted"), true
	}
	m.reading = "" // from what's open, if anything is
	m.search.Clear()
	m.applyFocus()
	return nil, true
}

// Link is the selected item's, for y.
func (m *Model) Link() (string, string) {
	it := m.cur()
	if it == nil {
		return "", ""
	}
	r := 0
	if k := m.curRow(); k.key == it.key { // reading, it's the one opened
		r = k.reply
	}
	if it.thread != nil && r > 0 && r < len(it.thread.Comments) {
		return it.thread.Comments[r].URL, "reply"
	}
	return it.url, map[kind]string{kindDescription: "pull request", kindComment: "comment", kindReview: "review", kindThread: "thread"}[it.kind]
}

// skeleton is the conversation while it loads: a few comments, each an
// author line over a paragraph.
func skeleton(w, h int) []string {
	out := []string{""}
	for len(out) < h-5 {
		y := len(out)
		out = append(out, "  "+ui.SkelBar(12, y))
		for _, l := range ui.SkelLines(min(w-4, 90), 3, y+1) {
			out = append(out, "  "+l)
		}
		out = append(out, "")
	}
	return out
}

// Typing is whether the reader's search has the keys.
func (m *Model) Typing() bool {
	if m.reading != "" {
		return m.reader.Typing()
	}
	return m.search.Typing()
}

// matches is whether it fits the search: its author, its text, its file,
// or anyone's reply in its thread.
func (m *Model) matches(it item) bool {
	if m.search.Query() == "" {
		return true
	}
	fields := []string{"@" + it.author, it.text()}
	if t := it.thread; t != nil {
		fields = append(fields, t.Path)
		for _, c := range t.Comments {
			fields = append(fields, "@"+c.Author, c.Body)
		}
	}
	return m.search.Match(fields...)
}

// Claims is the keys this tab always takes, in each of its modes (list,
// reader), so the page around it can check none of its own are hidden.
func Claims() [][]ui.Key { return [][]ui.Key{listKeys.Claims(), readerKeys.Claims()} }

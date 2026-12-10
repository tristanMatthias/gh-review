// Package conversation is the PR's discussion as a filterable table of
// entries (description, comments, reviews, review threads). Each row shows
// its status and a short preview; ⏎ opens the entry in a reader that
// scrolls line by line.
package conversation

import (
	"fmt"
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
	toggled  map[string]bool // entry key → user flipped its default collapse

	// list layout: rows have different heights, so it scrolls by line
	rows   []row
	starts []int // first line of each row
	total  int   // total lines
	cursor int   // selected row
	loff   int   // first visible line

	reading string // key of the item open in the reader; "" = list
	rlines  []string
	rstarts []int // first reader line of each comment
	roffset int
	rbuilt  [3]any // (key, version, width) the reader lines were built for

	focus *[2]string // pending Focus, applied once the PR has loaded

	version int
	w, h    int
}

// filterSetting remembers the filter you last chose, across PRs and runs.
var filterSetting = state.Setting[int]{Key: "conversation.filter"}

func New(s *session.Session) *Model {
	return &Model{s: s, version: -1, toggled: map[string]bool{}, filter: filterSetting.Get(0) % len(filters)}
}

// ---- keymaps: navigation differs per mode, actions are shared ----

var actions = ui.Keymap[*Model]{
	{Keys: []string{"r"}, Help: "reply", Icon: "↩️", When: (*Model).hasItem, Do: (*Model).reply, Shot: "pr-reply", ShotType: "Done, pushed a fix with a test for the missing header.",
		Doc: "Replies to the selected thread, or comments on the pull request when a top-level comment or review is selected. The thread's code is shown above the text box. `ctrl+s` posts."},
	{Keys: []string{"x"}, Help: "resolve", Icon: "✅", Doc: "Resolves the selected thread, or reopens it if it's resolved.", When: (*Model).onThread, Do: func(m *Model) tea.Cmd { return m.s.ToggleResolved(*m.cur().thread) }},
	{Keys: []string{"x"}, Help: "done", Icon: "👍", Doc: "On a comment or review, which can't be resolved: marks it done with a 👍, as in [Activity](@activity). Press again to undo.", When: func(m *Model) bool { return m.hasItem() && m.cur().thread == nil && m.cur().subject != "" }, Do: func(m *Model) tea.Cmd {
		it := m.cur()
		return m.s.React(it.subject, gh.ReactThumbsUp, !it.mine.Has(gh.ReactThumbsUp))
	}},
	{Keys: []string{"v"}, Help: "viewed", Icon: "👀", Doc: "Marks the selected comment viewed with a 👀, as in [Activity](@activity); on a thread, its latest reply. Press again to undo.", When: func(m *Model) bool { return m.hasItem() && m.cur().subject != "" }, Do: func(m *Model) tea.Cmd {
		it := m.cur()
		return m.s.React(it.subject, gh.ReactEyes, !it.mine.Has(gh.ReactEyes))
	}},
	{Keys: []string{"d"}, Help: "show in diff", Icon: "🎯", When: func(m *Model) bool { return m.hasItem() && m.cur().canJump() }, Do: func(m *Model) tea.Cmd {
		t := m.cur().thread
		return ui.Emit(session.JumpMsg{Path: t.Path, Line: t.Line, Side: t.Side})
	}, Shot: "pr-show-in-diff", Featured: "Jump from a review thread to the exact line it's about.",
		Doc: "Jumps to the thread's line in [Files changed](@pullrequest/diff), with the thread open beside the code."},
	{Keys: []string{"c"}, Help: "comment", Icon: "💬", Do: (*Model).newComment, Shot: "pr-comment", ShotType: "Thanks for the reviews! All feedback is addressed.",
		Doc: "Adds a top-level comment to the pull request. Markdown works; `ctrl+s` posts, `esc` cancels."},
}

var listKeys = append(ui.Keymap[*Model]{
	{Keys: []string{"j", "down"}, Label: "j/k", Help: "move", Icon: "↕️", Doc: "Moves through the list, into threads and replies too.", Do: func(m *Model) tea.Cmd { m.move(1); return nil }},
	{Keys: []string{"k", "up"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-1); return nil }},
	{Keys: []string{"ctrl+d", "pgdown"}, Label: "^d/^u", Help: "half page", Icon: "⏬", Doc: "Moves half a screen at a time. `ctrl+u` goes back up.", Hidden: true, Do: func(m *Model) tea.Cmd { m.move(max(1, m.listH()/6)); return nil }},
	{Keys: []string{"ctrl+u", "pgup"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-max(1, m.listH()/6)); return nil }},
	{Keys: []string{"g", "home"}, Label: "g/G", Help: "top / bottom", Icon: "⏫", Doc: "Jumps to the first item with `g`, or the last with `G`.", Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-1 << 20); return nil }},
	{Keys: []string{"G", "end"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(1 << 20); return nil }},
	{Keys: []string{"enter"}, Help: "read", Icon: "📖", When: (*Model).hasItem, Do: (*Model).open, Shot: "pr-reader", Featured: "Read long comments with their markdown rendered: code, tables and all.",
		Doc: "Opens the selected item full-width with its markdown rendered: code blocks, tables and all. `n`/`p` step through items without going back to the list."},
	{Keys: []string{"space"}, Help: "fold", Icon: "📁", Doc: "Folds the selected item to one line, or unfolds it.", When: (*Model).hasItem, Do: (*Model).toggleCollapse},
	{Keys: []string{"h", "left"}, Help: "fold · unfold", Icon: "🌳", Doc: "Walks the tree: `h` folds the item, or moves to its parent; `l` unfolds it, or moves to its first reply.", Label: "h/l", When: (*Model).hasItem, Do: (*Model).foldOrParent},
	{Keys: []string{"l", "right"}, Hidden: true, When: (*Model).hasItem, Do: (*Model).unfoldOrChild},
	{Keys: []string{"z"}, Help: "fold all", Icon: "🗜️", When: (*Model).hasItem, Do: (*Model).collapseAll, Shot: "pr-folded",
		Doc: "Folds every item to its first line, for a quick overview of a long discussion. `space` folds or unfolds just one; `h`/`l` walk in and out of threads."},
	{Keys: []string{"f"}, Label: "f/F", Help: "filter", Icon: "🎚️", Doc: "Cycles the filters: All, Unresolved, Threads, Comments and Reviews. `F` goes backwards.", Do: func(m *Model) tea.Cmd { m.setFilter(m.filter + 1); return nil }},
	{Keys: []string{"F"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.setFilter(m.filter - 1); return nil }},
}, actions...)

var readerKeys = append(ui.Keymap[*Model]{
	{Keys: []string{"j", "down"}, Label: "j/k", Help: "scroll", Icon: "📜", Doc: "Scrolls the reader a line at a time.", Do: func(m *Model) tea.Cmd { m.scrollReader(1); return nil }},
	{Keys: []string{"k", "up"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.scrollReader(-1); return nil }},
	{Keys: []string{"space", "ctrl+d", "pgdown"}, Label: "space/^d/^u", Help: "page", Icon: "⏬", Doc: "Scrolls the reader a page at a time: `space` or `ctrl+d` down, `ctrl+u` up.", Hidden: true, Do: func(m *Model) tea.Cmd { m.scrollReader(m.readerH() / 2); return nil }},
	{Keys: []string{"ctrl+u", "pgup"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.scrollReader(-m.readerH() / 2); return nil }},
	{Keys: []string{"g", "home"}, Label: "g/G", Help: "top / bottom", Icon: "⏫", Doc: "Jumps to the top or the end of what you're reading.", Hidden: true, Do: func(m *Model) tea.Cmd { m.roffset = 0; return nil }},
	{Keys: []string{"G", "end"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.scrollReader(1 << 20); return nil }},
	{Keys: []string{"n", "J"}, Help: "next", Icon: "⏭️", Doc: "Reads the next item without going back to the list. `p` reads the previous one.", Label: "n/p", Do: func(m *Model) tea.Cmd { m.step(1); return nil }},
	{Keys: []string{"p", "K"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.step(-1); return nil }},
	{Keys: []string{"esc", "h", "left", "q"}, Help: "list", Icon: "🔙", Doc: "Closes the reader and goes back to the list.", Label: "esc", Do: func(m *Model) tea.Cmd { m.reading = ""; return nil }},
}, actions...)

func (m *Model) keys() ui.Keymap[*Model] {
	if m.reading != "" {
		return readerKeys
	}
	return listKeys
}

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h }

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
		return m.keys().Handle(m, msg)
	case ui.ClickMsg:
		switch msg.Kind {
		case "cfilter":
			m.setFilter(msg.Index)
		case "cback":
			m.reading = ""
		case "clist":
			m.cursor = m.rowAt(m.loff + msg.Y)
			m.follow()
			if msg.Double {
				return m.open(), true
			}
		default:
			return nil, false
		}
		return nil, true
	case ui.WheelMsg:
		if m.reading != "" {
			m.scrollReader(msg.Delta)
		} else {
			m.wheel(msg.Delta)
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
				m.rlines, m.rstarts = m.renderReader(it)
			} else {
				m.reading = ""
			}
			m.scrollReader(0)
		}
	}
}

func (m *Model) refilter(keep rowKey) {
	m.filtered = m.filtered[:0]
	for i, it := range m.items {
		if filters[m.filter].Match(it) {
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
	top := m.cursor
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
	m.toggled[foldKey(k)] = !m.toggled[foldKey(k)]
	m.buildRows(k)
	return nil
}

// foldOrParent: fold the node; if it's already folded, go to its parent.
func (m *Model) foldOrParent() tea.Cmd {
	if r := m.rows[m.cursor]; !r.fold {
		return m.toggleCollapse()
	}
	for i := m.cursor - 1; i >= 0; i-- {
		if m.rows[i].depth < m.rows[m.cursor].depth {
			m.cursor = i
			m.follow()
			break
		}
	}
	return nil
}

// unfoldOrChild: unfold the node; if it's already open, step into its first
// child.
func (m *Model) unfoldOrChild() tea.Cmd {
	if r := m.rows[m.cursor]; r.fold {
		return m.toggleCollapse()
	}
	if next := m.cursor + 1; next < len(m.rows) && m.rows[next].depth > m.rows[m.cursor].depth {
		m.cursor = next
		m.follow()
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
	if m.cursor < len(m.rows) {
		r := m.rows[m.cursor]
		return rowKey{m.items[r.item].key, r.reply}
	}
	return rowKey{}
}

// curReply is the selected thread comment (0 = the opening comment).
func (m *Model) curReply() int {
	if m.reading == "" && m.cursor < len(m.rows) {
		return m.rows[m.cursor].reply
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
	if m.cursor < len(m.rows) {
		return &m.items[m.rows[m.cursor].item]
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
		m.reading, m.roffset = it.key, 0
		m.ensure()
		if reply < len(m.rstarts) {
			m.roffset = m.rstarts[reply]
			m.scrollReader(0)
		}
	}
	return nil
}

// step moves the reader to the next/previous entry (skipping replies).
func (m *Model) step(d int) {
	m.reading = ""
	for i := m.cursor + d; i >= 0 && i < len(m.rows); i += d {
		if m.rows[i].reply == 0 {
			m.cursor = i
			break
		}
	}
	m.follow()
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

func (m *Model) scrollReader(d int) {
	m.roffset = max(0, min(m.roffset+d, len(m.rlines)-m.readerH()))
}

// ---- actions ----

func (m *Model) newComment() tea.Cmd {
	return ui.Compose(ui.ComposeRequest{
		Title:   fmt.Sprintf("Comment on #%d", m.s.PR.Number),
		Actions: []ui.ComposeAction{{Key: "ctrl+s", Label: "comment", Do: m.s.Comment}},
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
			Context: quote(last.Author, last.CreatedAt, last.Body, cw),
			Actions: []ui.ComposeAction{{Key: "ctrl+s", Label: "reply", Do: func(b string) tea.Cmd { return m.s.Reply(t.ID, b) }}},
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
		Actions: []ui.ComposeAction{{Key: "ctrl+s", Label: "comment", Do: m.s.Comment}},
	})
}

func quote(author string, at time.Time, body string, w int) []string {
	out := []string{ui.Byline(author, at).Render(w, nil)}
	lines := strings.Split(ui.Markdown(body, w-2), "\n")
	if len(lines) > 8 {
		lines = append(lines[:8], ui.Dim.Render("…"))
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
			m.toggled[fk] = !m.toggled[fk]
		}
	}
	m.refilter(k)
	m.open()
}

// Link is the selected item's, for y.
func (m *Model) Link() (string, string) {
	it := m.cur()
	if it == nil {
		return "", ""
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

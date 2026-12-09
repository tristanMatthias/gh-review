// Package diff is the "Files changed" tab: a file tree and a syntax-highlighted
// diff where you can comment on lines and ranges, and reply to and resolve
// threads in place.
package diff

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/bluekeyes/go-gitdiff/gitdiff"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/session"
	"github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

type Model struct {
	s          *session.Session
	file       int
	rows       []row
	scroll     ui.Scroll
	tree       ui.Scroll // Offset only; the cursor is m.file
	built      [5]int    // file, width, session version, fold version, theme version
	hl         map[*gitdiff.TextFragment][]ui.Line
	expanded   map[string]bool // resolved threads opened by the user
	collapsed  map[string]bool // unresolved threads folded by the user
	folds      int
	visual     int // anchor row of a range selection, -1 when off
	xoff       int
	hideTree   bool
	hideViewed bool // files marked viewed are left out of the list
	treeMode   int  // index into layouts
	picked     bool // a file has been chosen (else ensure picks the first unviewed)
	numW       int
	w, h       int
}

// Remembered across PRs and runs.
var (
	hideTreeSetting   = state.Setting[bool]{Key: "diff.hideTree"}
	hideViewedSetting = state.Setting[bool]{Key: "diff.hideViewed"}
	treeModeSetting   = state.Setting[int]{Key: "diff.treeMode"}
)

func (m *Model) toggleHideViewed() tea.Cmd {
	m.hideViewed = !m.hideViewed
	hideViewedSetting.Set(m.hideViewed)
	m.tree = ui.Scroll{}
	m.revealFile()
	return ui.Toast(map[bool]string{true: "viewed files hidden", false: "showing all files"}[m.hideViewed])
}

func New(s *session.Session) *Model {
	return &Model{s: s, visual: -1, built: [5]int{-1},
		hideTree: hideTreeSetting.Get(false), hideViewed: hideViewedSetting.Get(false), treeMode: treeModeSetting.Get(0) % len(layouts),
		hl: map[*gitdiff.TextFragment][]ui.Line{}, expanded: map[string]bool{}, collapsed: map[string]bool{}}
}

var keys = ui.Keymap[*Model]{
	{Keys: []string{"j", "down"}, Label: "j/k", Help: "move", Icon: "↕️", Doc: "Moves line by line through the diff, stopping on threads too.", Do: func(m *Model) tea.Cmd { m.step(1); return nil }},
	{Keys: []string{"k", "up"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.step(-1); return nil }},
	{Keys: []string{"ctrl+d", "pgdown"}, Label: "^d/^u", Help: "half page", Icon: "⏬", Doc: "Moves half a screen at a time. `ctrl+u` goes back up.", Hidden: true, Do: func(m *Model) tea.Cmd { m.jump(m.paneH() / 2); return nil }},
	{Keys: []string{"ctrl+u", "pgup"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.jump(-m.paneH() / 2); return nil }},
	{Keys: []string{"g", "home"}, Label: "g/G", Help: "top / bottom", Icon: "⏫", Doc: "Jumps to the top or the end of the file.", Hidden: true, Do: func(m *Model) tea.Cmd { m.jump(-1 << 20); return nil }},
	{Keys: []string{"G", "end"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.jump(1 << 20); return nil }},
	{Keys: []string{"h", "left"}, Label: "h/l", Help: "scroll sideways", Icon: "↔️", Doc: "Scrolls long lines left and right.", Hidden: true, Do: func(m *Model) tea.Cmd { m.xoff = max(0, m.xoff-8); return nil }},
	{Keys: []string{"l", "right"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.xoff += 8; return nil }},
	{Keys: []string{"n"}, Help: "next unviewed", Icon: "⏭️", Doc: "Moves to the next file you haven't marked viewed. `p` goes to the previous one.", Label: "n/p", Do: func(m *Model) tea.Cmd { return m.stepFile(1, true) }},
	{Keys: []string{"p"}, Hidden: true, Do: func(m *Model) tea.Cmd { return m.stepFile(-1, true) }},
	{Keys: []string{"J"}, Help: "any file", Icon: "🗂️", Doc: "Moves to the next file, viewed or not. `K` goes to the previous one.", Label: "J/K", Do: func(m *Model) tea.Cmd { return m.stepFile(1, false) }},
	{Keys: []string{"K"}, Hidden: true, Do: func(m *Model) tea.Cmd { return m.stepFile(-1, false) }},
	{Keys: []string{"`"}, Help: "tree view", Icon: "🌲", Do: (*Model).cycleLayout, Shot: "pr-files-tree-view", Doc: "Cycles the file list between a directory tree and a flat list of paths."},
	{Keys: []string{"m"}, Help: "viewed", Icon: "☑️", When: func(m *Model) bool { return len(m.s.Files) > 0 && m.s.Detail != nil }, Do: (*Model).toggleViewed, Shot: "pr-file-viewed", Featured: "Tick off files as you go. It's GitHub's own checkbox, so the web stays in sync.", Doc: "Marks the current file viewed, the same checkbox as on github.com, so it stays in sync with the web. Viewed files are ticked in the file list, and `n`/`p` skip them."},
	{Keys: []string{"}"}, Help: "hunk", Icon: "🧩", Doc: "Jumps to the next block of changes. `{` jumps back.", Label: "{/}", Do: func(m *Model) tea.Cmd { m.nextHunk(1); return nil }},
	{Keys: []string{"{"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.nextHunk(-1); return nil }},
	{Keys: []string{"c"}, Help: "comment", Icon: "💬", When: (*Model).onCode, Do: (*Model).commentLine, Shot: "pr-line-comment", ShotType: "Can we read this from the environment instead?", Doc: "Comments on the selected line. **add to review** (`ctrl+s`) queues it as a pending comment that goes out when you [submit your review](@pullrequest); **post now** (`ctrl+p`) sends it straight away. Use `v` first to comment on a range."},
	{Keys: []string{"v"}, Help: "select range", Icon: "📏", ShotThen: []string{"j", "j", "c"}, When: (*Model).onCode, Do: func(m *Model) tea.Cmd {
		m.visual = map[bool]int{true: -1, false: m.scroll.Cursor}[m.visual >= 0]
		return nil
	}, Shot: "pr-select-range", Featured: "Select a few lines and comment on all of them, like on github.com.", ShotType: "These three lines could be one strings.Cut call.", Doc: "Starts a line range at the cursor: move with `j`/`k` to extend it, then `c` to comment on the whole range. `esc` cancels."},
	{Keys: []string{"r"}, Help: "reply", Icon: "↩️", When: (*Model).onThread, Do: (*Model).reply, Shot: "pr-diff-reply", Doc: "Replies to the thread under the cursor, right in the diff."},
	{Keys: []string{"x"}, Help: "resolve", Icon: "✅", Doc: "Resolves the thread under the cursor, or reopens it. Resolved threads fold to one line.", When: (*Model).onThread, Do: func(m *Model) tea.Cmd { return m.s.ToggleResolved(*m.cur().thread) }},
	{Keys: []string{"space", "enter"}, Help: "fold", Icon: "📁", Doc: "Folds the thread under the cursor to one line, or unfolds it.", When: (*Model).onThread, Do: (*Model).toggleFold},
	{Keys: []string{"d"}, Help: "discard draft", Icon: "🗑️", Doc: "Deletes a pending comment you added to your review but haven't submitted.", ShotSetup: []string{"j", "c", "N", "i", "t", "ctrl+s"}, When: func(m *Model) bool { return m.cur() != nil && m.cur().draft >= 0 },
		Do: func(m *Model) tea.Cmd { return m.s.DropDraft(m.cur().draft) }},
	{Keys: []string{"esc"}, Help: "cancel range", Icon: "✖️", Doc: "Drops the range you're selecting.", ShotSetup: []string{"j", "v", "j", "j"}, When: func(m *Model) bool { return m.visual >= 0 }, Do: func(m *Model) tea.Cmd { m.visual = -1; return nil }},
	{Keys: []string{"H"}, Help: "hide viewed", Icon: "🙈", Do: (*Model).toggleHideViewed, ShotSetup: []string{"m"},
		Doc: "Hides the files you've marked viewed from the file list, so only what's left to review is there. Press `H` again to show them all. gh-review remembers this choice."},
	{Keys: []string{"t"}, Help: "tree", Icon: "🫥", Do: func(m *Model) tea.Cmd { m.hideTree = !m.hideTree; hideTreeSetting.Set(m.hideTree); return nil }, Shot: "pr-files-no-tree", Doc: "Hides the file list to give the diff the full width. Press `t` again to bring it back."},
}

// ---- lifecycle ----

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h }

// Shots are the tagged keys.
func (m *Model) Shots() []ui.Shot { return keys.Shots(m) }

func (m *Model) Help() []ui.HelpSection {
	m.ensure()
	return []ui.HelpSection{keys.Section(m, "Files changed")}
}

// Handles reports whether the diff wants this key (so the parent can fall
// back to its own bindings otherwise).
func (m *Model) Update(msg tea.Msg) (tea.Cmd, bool) {
	m.ensure()
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return keys.Handle(m, msg)
	case ui.ClickMsg:
		switch msg.Kind {
		case "tree":
			if i := m.tree.Offset + msg.Y; i < len(m.treeEntries()) && m.treeEntries()[i].file >= 0 {
				e := m.treeEntries()[i]
				if gx := ui.L(e.label[0]).Width(); msg.X >= gx && msg.X < gx+2 && m.s.Detail != nil {
					return m.s.ToggleViewed(pathOf(m.s.Files[e.file])), true // clicked the ✓/kind glyph
				}
				m.selectFile(e.file)
			}
		case "diff":
			i := m.scroll.Offset + msg.Y
			if i >= len(m.rows) {
				return nil, true
			}
			if !m.rows[i].selectable() {
				i = m.rows[i].block
			}
			m.scroll.Set(i, len(m.rows), m.paneH())
			if msg.Double {
				switch {
				case m.onCode():
					return m.commentLine(), true
				case m.onThread():
					return m.toggleFold(), true
				}
			}
		}
		return nil, true
	case ui.WheelMsg:
		if msg.Kind == "tree" {
			m.tree.Wheel(msg.Delta, len(m.treeEntries()), m.h)
			return nil, true
		}
		m.scroll.Wheel(msg.Delta, len(m.rows), m.paneH())
		from, to := m.scroll.Window(len(m.rows), m.paneH())
		if c := m.scroll.Cursor; c < from || c >= to {
			m.scroll.Cursor = max(from, min(c, to-1))
			m.snap(1)
		}
		return nil, true
	}
	return nil, false
}

// Focus shows a file (and optionally a line) — used when jumping from the
// conversation.
func (m *Model) Focus(path string, line int, side gh.Side) {
	for i, f := range m.s.Files {
		if pathOf(f) == path {
			m.selectFile(i)
			break
		}
	}
	m.ensure()
	for i, r := range m.rows {
		if s, l := r.anchor(); r.kind == rowCode && s == side && l == line {
			m.scroll.Set(i, len(m.rows), m.paneH())
			m.scroll.Offset = max(0, i-m.paneH()/3)
			m.scroll.Clamp(len(m.rows), m.paneH())
			return
		}
	}
}

// ---- state ----

func (m *Model) ensure() {
	if len(m.s.Files) == 0 {
		m.rows = nil
		return
	}
	if !m.picked { // open on the first file you haven't viewed yet
		m.picked = true
		o := m.order()
		m.file = o[0]
		if i := slices.IndexFunc(o, func(i int) bool { return !m.viewed(i) }); i >= 0 {
			m.file = o[i]
		}
	}
	m.file = max(0, min(m.file, len(m.s.Files)-1))
	key := [5]int{m.file, m.diffW(), m.s.Version, m.folds, int(ui.ThemeVersion.Load())}
	if key == m.built {
		return
	}
	m.built = key
	m.rows = m.build(m.s.Files[m.file], m.diffW())
	m.scroll.Set(m.scroll.Cursor, len(m.rows), m.paneH())
	m.snap(1)
}

func (m *Model) selectFile(i int) {
	if len(m.s.Files) == 0 {
		return
	}
	i = max(0, min(i, len(m.s.Files)-1))
	if i == m.file && m.built[0] == i {
		return
	}
	m.file, m.scroll, m.visual, m.xoff, m.picked = i, ui.Scroll{}, -1, 0, true
	m.ensure()
	m.snap(1)
	m.revealFile()
}

func (m *Model) viewed(i int) bool { return m.s.Viewed(pathOf(m.s.Files[i])) }

// toggleViewed marks the file viewed (and moves on to the next unviewed
// one, like GitHub) or unmarks it.
func (m *Model) toggleViewed() tea.Cmd {
	cmd := m.s.ToggleViewed(pathOf(m.s.Files[m.file]))
	if m.viewed(m.file) {
		m.stepFile(1, true)
	}
	return cmd
}

func (m *Model) cur() *row {
	if m.scroll.Cursor < len(m.rows) {
		return &m.rows[m.scroll.Cursor]
	}
	return nil
}

func (m *Model) onCode() bool   { r := m.cur(); return r != nil && r.kind == rowCode }
func (m *Model) onThread() bool { r := m.cur(); return r != nil && r.thread != nil }

// step moves to the next selectable row in direction d.
func (m *Model) step(d int) {
	for i := m.scroll.Cursor + d; i >= 0 && i < len(m.rows); i += d {
		if m.rows[i].selectable() {
			m.scroll.Set(i, len(m.rows), m.paneH())
			return
		}
	}
}

func (m *Model) jump(d int) {
	m.scroll.Set(m.scroll.Cursor+d, len(m.rows), m.paneH())
	m.snap(sign(d))
}

// snap nudges the cursor onto a selectable row.
func (m *Model) snap(d int) {
	if r := m.cur(); r != nil && !r.selectable() {
		before := m.scroll.Cursor
		m.step(d)
		if m.scroll.Cursor == before {
			m.step(-d)
		}
	}
}

func (m *Model) nextHunk(d int) {
	for i := m.scroll.Cursor + d; i >= 0 && i < len(m.rows); i += d {
		if m.rows[i].kind == rowHunk {
			m.scroll.Set(i+1, len(m.rows), m.paneH())
			m.scroll.Offset = max(0, i-1)
			m.scroll.Clamp(len(m.rows), m.paneH())
			return
		}
	}
}

func (m *Model) toggleFold() tea.Cmd {
	t := m.cur().thread
	if t.IsResolved {
		m.expanded[t.ID] = !m.expanded[t.ID]
	} else {
		m.collapsed[t.ID] = !m.collapsed[t.ID]
	}
	m.folds++
	return nil
}

// ---- actions ----

func (m *Model) commentLine() tea.Cmd {
	end := m.scroll.Cursor
	start := end
	if m.visual >= 0 {
		start, end = min(m.visual, end), max(m.visual, end)
	}
	last := m.rows[end]
	side, line := last.anchor()
	draft := gh.DraftThread{Path: pathOf(m.s.Files[m.file]), Line: line, Side: side}
	var ctx []string
	cw := ui.ComposerInner(m.w)
	for i := start; i <= end; i++ {
		r := m.rows[i]
		if r.kind != rowCode {
			continue
		}
		if s, l := r.anchor(); s == side && draft.StartLine == 0 {
			draft.StartLine = l
		}
		if len(ctx) < 6 {
			ctx = append(ctx, m.renderCode(r, cw, false))
		}
	}
	m.visual = -1
	where := fmt.Sprintf("%s:%d", draft.Path, draft.Line)
	if draft.StartLine != draft.Line {
		where = fmt.Sprintf("%s:%d-%d", draft.Path, draft.StartLine, draft.Line)
	}
	return ui.Compose(ui.ComposeRequest{
		Title:   "Comment on " + where,
		Context: ctx,
		Actions: []ui.ComposeAction{
			{Key: "ctrl+s", Label: "add to review", Do: func(b string) tea.Cmd { draft.Body = b; return m.s.AddDraft(draft) }},
			{Key: "ctrl+p", Label: "post now", Do: func(b string) tea.Cmd { draft.Body = b; return m.s.PostLine(draft) }},
		},
	})
}

func (m *Model) reply() tea.Cmd {
	t := *m.cur().thread
	var ctx []string
	if n := len(t.Comments); n > 0 {
		c := t.Comments[n-1]
		cw := ui.ComposerInner(m.w)
		ctx = append(ctx, ui.Byline(c.Author, c.CreatedAt).Render(cw, nil))
		for _, l := range strings.Split(ui.Markdown(c.Body, cw-2), "\n") {
			ctx = append(ctx, ui.Dim.Render("│ ")+l)
		}
	}
	return ui.Compose(ui.ComposeRequest{
		Title:   fmt.Sprintf("Reply on %s:%d", t.Path, t.Line),
		Context: ctx,
		Actions: []ui.ComposeAction{
			{Key: "ctrl+s", Label: "reply", Do: func(b string) tea.Cmd { return m.s.Reply(t.ID, b) }},
		},
	})
}

// ---- layout ----

func (m *Model) treeW() int {
	if m.hideTree || m.w < 80 {
		return 0
	}
	return max(24, min(44, m.w/4))
}
func (m *Model) diffW() int { return m.w - m.treeW() - (min(1, m.treeW())) }
func (m *Model) paneH() int { return max(1, m.h-1) }

func sign(d int) int {
	if d < 0 {
		return -1
	}
	return 1
}

// ---- view ----

func (m *Model) View() *lipgloss.Layer {
	m.ensure()
	root := lipgloss.NewLayer(strings.Repeat("\n", max(0, m.h-1)))
	if len(m.s.Files) == 0 {
		msg := "no changes"
		if m.s.Loading {
			msg = "loading diff…"
		}
		return root.AddLayers(lipgloss.NewLayer(ui.Dim.Render("  " + msg)).Y(1))
	}
	x := 0
	if tw := m.treeW(); tw > 0 {
		root.AddLayers(lipgloss.NewLayer(m.renderTree(tw)).ID(ui.Zone("tree", 0)))
		sep := strings.TrimSuffix(strings.Repeat(ui.FgS(ui.Border).Render("│")+"\n", m.h), "\n")
		root.AddLayers(lipgloss.NewLayer(sep).X(tw))
		x = tw + 1
	}
	dw := m.diffW()
	root.AddLayers(lipgloss.NewLayer(m.fileHeader(dw)).X(x))
	var lines []string
	from, to := m.scroll.Window(len(m.rows), m.paneH())
	for i := from; i < to; i++ {
		lines = append(lines, m.renderRow(i, dw))
	}
	root.AddLayers(lipgloss.NewLayer(ui.FitLines(lines, dw, m.paneH())).X(x).Y(1).ID(ui.Zone("diff", 0)))
	return root
}

func (m *Model) fileHeader(w int) string {
	f := m.s.Files[m.file]
	add, del := stats(f)
	name := pathOf(f)
	if f.IsRename {
		name = f.OldName + " → " + f.NewName
	}
	l := ui.L(ui.S(" ", lipgloss.NewStyle()), kindOf(f).Seg(), ui.S(" "+name+" ", ui.Title),
		ui.S(fmt.Sprintf("+%d", add), ui.FgS(ui.Green)), ui.S(" ", ui.Dim), ui.S(fmt.Sprintf("-%d", del), ui.FgS(ui.Red)),
		ui.S(fmt.Sprintf("   file %d/%d", slices.Index(m.order(), m.file)+1, len(m.s.Files)), ui.Dim))
	if m.viewed(m.file) {
		l = append(l, ui.S("   ✓ viewed", ui.FgS(ui.Green)))
	}
	if n := m.viewedCount(); n > 0 {
		l = append(l, ui.S(fmt.Sprintf("   %d/%d viewed", n, len(m.s.Files)), ui.Dim))
	}
	if m.visual >= 0 {
		l = append(l, ui.S("   ▌VISUAL", ui.FgS(ui.Magenta).Bold(true)))
	}
	if n := len(m.s.Drafts); n > 0 {
		l = append(l, ui.S(fmt.Sprintf("   ✎ %d pending", n), ui.FgS(ui.Yellow)))
	}
	return l.Render(w, ui.BgRaised)
}

func (m *Model) inRange(i int) bool {
	if m.visual < 0 {
		return false
	}
	return i >= min(m.visual, m.scroll.Cursor) && i <= max(m.visual, m.scroll.Cursor)
}

func (m *Model) renderRow(i, w int) string {
	r := m.rows[i]
	cursor := i == m.scroll.Cursor
	switch r.kind {
	case rowHunk:
		return ui.L(ui.S(" "+r.text, ui.FgS(ui.Cyan).Italic(true))).Render(w, ui.HunkBg)
	case rowCode:
		return m.renderCode(r, w, cursor || m.inRange(i))
	default:
		line := r.text
		if m.cur() != nil && m.cur().block == r.block && m.cur().kind == rowBlock {
			line = ui.FgS(ui.Blue).Render("▌") + strings.TrimPrefix(line, " ")
		}
		return line
	}
}

func (m *Model) renderCode(r row, w int, hot bool) string {
	st := ops[r.op]
	num := func(n int) string {
		if n == 0 {
			return strings.Repeat(" ", m.numW)
		}
		return fmt.Sprintf("%*d", m.numW, n)
	}
	gutterBg, codeBg := st.Gutter, st.Bg
	numStyle := ui.Dim
	mark := r.marks
	if mark == nil {
		mark = ui.L(ui.Gap(1))
	}
	if hot {
		gutterBg, numStyle = ui.BgCursor, ui.FgS(ui.Blue).Bold(true)
		if codeBg == nil {
			codeBg = ui.BgRaised
		}
		if r.marks == nil {
			mark = ui.L(ui.S("▌", ui.FgS(ui.Blue)))
		}
	}
	gutter := append(mark, ui.S(num(r.old), numStyle), ui.S(" ", numStyle), ui.S(num(r.new), numStyle),
		ui.S(" "+st.Marker+" ", ui.FgS(st.MarkerColour).Bold(true)))
	gw := gutter.Width()
	return gutter.Render(gw, gutterBg) + r.code.Drop(m.xoff).Render(w-gw, codeBg)
}

// Package inbox is the dashboard: every pull request you're involved in, with
// CI, review and conversation status at a glance.
package inbox

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest"
	"github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

const refreshEvery = 2 * time.Minute

type (
	loadedMsg struct {
		prs []gh.PullRequest
		err error
	}
	tickMsg struct{}
)

type Model struct {
	gh      *gh.Client
	all     []gh.PullRequest
	visible []gh.PullRequest
	rows    []entry
	folded  map[string]bool // stack key → folded
	tab     int
	scroll  ui.Scroll
	loading bool
	err     error
	spin    spinner.Model
	filter  textinput.Model
	w, h    int
}

// tabSetting remembers the tab you were on, across runs.
var tabSetting = state.Setting[int]{Key: "inbox.tab"}

func New(c *gh.Client) *Model {
	f := textinput.New()
	f.Prompt = ""
	f.Placeholder = "filter by title, repo, author…"
	return &Model{gh: c, loading: true, filter: f, folded: map[string]bool{}, tab: tabSetting.Get(0) % len(tabs),
		spin: spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(ui.FgS(ui.Blue)))}
}

var keys = ui.Keymap[*Model]{
	{Keys: []string{"j", "down"}, Label: "j/k", Help: "move", Icon: "↕️", Doc: "Moves the selection up and down the list. The arrow keys work too.", Do: func(m *Model) tea.Cmd { m.move(1); return nil }},
	{Keys: []string{"k", "up"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-1); return nil }},
	{Keys: []string{"ctrl+d", "pgdown"}, Label: "^d/^u", Help: "half page", Icon: "⏬", Doc: "Moves half a screen at a time, for long lists. `ctrl+u` goes back up.", Hidden: true, Do: func(m *Model) tea.Cmd { m.move(m.listH() / 2); return nil }},
	{Keys: []string{"ctrl+u", "pgup"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-m.listH() / 2); return nil }},
	{Keys: []string{"g", "home"}, Label: "g/G", Help: "top / bottom", Icon: "⏫", Doc: "Jumps to the first pull request with `g`, or the last with `G`.", Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-1 << 20); return nil }},
	{Keys: []string{"G", "end"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(1 << 20); return nil }},
	{Keys: []string{"enter", "l"}, Help: "open", Icon: "📂", Label: "⏎", When: (*Model).hasSelection, Do: (*Model).open, Shot: "pr",
		Doc: "Opens the pull request on its [conversation](@pullrequest/conversation). `l` works too, and so does double-clicking a row."},
	{Keys: []string{"enter", "l", "space"}, Help: "fold stack", Icon: "🥞", Label: "space", When: (*Model).inStack, Do: (*Model).toggleFold, Shot: "inbox-stack-folded", Featured: "Stacked PRs are grouped and summarised: worst CI, approvals, threads and size of the whole stack in one row.",
		Doc: "Stacked pull requests (each one based on the previous one's branch) are grouped under a stack row that summarises the whole stack: worst CI, approvals, threads and total size. Fold it to a single row with `space`; `z` folds every stack."},
	{Keys: []string{"z"}, Help: "fold all", Icon: "🗜️", Doc: "Folds every stack to a single row, or unfolds them all again.", When: func(m *Model) bool { return m.stacks() > 0 }, Do: (*Model).toggleAll},
	{Keys: []string{"1"}, Label: "1-5", Help: "jump to tab", Icon: "🔢", Doc: "Jumps straight to a tab by its number: `1` Mine, `2` Review requested, `3` Involved, `4` Needs attention, `5` All."}, // handled in Update
	{Keys: []string{"tab", "]"}, Label: "⇥/]", Help: "next tab", Icon: "➡️", Doc: "Moves to the next tab. `shift+tab` or `[` goes back one.", Do: func(m *Model) tea.Cmd { m.setTab(m.tab + 1); return nil }},
	{Keys: []string{"shift+tab", "["}, Label: "⇤/[", Help: "prev tab", Icon: "⬅️", Doc: "Moves to the previous tab.", Hidden: true, Do: func(m *Model) tea.Cmd { m.setTab(m.tab - 1); return nil }},
	{Keys: []string{"/"}, Help: "filter", Icon: "🔍", Do: func(m *Model) tea.Cmd { return m.filter.Focus() }, Shot: "inbox-filter", Featured: "Find any PR as you type, across titles, repos, authors and branches.", ShotType: "auth",
		Doc: "Narrows the list as you type, matching titles, repositories, authors and branch names. `enter` keeps the filter and returns to the list; `esc` clears it."},
	{Keys: []string{"esc"}, Help: "clear filter", Icon: "🧹", Doc: "Clears the filter and shows the whole tab again.", ShotSetup: []string{"/", "a", "u", "t", "h", "enter"}, When: func(m *Model) bool { return m.filter.Value() != "" },
		Do: func(m *Model) tea.Cmd { m.filter.SetValue(""); m.apply(); return nil }},
	{Keys: []string{"o"}, Help: "browser", Icon: "🌐", Doc: "Opens the selected pull request on github.com.", When: (*Model).hasSelection, Do: func(m *Model) tea.Cmd {
		return openURL(m.selected().URL)
	}},
	{Keys: []string{"r"}, Help: "refresh", Icon: "🔄", Doc: "Reloads the list now. It also refreshes by itself every couple of minutes.", Do: (*Model).load},
	{Keys: []string{"q"}, Help: "quit", Icon: "🚪", Doc: "Quits gh-review. `ctrl+c` quits from anywhere.", Do: func(*Model) tea.Cmd { return tea.Quit }},
}

func openURL(u string) tea.Cmd {
	return func() tea.Msg {
		if err := gh.OpenInBrowser(u); err != nil {
			return ui.ToastMsg{Text: err.Error(), Err: true}
		}
		return ui.ToastMsg{Text: "opened in browser"}
	}
}

func (m *Model) Init() tea.Cmd { return tea.Batch(m.load(), m.spin.Tick) }

func (m *Model) load() tea.Cmd {
	m.loading = true
	return tea.Batch(m.spin.Tick, func() tea.Msg {
		prs, err := m.gh.PullRequests()
		return loadedMsg{prs, err}
	})
}

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case loadedMsg:
		m.loading, m.err = false, msg.err
		if msg.err == nil {
			m.all = msg.prs
			m.apply()
		}
		return tea.Tick(refreshEvery, func(time.Time) tea.Msg { return tickMsg{} })
	case tickMsg:
		return m.load()
	case spinner.TickMsg:
		if !m.loading {
			return nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return cmd
	case tea.KeyPressMsg:
		if m.filter.Focused() {
			return m.updateFilter(msg)
		}
		if k := msg.String(); len(k) == 1 && k[0] >= '1' && int(k[0]-'1') < len(tabs) {
			m.setTab(int(k[0] - '1'))
			return nil
		}
		cmd, _ := keys.Handle(m, msg)
		return cmd
	case ui.ClickMsg:
		switch msg.Kind {
		case "tab":
			m.setTab(msg.Index)
		case "rows":
			m.scroll.Set(m.scroll.Offset+msg.Y, len(m.rows), m.listH())
			e := m.cur()
			switch {
			case e == nil:
			case e.header() && (msg.Double || msg.X < 3): // double-click, or click the ▾ glyph
				return m.toggleFold()
			case msg.Double:
				return m.open()
			}
		}
	case ui.WheelMsg:
		m.scroll.Wheel(msg.Delta, len(m.rows), m.listH())
		m.scroll.Cursor = max(m.scroll.Offset, min(m.scroll.Cursor, m.scroll.Offset+m.listH()-1))
	}
	return nil
}

func (m *Model) updateFilter(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.filter.SetValue("")
		m.filter.Blur()
		m.apply()
		return nil
	case "enter", "down", "up":
		m.filter.Blur()
		return nil
	}
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	m.apply()
	return cmd
}

func (m *Model) apply() {
	// keep the cursor on the same PR / stack across refreshes and folds
	var keep string
	if e := m.cur(); e != nil {
		keep = e.id()
	}
	q := strings.ToLower(m.filter.Value())
	m.visible = m.visible[:0]
	for _, p := range m.all {
		hay := strings.ToLower(fmt.Sprintf("%s %s #%d @%s %s", p.Title, p.Repo, p.Number, p.Author, p.HeadRef))
		if tabs[m.tab].Match(p) && strings.Contains(hay, q) {
			m.visible = append(m.visible, p)
		}
	}
	m.rows = group(m.visible, m.folded)
	cursor := m.scroll.Cursor
	for i, e := range m.rows {
		if e.id() == keep {
			cursor = i
		}
	}
	m.scroll.Set(cursor, len(m.rows), m.listH())
}

func (m *Model) setTab(i int) {
	m.tab = (i + len(tabs)) % len(tabs)
	tabSetting.Set(m.tab)
	m.scroll = ui.Scroll{}
	m.apply()
}

func (m *Model) move(d int) { m.scroll.Move(d, len(m.rows), m.listH()) }

func (m *Model) cur() *entry {
	if m.scroll.Cursor < len(m.rows) {
		return &m.rows[m.scroll.Cursor]
	}
	return nil
}

func (m *Model) hasSelection() bool       { e := m.cur(); return e != nil && !e.header() }
func (m *Model) inStack() bool            { e := m.cur(); return e != nil && e.stack != nil }
func (m *Model) selected() gh.PullRequest { return *m.cur().pr }

func (m *Model) stacks() (n int) {
	for _, e := range m.rows {
		if e.header() {
			n++
		}
	}
	return
}

func (m *Model) toggleFold() tea.Cmd {
	e := m.cur()
	k := e.stack.Key
	m.folded[k] = !m.folded[k]
	if m.folded[k] { // collapse onto the header
		for i, r := range m.rows {
			if r.header() && r.stack.Key == k {
				m.scroll.Cursor = i
			}
		}
	}
	m.apply()
	return nil
}

func (m *Model) toggleAll() tea.Cmd {
	fold := false
	for _, e := range m.rows {
		if e.header() && !e.stack.Folded {
			fold = true
		}
	}
	for _, e := range m.rows {
		if e.header() {
			m.folded[e.stack.Key] = fold
		}
	}
	if e := m.cur(); fold && e != nil && e.nested() {
		for i, r := range m.rows {
			if r.header() && r.stack.Key == e.stack.Key {
				m.scroll.Cursor = i
			}
		}
	}
	m.apply()
	return nil
}

func (m *Model) open() tea.Cmd {
	if !m.hasSelection() {
		return nil
	}
	return ui.Push(pullrequest.New(m.gh, m.selected()))
}

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h; m.filter.SetWidth(w - 6) }
func (m *Model) listH() int {
	h := m.h - 3 // tabs, blank, header
	if m.filter.Focused() || m.filter.Value() != "" {
		h -= 1 + ui.TextBoxH
	}
	return max(1, h)
}
func (m *Model) Crumb() string { return "inbox" }

// Shots: every tab, plus the tagged keys.
func (m *Model) Shots() []ui.Shot {
	var out []ui.Shot
	for i, t := range tabs {
		out = append(out, ui.Shot{Name: t.Shot, Title: t.Title, Doc: t.Doc, Icon: t.Icon, KeyLabel: strconv.Itoa(i + 1), Pkg: ui.PkgOf(m), Keys: []string{strconv.Itoa(i + 1)}})
	}
	return append(out, ui.Prefixed(keys.Shots(m), "5")...) // on All, so every row is there
}
func (m *Model) Typing() bool { return m.filter.Focused() }
func (m *Model) Help() []ui.HelpSection {
	if m.filter.Focused() {
		return []ui.HelpSection{{Title: "Filter", Items: []ui.HelpItem{{Key: "⏎", Desc: "apply", Bar: true}, {Key: "esc", Desc: "clear", Bar: true}}}}
	}
	return []ui.HelpSection{keys.Section(m, "Inbox")}
}

// ---- view ----

func (m *Model) View() *lipgloss.Layer {
	root := lipgloss.NewLayer(strings.Repeat("\n", m.h-1))
	root.AddLayers(m.tabBar()...)
	ws := widths(m.w - 2)
	header := m.row(ws, func(c Column) ui.Line { return ui.L(ui.S(c.Title, ui.Dim.Bold(true))) }, nil)
	root.AddLayers(lipgloss.NewLayer(header).X(1).Y(2))

	lh := m.listH()
	var lines []string
	switch {
	case m.err != nil:
		lines = append(lines, "", ui.L(ui.S("  ✗ "+m.err.Error(), ui.FgS(ui.Red))).Render(m.w-2, nil))
	case m.loading && len(m.all) == 0:
		lines = append(lines, "", ui.L(ui.S("  "+m.spin.View()+" ", lipgloss.NewStyle()), ui.S("loading pull requests…", ui.Dim)).Render(m.w-2, nil))
	case len(m.rows) == 0:
		lines = append(lines, "", ui.L(ui.S("  nothing here ✨", ui.Dim)).Render(m.w-2, nil))
	}
	from, to := m.scroll.Window(len(m.rows), lh)
	for i := from; i < to; i++ {
		lines = append(lines, m.entryRow(ws, m.rows[i], i == m.scroll.Cursor))
	}
	root.AddLayers(lipgloss.NewLayer(ui.FitLines(lines, m.w-2, lh)).X(1).Y(3).ID(ui.Zone("rows", 0)))
	if m.filter.Focused() || m.filter.Value() != "" {
		box := ui.TextBox(m.filter.View(), m.w-2, m.filter.Focused(), "filter")
		root.AddLayers(lipgloss.NewLayer(box).X(1).Y(m.h - 1 - ui.TextBoxH))
	}
	return root
}

// entryRow renders a list row from the column table: stack headers use each
// column's Stack summary, nested PRs get a tree glyph in the Tree column.
func (m *Model) entryRow(ws []int, e entry, selected bool) string {
	var bg color.Color
	switch {
	case selected:
		bg = ui.BgSelect
	case e.header():
		bg = ui.BgRaised
	}
	return m.row(ws, func(c Column) ui.Line {
		switch {
		case e.header() && c.Stack == nil:
			return nil
		case e.header():
			return c.Stack(e.stack)
		case e.nested() && c.Tree:
			return append(ui.L(treeGlyph(e)), c.Cell(*e.pr)...)
		}
		return c.Cell(*e.pr)
	}, bg)
}

func (m *Model) row(ws []int, cell func(Column) ui.Line, bgc color.Color) string {
	var b strings.Builder
	gap := ui.L(ui.Gap(2)).Render(2, bgc)
	for i, c := range columns {
		if ws[i] < 0 {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(gap)
		}
		b.WriteString(cell(c).RenderAligned(ws[i], bgc, c.Align))
	}
	return b.String()
}

func (m *Model) tabBar() []*lipgloss.Layer {
	var out []*lipgloss.Layer
	x := 1
	for i, t := range tabs {
		n := 0
		for _, p := range m.all {
			if t.Match(p) {
				n++
			}
		}
		label := ui.L(ui.S(" "+t.Title+" ", ui.Soft), ui.S(fmt.Sprintf("%d ", n), ui.Dim))
		var bg color.Color
		if i == m.tab {
			label = ui.L(ui.S(" "+t.Title+" ", ui.FgS(ui.Bg).Bold(true)), ui.S(fmt.Sprintf("%d ", n), ui.FgS(ui.BgRaised)))
			bg = ui.Blue
		}
		s := label.Render(label.Width(), bg)
		out = append(out, lipgloss.NewLayer(s).X(x).Y(0).ID(ui.Zone("tab", i)))
		x += label.Width() + 1
	}
	if m.loading && len(m.all) > 0 {
		out = append(out, lipgloss.NewLayer(m.spin.View()+ui.Dim.Render(" refreshing")).X(x+1).Y(0))
	}
	return out
}

// Link is the selected pull request's, for y.
func (m *Model) Link() (string, string) {
	if !m.hasSelection() {
		return "", ""
	}
	return m.selected().URL, "pull request"
}

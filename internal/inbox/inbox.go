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
	list    ui.List
	loading bool
	err     error
	spin    spinner.Model
	filter  ui.Search
	w, h    int
}

// tabSetting remembers the tab you were on, across runs.
var tabSetting = state.Setting[int]{Key: "inbox.tab"}

func New(c *gh.Client) *Model {
	return &Model{gh: c, loading: true, filter: ui.NewSearch("filter", "filter by title, repo, author…"), folded: map[string]bool{}, tab: tabSetting.Get(0) % len(tabs),
		spin: spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(ui.FgS(ui.Blue)))}
}

var keys = append(ui.ListKeys(func(m *Model) *ui.List { return &m.list }, "pull requests"), ui.Keymap[*Model]{
	{Keys: []string{"enter", "l"}, Help: "open", Icon: "📂", Label: "⏎", When: (*Model).hasSelection, Do: (*Model).open, Shot: "pr",
		Doc: "Opens the pull request on its [conversation](@pullrequest/conversation). `l` works too, and so does double-clicking a row."},
	{Keys: []string{"enter", "l", "space"}, Help: "fold stack", Icon: "🥞", Label: "space", When: (*Model).inStack, Do: (*Model).toggleFold, Shot: "inbox-stack-folded", Featured: "Stacked PRs are grouped and summarised: worst CI, approvals, threads and size of the whole stack in one row.",
		Doc: "Stacked pull requests (each one based on the previous one's branch) are grouped under a stack row that summarises the whole stack: worst CI, approvals, threads and total size. Fold it to a single row with `space`; `z` folds every stack."},
	{Keys: []string{"z"}, Help: "fold all", Icon: "🗜️", Doc: "Folds every stack to a single row, or unfolds them all again.", When: func(m *Model) bool { return m.stacks() > 0 }, Do: (*Model).toggleAll},
	{Keys: []string{"1"}, Label: "1-5", Help: "jump to tab", Icon: "🔢", Doc: "Jumps straight to a tab by its number: `1` Mine, `2` Review requested, `3` Involved, `4` Needs attention, `5` All."}, // handled in Update
	{Keys: []string{"tab", "]"}, Label: "⇥/]", Help: "next tab", Icon: "➡️", Doc: "Moves to the next tab. `shift+tab` or `[` goes back one.", Do: func(m *Model) tea.Cmd { m.setTab(m.tab + 1); return nil }},
	{Keys: []string{"shift+tab", "["}, Label: "⇤/[", Help: "prev tab", Icon: "⬅️", Doc: "Moves to the previous tab.", Hidden: true, Do: func(m *Model) tea.Cmd { m.setTab(m.tab - 1); return nil }},
	{Keys: []string{"/"}, Help: "filter", Icon: "🔍", Do: func(m *Model) tea.Cmd { cmd := m.filter.Open(); m.resize(); return cmd }, Shot: "inbox-filter", Featured: "Find any PR as you type, across titles, repos, authors and branches.", ShotType: "auth",
		Doc: "Narrows the list as you type, matching titles, repositories, authors and branch names. `enter` keeps the filter and returns to the list; `esc` clears it."},
	{Keys: []string{"esc"}, Help: "clear filter", Icon: "🧹", Doc: "Clears the filter and shows the whole tab again.", ShotSetup: []string{"/", "a", "u", "t", "h", "enter"}, When: func(m *Model) bool { return m.filter.Query() != "" },
		Do: func(m *Model) tea.Cmd { m.filter.Clear(); m.resize(); m.apply(); return nil }},
	{Keys: []string{"o"}, Help: "browser", Icon: "🌐", Doc: "Opens the selected pull request on github.com.", When: (*Model).hasSelection, Do: func(m *Model) tea.Cmd {
		return openURL(m.selected().URL)
	}},
	{Keys: []string{"r"}, Help: "refresh", Icon: "🔄", Doc: "Reloads the list now. It also refreshes by itself every couple of minutes.", Do: (*Model).load},
	{Keys: []string{"q"}, Help: "quit", Icon: "🚪", Doc: "Quits gh-review. `ctrl+c` quits from anywhere.", Do: func(*Model) tea.Cmd { return tea.Quit }},
}...)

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
		if m.filter.Typing() {
			cmd, changed := m.filter.Update(msg)
			m.resize()
			if changed {
				m.apply()
			}
			return cmd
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
			m.list.Click(msg.Y)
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
		m.list.Wheel(msg.Delta)
	}
	return nil
}

func (m *Model) apply() {
	// keep the cursor on the same PR / stack across refreshes and folds
	var keep string
	if e := m.cur(); e != nil {
		keep = e.id()
	}
	m.visible = m.visible[:0]
	for _, p := range m.all {
		if tabs[m.tab].Match(p) && m.filter.Match(p.Title, p.Repo, fmt.Sprintf("#%d", p.Number), "@"+p.Author, p.HeadRef) {
			m.visible = append(m.visible, p)
		}
	}
	m.rows = group(m.visible, m.folded)
	m.list.Layout(len(m.rows), nil)
	for i, e := range m.rows {
		if e.id() == keep {
			m.list.Set(i)
		}
	}
}

func (m *Model) setTab(i int) {
	m.tab = (i + len(tabs)) % len(tabs)
	tabSetting.Set(m.tab)
	m.list = ui.List{}
	m.resize()
	m.apply()
}

func (m *Model) cur() *entry {
	if m.list.Cursor < len(m.rows) {
		return &m.rows[m.list.Cursor]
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
				m.list.Cursor = i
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
				m.list.Cursor = i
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

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h; m.filter.SetWidth(w - 2); m.resize() }

// resize fits the list between the column header and the filter, if shown.
func (m *Model) resize() {
	h := m.h - 3 // tabs, blank, header
	if m.filter.Shown() {
		h -= m.filter.Height()
	}
	m.list.Resize(h)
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
func (m *Model) Typing() bool { return m.filter.Typing() }
func (m *Model) Help() []ui.HelpSection {
	if m.filter.Typing() {
		return []ui.HelpSection{{Title: "Filter", Items: []ui.HelpItem{{Key: "⏎", Desc: "apply", Bar: true}, {Key: "esc", Desc: "clear", Bar: true}}}}
	}
	return []ui.HelpSection{keys.Section(m, "Inbox")}
}

// ---- view ----

func (m *Model) View() *lipgloss.Layer {
	w := m.w - 2
	root := lipgloss.NewLayer(strings.Repeat("\n", m.h-1))
	root.AddLayers(m.tabBar()...)
	ws := table.Widths(w)
	root.AddLayers(lipgloss.NewLayer(table.Header(ws)).X(1).Y(2))

	var body string
	switch {
	case m.err != nil:
		body = "\n" + ui.Failed(m.err, w)
	case m.loading && len(m.all) == 0:
		body = strings.Join(table.Skeleton(ws, min(m.list.Height(), 12), 3), "\n")
	case len(m.rows) == 0:
		body = "\n" + ui.Empty("nothing here ✨", w)
	default:
		body = m.list.View(w, func(i int, sel bool) []string {
			var bg color.Color
			switch {
			case sel:
				bg = ui.BgSelect
			case m.rows[i].header():
				bg = ui.BgRaised
			}
			return []string{table.Row(ws, m.rows[i], bg)}
		})
	}
	root.AddLayers(lipgloss.NewLayer(body).X(1).Y(3).ID(ui.Zone("rows", 0)))
	if m.filter.Shown() {
		root.AddLayers(lipgloss.NewLayer(m.filter.View(w)).X(1).Y(m.h - m.filter.Height()))
	}
	return root
}

func (m *Model) tabBar() []*lipgloss.Layer {
	t := ui.Tabs{Zone: "tab", Active: m.tab}
	for _, tab := range tabs {
		n := 0
		for _, p := range m.all {
			if tab.Match(p) {
				n++
			}
		}
		t.Items = append(t.Items, ui.Tab{Title: tab.Title, Count: n})
	}
	out := t.Layers(1, 0)
	if m.loading && len(m.all) > 0 {
		out = append(out, lipgloss.NewLayer(m.spin.View()+ui.Dim.Render(" refreshing")).X(1+t.Width()+1).Y(0))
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

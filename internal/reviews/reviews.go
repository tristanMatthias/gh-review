// Package reviews is the dashboard: every pull request you're involved in, with
// CI, review and conversation status at a glance.
package reviews

import (
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest"
	"github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

type (
	loadedMsg struct {
		prs []gh.PullRequest
		err error
	}
)

type Model struct {
	gh      *gh.Client
	all     []gh.PullRequest
	visible []gh.PullRequest
	rows    []entry
	folded  ui.Folds // stack key → folded
	tab     int
	list    ui.List
	reload  ui.Reload
	err     error
	filter  ui.Search
	past    history // for All
	w, h    int
}

// tabSetting remembers the tab you were on, across runs.
var tabSetting = state.Setting[int]{Key: "reviews.tab"}

func New(c *gh.Client) *Model {
	return &Model{gh: c, reload: ui.Reload{Loading: true}, filter: ui.NewSearch("filter", "filter by title, repo, author…"), folded: ui.Folds{}, tab: tabSetting.Get(0) % len(tabs)}
}

var keys = slices.Concat(ui.ListKeys(func(m *Model) *ui.List { return &m.list }, "pull requests"),
	ui.TabKeys(len(tabs), func(m *Model) int { return m.tab }, (*Model).setTab, "`1` Mine, `2` Review requested, `3` Involved, `4` Needs attention, `5` All"),
	ui.Keymap[*Model]{
		{Key: ui.K.Nav.Open, Help: "open", Icon: "📂", Label: "⏎", When: (*Model).hasSelection, Do: (*Model).open, Shot: "pr",
			Doc: "Opens the pull request on its [conversation](@pullrequest/conversation). `l` works too, and so does double-clicking a row."},
		{Key: ui.K.Reviews.FoldStack, Help: "fold stack", Icon: "🥞", When: (*Model).inStack, Do: (*Model).toggleFold, Shot: "reviews-stack-folded", Featured: "Stacked PRs are grouped and summarised: worst CI, approvals, threads and size of the whole stack in one row.",
			Doc: "Stacked pull requests (each one based on the previous one's branch) are grouped under a stack row that summarises the whole stack: worst CI, approvals, threads and total size. Fold it to a single row with `space`; `z` folds every stack."},
		{Key: ui.K.List.FoldAll, Help: "fold all", Icon: "🗜️", Doc: "Folds every stack to a single row, or unfolds them all again.", When: func(m *Model) bool { return m.stacks() > 0 }, Do: (*Model).toggleAll},
		{Key: ui.K.List.Search, Help: "filter", Icon: "🔍", Do: func(m *Model) tea.Cmd { cmd := m.filter.Open(); m.resize(); return cmd }, Shot: "reviews-filter", Featured: "Find any PR as you type, across titles, repos, authors and branches.", ShotType: "auth",
			Doc: "Narrows the list as you type, matching titles, repositories, authors and branch names. `enter` keeps the filter and returns to the list; `esc` clears it."},
		{Key: ui.K.Nav.Cancel, Help: "clear filter", Icon: "🧹", Doc: "Clears the filter and shows the whole tab again.", ShotSetup: []string{"/", "a", "u", "t", "h", "enter"}, When: func(m *Model) bool { return m.filter.Query() != "" },
			Do: func(m *Model) tea.Cmd { m.filter.Clear(); m.resize(); m.apply(); return m.find() }},
		{Key: ui.K.List.Refresh, Help: "refresh", Icon: "🔄", Doc: "Reloads the list now. It also refreshes by itself every couple of minutes.", Do: (*Model).load},
		{Key: ui.K.App.Quit, Help: "quit", Icon: "🚪", Doc: "Quits gh-review. `ctrl+c` quits from anywhere.", Do: func(*Model) tea.Cmd { return tea.Quit }},
	})

func (m *Model) Init() tea.Cmd { return m.load() }

func (m *Model) load() tea.Cmd { return m.reload.Start(m.get) }

func (m *Model) get() tea.Msg {
	prs, err := m.gh.PullRequests()
	return loadedMsg{prs, err}
}

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	cmd := m.update(msg)
	return tea.Batch(cmd, m.more())
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case loadedMsg:
		m.err = msg.err
		if msg.err == nil {
			m.all = msg.prs
			m.apply()
		}
		again := m.reload.Done(m.get)
		if m.past.started { // what's been merged or closed since
			return tea.Batch(again, m.fetch(m.filter.Query(), ""))
		}
		return again
	case historyMsg:
		return m.found(msg)
	case findMsg:
		if m.onAll() && msg.words == m.filter.Query() && msg.words != m.past.words {
			return m.fetch(msg.words, "")
		}
		return nil
	case ui.ReloadMsg:
		if m.reload.Due(msg) {
			return m.load()
		}
		return nil
	case ui.WroteMsg:
		if msg.Marks { // they don't show here
			return nil
		}
		return m.load()
	case tea.KeyPressMsg:
		if m.filter.Typing() {
			cmd, changed := m.filter.Update(msg)
			m.resize()
			if changed {
				m.apply()
				return tea.Batch(cmd, m.find())
			}
			return cmd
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
			case table.At(msg.X, m.w-2) == "CI" && m.hasSelection(): // straight to its checks
				return ui.Push(pullrequest.New(m.gh, m.selected()).ShowChecks())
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
	from := m.all
	if m.onAll() {
		from = m.everything()
	}
	for _, p := range from {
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
	k := m.cur().stack.Key
	if m.folded.Toggle(k) { // collapse onto the header
		m.landOn(k)
	}
	m.apply()
	return nil
}

func (m *Model) toggleAll() tea.Cmd {
	var keys []string
	for _, e := range m.rows {
		if e.header() {
			keys = append(keys, e.stack.Key)
		}
	}
	if e := m.cur(); m.folded.All(keys) && e != nil && e.nested() {
		m.landOn(e.stack.Key)
	}
	m.apply()
	return nil
}

// landOn puts the cursor on stack k's header row.
func (m *Model) landOn(k string) {
	m.list.Land(func(i int) bool { return m.rows[i].header() && m.rows[i].stack.Key == k })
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
func (m *Model) Crumb() string { return "reviews" }

// Shots: every tab, plus the tagged keys.
func (m *Model) Shots() []ui.Shot {
	var out []ui.Shot
	for i, t := range tabs {
		out = append(out, ui.Shot{Name: t.Shot, Title: t.Title, Doc: t.Doc, Icon: t.Icon, KeyLabel: strconv.Itoa(i + 1), Pkg: ui.PkgOf(m), Keys: []string{ui.K.Tabs.Jump[i]}})
	}
	return append(out, ui.Prefixed(keys.Shots(m), ui.K.Tabs.Jump[len(tabs)-1])...) // on All, so every row is there
}
func (m *Model) Typing() bool { return m.filter.Typing() }
func (m *Model) Help() []ui.HelpSection {
	if m.filter.Typing() {
		return []ui.HelpSection{{Title: "Filter", Items: []ui.HelpItem{{Key: ui.K.Field.Accept.Label(), Desc: "apply", Bar: true}, {Key: ui.K.Field.Cancel.Label(), Desc: "clear", Bar: true}}}}
	}
	return []ui.HelpSection{keys.Section(m, "Reviews")}
}

// ---- view ----

func (m *Model) View() *lipgloss.Layer {
	w := m.w - 2
	root := ui.Canvas(m.h)
	root.AddLayers(m.tabBar()...)
	ws := table.Widths(m.list.Inner(w)) // a column for the scrollbar, if any
	root.AddLayers(lipgloss.NewLayer(table.Header(ws)).X(1).Y(2))

	var body string
	switch {
	case m.err != nil:
		body = "\n" + ui.Failed(m.err, w)
	case m.reload.Loading && len(m.all) == 0:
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
			return []string{m.filter.Paint(table.Row(ws, m.rows[i], bg))}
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
	for i, tab := range tabs {
		n := 0
		for _, p := range m.all {
			if tab.Match(p) {
				n++
			}
		}
		if i == len(tabs)-1 {
			n = max(len(m.everything()), m.past.total)
		}
		t.Items = append(t.Items, ui.Tab{Title: tab.Title, Count: n})
	}
	out := t.Layers(1, 0)
	if older := m.onAll() && m.past.loading; older || m.reload.Loading && len(m.all) > 0 {
		busy := ui.Busy(map[bool]string{true: "loading older ones", false: "refreshing"}[older && !m.reload.Loading])
		out = append(out, lipgloss.NewLayer(busy.Render(busy.Width(), nil)).X(1+t.Width()+1).Y(0))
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

// PR is the selected pull request.
func (m *Model) PR() (gh.PullRequest, bool) {
	if !m.hasSelection() {
		return gh.PullRequest{}, false
	}
	return m.selected(), true
}

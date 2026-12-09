// Package activity is the feed: recent discussion across every pull request
// you're involved in, newest first, with what needs your attention flagged.
package activity

import (
	"fmt"
	"image/color"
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

const (
	refreshEvery = 2 * time.Minute
	previewLines = 2
	rowH         = 1 + previewLines + 1 // meta, preview, spacer
	iconW        = 9                    // " ● 🔔 🧵 "
)

type (
	loadedMsg struct {
		acts []gh.Activity
		me   string
		err  error
	}
	tickMsg    struct{}
	changedMsg struct{ text string }
)

type Model struct {
	gh       *gh.Client
	acts     []gh.Activity
	me       string
	entries  []entry // everything, classified
	visible  []int   // indices into entries
	filter   int
	hideBots bool
	scroll   ui.Scroll
	seen     time.Time // marks "new" for this session
	active   bool
	loading  bool
	err      error
	spin     spinner.Model
	w, h     int
}

// Remembered across runs.
var (
	filterSetting   = statedir.Setting[int]{Key: "activity.filter"}
	hideBotsSetting = statedir.Setting[bool]{Key: "activity.hideBots"}
)

func New(c *gh.Client) *Model {
	return &Model{gh: c, seen: loadSeen(), loading: true,
		filter: filterSetting.Get(0) % len(filters), hideBots: hideBotsSetting.Get(false),
		spin: spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(ui.FgS(ui.Blue)))}
}

var keys = ui.Keymap[*Model]{
	{Keys: []string{"j", "down"}, Label: "j/k", Help: "move", Icon: "↕️", Doc: "Moves the selection through the feed.", Do: func(m *Model) tea.Cmd { m.move(1); return nil }},
	{Keys: []string{"k", "up"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-1); return nil }},
	{Keys: []string{"ctrl+d", "pgdown"}, Label: "^d/^u", Help: "half page", Icon: "⏬", Doc: "Moves half a screen at a time. `ctrl+u` goes back up.", Hidden: true, Do: func(m *Model) tea.Cmd { m.move(m.listRows() / 2); return nil }},
	{Keys: []string{"ctrl+u", "pgup"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-m.listRows() / 2); return nil }},
	{Keys: []string{"g", "home"}, Label: "g/G", Help: "top / bottom", Icon: "⏫", Doc: "Jumps to the newest item with `g`, or the oldest with `G`.", Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-1 << 20); return nil }},
	{Keys: []string{"G", "end"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(1 << 20); return nil }},
	{Keys: []string{"enter", "l"}, Help: "open", Icon: "📂", Label: "⏎", When: (*Model).hasSelection, Do: (*Model).open, Shot: "activity-open",
		Doc: "Opens the pull request with the [conversation](@pullrequest/conversation) scrolled to that comment."},
	{Keys: []string{"r"}, Help: "reply", Icon: "↩️", When: (*Model).hasSelection, Do: (*Model).reply, Shot: "activity-reply", Featured: "Answer a comment straight from the feed, without opening anything.", ShotType: "Thanks, that looks right to me.",
		Doc: "Replies without leaving the feed: in the thread for review comments, on the pull request otherwise. `ctrl+s` posts."},
	{Keys: []string{"x"}, Help: "resolve", Icon: "✅", Doc: "Resolves the selected comment's review thread, or reopens it if it's resolved. A resolved thread stops needing you.", When: func(m *Model) bool { return m.hasSelection() && m.cur().Thread != nil }, Do: (*Model).toggleResolved},
	{Keys: []string{"f"}, Label: "f/F", Help: "filter", Icon: "🎚️", Doc: "Cycles the filters: Needs you, Mentions, Your PRs, Your threads, By you and All. `F` goes backwards.", Do: func(m *Model) tea.Cmd { m.setFilter(m.filter + 1); return nil }},
	{Keys: []string{"F"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.setFilter(m.filter - 1); return nil }},
	{Keys: []string{"b"}, Help: "bots", Icon: "🤖", Do: func(m *Model) tea.Cmd {
		m.hideBots = !m.hideBots
		hideBotsSetting.Set(m.hideBots)
		m.apply()
		return nil
	}, Shot: "activity-bots-hidden",
		Doc: "Hides comments from bots (CI reports, coverage, dependency updates). Press `b` again to bring them back."},
	{Keys: []string{"m"}, Help: "mark read", Icon: "👀", Doc: "Marks everything in the feed read, clearing the blue dots.", Do: (*Model).markRead},
	{Keys: []string{"o"}, Help: "browser", Icon: "🌐", Doc: "Opens the selected comment on github.com.", When: (*Model).hasSelection, Do: func(m *Model) tea.Cmd { return browse(m.cur().URL) }},
	{Keys: []string{"R"}, Help: "refresh", Icon: "🔄", Doc: "Reloads the feed now. It also refreshes by itself every couple of minutes.", Do: (*Model).load},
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

// Activate is called when the page is shown: the visit counts as "seen".
func (m *Model) Activate() tea.Cmd {
	m.active = true
	saveSeen(ui.Now())
	return nil
}

func (m *Model) Deactivate() { m.active = false }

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
			m.classify()
			if m.active {
				saveSeen(ui.Now())
			}
		}
		return tea.Tick(refreshEvery, func(time.Time) tea.Msg { return tickMsg{} })
	case tickMsg:
		return m.load()
	case changedMsg:
		return tea.Batch(ui.Toast("✓ "+msg.text), m.load())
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
		switch msg.Kind {
		case "afilter":
			m.setFilter(msg.Index)
		case "afeed":
			m.scroll.Set(m.scroll.Offset+msg.Y/rowH, len(m.visible), m.listRows())
			if msg.Double {
				return m.open()
			}
		}
	case ui.WheelMsg:
		m.scroll.Wheel(msg.Delta/3, len(m.visible), m.listRows())
		m.scroll.Cursor = max(m.scroll.Offset, min(m.scroll.Cursor, m.scroll.Offset+m.listRows()-1))
	}
	return nil
}

// ---- state ----

func (m *Model) classify() {
	keep := m.curID()
	m.entries = classify(newContext(m.me, m.acts), m.acts, m.seen)
	m.applyKeeping(keep)
}

func (m *Model) apply() { m.applyKeeping(m.curID()) }

func (m *Model) applyKeeping(id string) {
	m.visible = m.visible[:0]
	cursor := 0
	for i, e := range m.entries {
		if (m.hideBots && e.IsBot) || !filters[m.filter].Match(e) {
			continue
		}
		if e.ID == id {
			cursor = len(m.visible)
		}
		m.visible = append(m.visible, i)
	}
	m.scroll.Set(cursor, len(m.visible), m.listRows())
}

func (m *Model) setFilter(i int) {
	m.filter = (i + len(filters)) % len(filters)
	filterSetting.Set(m.filter)
	m.scroll = ui.Scroll{}
	m.apply()
}

func (m *Model) markRead() tea.Cmd {
	m.seen = ui.Now()
	saveSeen(m.seen)
	m.classify()
	return ui.Toast("all caught up")
}

func (m *Model) move(d int)         { m.scroll.Move(d, len(m.visible), m.listRows()) }
func (m *Model) hasSelection() bool { return m.scroll.Cursor < len(m.visible) }
func (m *Model) cur() *entry        { return &m.entries[m.visible[m.scroll.Cursor]] }

func (m *Model) curID() string {
	if m.hasSelection() {
		return m.cur().ID
	}
	return ""
}

// Badge is the count shown on the page tab: things waiting on you.
func (m *Model) Badge() string {
	n := 0
	for _, e := range m.entries {
		if e.needs && !(m.hideBots && e.IsBot) {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// ---- actions ----

// open shows the PR, scrolled to this comment.
func (m *Model) open() tea.Cmd {
	e := m.cur()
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
	e := *m.cur()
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

func (m *Model) toggleResolved() tea.Cmd {
	t := *m.cur().Thread
	verb := map[bool]string{true: "thread resolved", false: "thread reopened"}[!t.IsResolved]
	return m.write(verb, func() error { return m.gh.SetResolved(t.ID, !t.IsResolved) })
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

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h }
func (m *Model) Crumb() string    { return "activity" }

// Shots: every filter, plus the tagged keys.
func (m *Model) Shots() []ui.Shot {
	var out []ui.Shot
	for i, f := range filters {
		out = append(out, ui.Shot{Name: f.Shot, Title: f.Title, Doc: f.Doc, Icon: f.Icon, Featured: f.Featured, KeyLabel: "f", Pkg: ui.PkgOf(m), Keys: ui.Repeat("f", i)})
	}
	return append(out, ui.Prefixed(keys.Shots(m), ui.Repeat("f", len(filters)-1)...)...) // on All
}
func (m *Model) Typing() bool           { return false }
func (m *Model) Help() []ui.HelpSection { return []ui.HelpSection{keys.Section(m, "Activity")} }

func (m *Model) listTop() int  { return 2 }
func (m *Model) listRows() int { return max(1, (m.h-m.listTop())/rowH) }

func (m *Model) View() *lipgloss.Layer {
	root := lipgloss.NewLayer(strings.Repeat("\n", max(0, m.h-1)))
	root.AddLayers(m.chips()...)
	w := m.w - 2
	var lines []string
	switch {
	case m.err != nil:
		lines = append(lines, ui.L(ui.S("  ✗ "+m.err.Error(), ui.FgS(ui.Red))).Render(w, nil))
	case m.loading && len(m.entries) == 0:
		lines = append(lines, ui.L(ui.S("  "+m.spin.View()+" ", lipgloss.NewStyle()), ui.S("gathering activity across your pull requests…", ui.Dim)).Render(w, nil))
	case len(m.visible) == 0:
		lines = append(lines, ui.L(ui.S(map[bool]string{true: "  nothing needs you right now ✨", false: "  nothing here"}[m.filter == 0], ui.Dim)).Render(w, nil))
	}
	from, to := m.scroll.Window(len(m.visible), m.listRows())
	for i := from; i < to; i++ {
		lines = append(lines, m.row(m.entries[m.visible[i]], i == m.scroll.Cursor, w)...)
	}
	return root.AddLayers(lipgloss.NewLayer(ui.FitLines(lines, w, m.h-m.listTop())).X(1).Y(m.listTop()).ID(ui.Zone("afeed", 0)))
}

func (m *Model) row(e entry, selected bool, w int) []string {
	var bg color.Color
	bar := ui.S(" ", lipgloss.NewStyle())
	if selected {
		bg, bar = ui.BgSelect, ui.S("▌", ui.FgS(ui.Blue))
	}
	dot := ui.S("  ", lipgloss.NewStyle())
	if e.unread {
		dot = ui.S("● ", ui.FgS(ui.Blue))
	}
	icons := ui.L(dot, ui.S(e.why.Emoji+" "+kindEmoji(e), lipgloss.NewStyle()))
	cw := w - 1 - iconW
	lead := func(icon ui.Line) string { return ui.L(bar).Render(1, bg) + icon.Render(iconW, bg) }

	authorSt := ui.FgS(e.why.Color).Bold(true)
	if !e.needs && e.why.Attention {
		authorSt = ui.Soft.Bold(true) // answered or resolved: no longer shouting
	}
	meta := ui.L(ui.S("@"+e.Author, authorSt))
	if e.why.Label != "" {
		meta = append(meta, ui.S(" "+e.why.Label, ui.Dim))
	}
	meta = append(meta, ui.S(" · ", ui.FgS(ui.Border)), ui.S(fmt.Sprintf("%s#%d", shortRepo(e.PR.Repo), e.PR.Number), ui.FgS(ui.Cyan)),
		ui.S(" "+e.PR.Title, ui.Soft))
	out := []string{lead(icons) + ui.Spread(meta, ui.L(ui.S(" "+ui.Ago(e.At)+" ", ui.Dim)), cw, bg)}

	var prefix ui.Line
	if t := e.Thread; t != nil {
		file := t.Path[strings.LastIndex(t.Path, "/")+1:]
		prefix = ui.L(ui.S(fmt.Sprintf("%s:%d ", file, t.Line), ui.FgS(ui.Teal)))
		if t.IsResolved {
			prefix = append(prefix, ui.S("✅ ", lipgloss.NewStyle()))
		}
	}
	text := ui.Excerpt(e.Body)
	if text == "" {
		text = map[gh.ActivityKind]string{gh.ActReview: ui.Lookup(ui.ReviewBadges, e.Review).Label}[e.Kind]
	}
	body := ui.Clamp(text, cw-prefix.Width(), previewLines)
	for len(body) < previewLines {
		body = append(body, "")
	}
	for i, l := range body {
		line := ui.L(ui.S(l, ui.Soft))
		if i == 0 {
			line = append(append(ui.Line{}, prefix...), line...)
		}
		out = append(out, lead(nil)+line.Render(cw, bg))
	}
	return append(out, "")
}

func shortRepo(r string) string { return r[strings.Index(r, "/")+1:] }

func (m *Model) chips() []*lipgloss.Layer {
	var out []*lipgloss.Layer
	x := 1
	for i, f := range filters {
		n := 0
		for _, e := range m.entries {
			if f.Match(e) && !(m.hideBots && e.IsBot) {
				n++
			}
		}
		label := ui.L(ui.S(" "+f.Title+" ", ui.Soft), ui.S(fmt.Sprintf("%d ", n), ui.Dim))
		bg := color.Color(ui.BgRaised)
		if i == m.filter {
			label = ui.L(ui.S(" "+f.Title+" ", ui.FgS(ui.Bg).Bold(true)), ui.S(fmt.Sprintf("%d ", n), ui.FgS(ui.BgRaised)))
			bg = ui.Magenta
		}
		out = append(out, lipgloss.NewLayer(label.Render(label.Width(), bg)).X(x).ID(ui.Zone("afilter", i)))
		x += label.Width() + 1
	}
	var status ui.Line
	if m.hideBots {
		status = append(status, ui.S("🤖 bots hidden", ui.Dim))
	}
	if m.loading && len(m.entries) > 0 {
		status = append(status, ui.S("  "+m.spin.View()+" refreshing", ui.Dim))
	}
	if len(status) > 0 {
		out = append(out, lipgloss.NewLayer(status.Render(status.Width(), nil)).X(x+1))
	}
	return out
}

// Link is the selected comment's, for y.
func (m *Model) Link() (string, string) {
	if !m.hasSelection() {
		return "", ""
	}
	return m.cur().URL, "comment"
}

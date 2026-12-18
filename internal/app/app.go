// Package app is the root of the program: top-level pages, each the root of
// a stack of screens, the global chrome (page tabs, breadcrumbs, help,
// toasts), the composer overlay, and mouse routing.
package app

import (
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/gh-review/internal/feedback"
	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/stack"
	"github.com/tristanmatthias/gh-review/internal/store"
	"github.com/tristanmatthias/gh-review/internal/tutorial"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/ui/backdrop"
	"github.com/tristanmatthias/gh-review/internal/update"
	"github.com/tristanmatthias/gh-review/internal/whatsnew"
)

const (
	toastFor    = 4 * time.Second
	doubleClick = 400 * time.Millisecond
)

type (
	toastClearMsg struct{ id int }
)

// Page is a top-level screen with its own tab in the header and a global key.
type Page struct {
	Title, Emoji string
	Key          ui.Key // from ui.K.App
	Screen       ui.Screen
	stack        []ui.Screen // what was open on this page when you left it
}

// Optional page behaviours.
type (
	activator   interface{ Activate() tea.Cmd }
	deactivator interface{ Deactivate() }
	badger      interface{ Badge() string } // e.g. an unread count on the tab
)

type Model struct {
	store    *store.Store
	gh       *gh.Client
	pages    []Page
	page     int
	stack    []ui.Screen // stack[0] is the current page's screen
	composer ui.Composer
	confirm  *ui.ConfirmMsg  // a yes/no question in front of everything
	pick     *ui.Picker      // a list to choose from, in front of everything
	ask      *ui.Asker       // a field to fill in, in front of everything
	desc     *description    // the description being read, in front of everything
	stacked  *stack.Modal    // a pull request's stack, in front of everything
	tour     *tutorial.Tour  // the tutorial, on a pretend project; nil for none
	sandbox  bool            // it's a pretend project: the tutorial can run here
	tourOnly bool            // gh-review was started for the tutorial: leaving it quits
	wantTour bool            // quit to take the tutorial
	bare     bool            // drawing without the tutorial, for it to look at
	offer    *stack.Offer    // to make a chain of branches a GitHub stack
	offered  map[string]bool // the stacks offered this run, by key
	box      *feedback.Box   // ! from anywhere
	start    *gh.Ref         // the pull request to open on
	restart  bool            // quit to run the version just installed
	// shimmering: a frame is on its way for the skeletons on screen
	shimmering bool
	help       ui.Help // the ? overlay
	update     updatePrompt
	news       *whatsnew.News // what's new, in front of everything; nil says nothing
	lastKey    time.Time
	toast      ui.ToastMsg
	toastID    int
	comp       *lipgloss.Compositor
	click      struct {
		zone string
		y    int
		at   time.Time
	}
	w, h int
	body int // the height screens were last sized to

	// for feedback: the last keys pressed, the colours the terminal can
	// show, the last frame drawn, and the names of what's yours
	keys    []string
	profile string
	frame   string
	secrets atomic.Pointer[[]string]
}

func New(st *store.Store, pages ...Page) *Model {
	m := &Model{store: st, gh: st.GH, pages: pages, stack: []ui.Screen{pages[0].Screen}, help: ui.NewHelp(), box: feedback.New(st)}
	if p := update.ResumePage(); p > 0 && p < len(pages) { // back where you were before an update
		m.page, m.stack = p, []ui.Screen{pages[p].Screen}
	}
	return m
}

// Restart is set when gh-review quit to start its new version: the caller
// runs update.Restart(Page()) once the terminal is restored.
func (m *Model) Restart() bool { return m.restart }

// Page is the page on screen.
func (m *Model) Page() int { return m.page }

func (m *Model) top() ui.Screen { return m.stack[len(m.stack)-1] }

// Every page loads up front so tab badges are live before you visit them.
func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.store.Me.Use(), checkUpdate, pollUpdates(), ui.Query(), offerCrash()}
	for _, p := range m.pages {
		cmds = append(cmds, p.Screen.Init())
	}
	if m.start != nil {
		cmds = append(cmds, m.openRef(*m.start))
	}
	return tea.Batch(append(cmds, m.activate())...)
}

// switchTo shows page i as you left it: a PR opened from the reviews is still
// open when you come back from the inbox feed. Pressing the current
// page's key goes back to the page itself.
func (m *Model) switchTo(i int) tea.Cmd {
	if i == m.page {
		m.stack = m.stack[:1]
		return m.activate()
	}
	if d, ok := m.pages[m.page].Screen.(deactivator); ok {
		d.Deactivate()
	}
	m.pages[m.page].stack = m.stack
	m.page, m.stack = i, m.pages[i].stack
	if len(m.stack) == 0 {
		m.stack = []ui.Screen{m.pages[i].Screen}
	}
	return m.activate()
}

func (m *Model) activate() tea.Cmd {
	if a, ok := m.pages[m.page].Screen.(activator); ok {
		return a.Activate()
	}
	return nil
}

// screens is everything that receives broadcasts: every page, plus what's
// open on top of each.
func (m *Model) screens() []ui.Screen {
	out := make([]ui.Screen, 0, len(m.pages)+len(m.stack))
	for i, p := range m.pages {
		out = append(out, p.Screen)
		stack := p.stack
		if i == m.page {
			stack = m.stack
		}
		if len(stack) > 1 {
			out = append(out, stack[1:]...)
		}
	}
	return out
}

func (m *Model) pageKey(msg tea.KeyPressMsg) (int, bool) {
	for i, p := range m.pages {
		if p.Key.Matches(msg) {
			return i, true
		}
	}
	return 0, false
}

// Update runs update, then keeps skeletons shimmering while any are on
// screen (see ui.SkelBar).
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(ui.FrameMsg); ok {
		ui.Advance()
		if m.shimmering = ui.Animating(); m.shimmering {
			return m, ui.NextFrame()
		}
		return m, nil
	}
	_, cmd := m.handle(msg)
	cmd = tea.Batch(cmd, m.store.Sync())
	m.offerStack()
	m.checkTour()
	cmd = tea.Batch(cmd, m.news.Check(m.calm(), ui.Route(m.top()), m.shows, m.w))
	if m.w > 0 && m.body != m.bodyH() { // zen mode came or went
		m.resize()
	}
	// one frame after anything, even if nothing animated last frame: the
	// screen this shows may (coming back to the sea); the tick stops by
	// itself if not
	if !m.shimmering {
		m.shimmering = true
		cmd = tea.Batch(cmd, ui.NextFrame())
	}
	return m, cmd
}

func (m *Model) handle(msg tea.Msg) (tea.Model, tea.Cmd) {
	if ui.Answer(msg) { // the terminal's colours: the palette is mixed from them
		return m, nil
	}
	if cmd, ok := m.store.Update(msg); ok {
		return m, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.resize()
		return m, nil
	case tea.ColorProfileMsg:
		m.profile = msg.Profile.String()
	case crashedMsg:
		s := m.snapshot()
		s.Crash, s.Error = &msg.Crash, ""
		return m, m.box.Report(s)
	case updateFoundMsg:
		if m.zen() { // not now: it's found again in a few minutes
			return m, nil
		}
		if msg.rel.Tag == m.update.shown || m.update.open {
			return m, nil
		}
		m.update = updatePrompt{rel: msg.rel, open: true, shown: msg.rel.Tag}
		return m, nil
	case whatsnew.ReadyMsg:
		m.news.Show(msg, m.calm() && time.Since(m.lastKey) > handsOff, m.shows)
		return m, nil
	case whatsnew.LoadedMsg:
		m.news.Loaded(msg)
		return m, nil
	case ui.ReleasesMsg:
		return m, m.news.Releases()
	case updateTickMsg:
		return m, tea.Batch(checkUpdate, pollUpdates())
	case updateDoneMsg:
		return m, m.updateDone(msg)
	case ui.PushMsg:
		msg.Screen.SetSize(m.w, m.bodyH())
		m.stack = append(m.stack, msg.Screen)
		return m, msg.Screen.Init()
	case ui.PopMsg:
		if len(m.stack) == 1 {
			return m, tea.Quit
		}
		m.stack = m.stack[:len(m.stack)-1]
		return m, nil
	case ui.ConfirmMsg:
		m.confirm = &msg
		return m, nil
	case ui.PickMsg:
		m.pick = ui.NewPicker(msg)
		return m, nil
	case ui.AskMsg:
		var cmd tea.Cmd
		m.ask, cmd = ui.NewAsker(msg)
		return m, cmd
	case foundMsg:
		return m, m.found(msg)
	case tutorial.LeaveMsg:
		return m, m.leaveTour()
	case stack.OpenMsg:
		return m, m.openInStack(msg.PR)
	case stack.AskMsg:
		return m, m.askToStack(msg)
	case stack.MakeMsg:
		return m, m.store.MakeStack(msg.Stack)
	case stack.MadeMsg:
		return m, m.made(msg)
	case store.ChangedMsg:
		m.described() // then on to every screen
		m.restack()
		names := m.private()
		m.secrets.Store(&names)
	case tea.PasteMsg:
		if m.box.Open() {
			return m, m.box.Update(msg)
		}
		if m.ask != nil {
			return m, m.askUpdate(msg)
		}
		if ref, ok := gh.ParseRef(msg.Content); ok && !m.modal() && !m.top().Typing() { // just paste a link
			return m, m.openRef(ref)
		}
	case ui.ComposeMsg:
		return m, m.composer.Start(ui.ComposeRequest(msg), m.w, m.h)
	case ui.ToastMsg:
		m.toast, m.toastID = msg, m.toastID+1
		id := m.toastID
		return m, tea.Tick(toastFor, func(time.Time) tea.Msg { return toastClearMsg{id} })
	case toastClearMsg:
		if msg.id == m.toastID {
			m.toast = ui.ToastMsg{}
		}
		return m, nil
	case tea.KeyPressMsg:
		m.lastKey = time.Now()
		if ui.K.App.ForceQuit.Matches(msg) {
			m.box.Keep()
			return m, tea.Quit
		}
		if cmd, taken := m.tourKey(msg); taken {
			return m, cmd
		}
		if m.news.Open() {
			return m, m.news.Update(msg, m.w)
		}
		if c := m.confirm; c != nil { // modal: y or enter goes ahead, anything else cancels
			m.confirm = nil
			if ui.K.Dialog.Yes.Matches(msg) {
				return m, c.Do
			}
			return m, nil
		}
		if m.box.Open() {
			return m, m.box.Update(msg)
		}
		if m.composer.Failed() && ui.K.App.Feedback.Matches(msg) {
			return m, m.report(m.composer.Error())
		}
		if m.composer.Open {
			return m, m.composer.Update(msg)
		}
		if p := m.pick; p != nil {
			cmd, done := p.Update(msg)
			if done {
				m.pick = nil
			}
			return m, cmd
		}
		if m.ask != nil {
			return m, m.askUpdate(msg)
		}
		if m.desc != nil {
			cmd, done := m.desc.Update(msg)
			if done {
				m.desc = nil
			}
			return m, cmd
		}
		if m.stacked != nil {
			cmd, done := m.stacked.Update(msg)
			if done {
				m.stacked = nil
			}
			return m, cmd
		}
		if m.offer != nil {
			cmd, done := m.offer.Update(msg)
			if done {
				m.offer = nil
			}
			return m, cmd
		}
		if m.update.open {
			return m, m.updateKey(msg)
		}
		if m.help.Open { // the overlay is modal: it takes every key
			return m, m.help.Update(msg)
		}
		if m.top().Typing() {
			return m, m.top().Update(msg)
		}
		m.pressed(msg)
		if ui.K.App.Feedback.Matches(msg) {
			return m, m.feedback()
		}
		if ui.K.App.Help.Matches(msg) {
			m.help.Show()
			return m, nil
		}
		if i, ok := m.pageKey(msg); ok {
			return m, m.switchTo(i)
		}
		if l, ok := m.top().(ui.Linker); ok { // y and o: the same link
			switch {
			case ui.K.App.CopyLink.Matches(msg):
				return m, ui.CopyLink(l.Link())
			case ui.K.App.Open.Matches(msg):
				return m, ui.OpenLink(l.Link())
			}
		}
		if ui.K.App.GoTo.Matches(msg) {
			return m, m.askRef()
		}
		if cmd, ok := m.step(msg); ok {
			return m, cmd
		}
		if p, ok := m.top().(ui.OnPR); ok {
			for _, a := range onPR {
				if a.key.Matches(msg) {
					pr, ok := p.PR()
					if !ok {
						return m, ui.Toast("no pull request selected")
					}
					return m, a.do(m, pr)
				}
			}
		}
		return m, m.top().Update(msg)
	case tea.MouseClickMsg:
		if m.box.Open() && msg.Button == tea.MouseLeft {
			return m, m.feedbackClick(msg)
		}
		if m.desc != nil && !m.composer.Open && msg.Button == tea.MouseLeft {
			return m, m.descriptionClick(msg)
		}
		if m.modal() && !m.help.Open || msg.Button != tea.MouseLeft {
			return m, nil
		}
		if m.help.Open { // click anywhere closes it
			m.help.Open = false
			return m, nil
		}
		return m, m.routeMouse(msg.X, msg.Y, 0)
	case tea.MouseWheelMsg:
		delta := map[tea.MouseButton]int{tea.MouseWheelUp: -3, tea.MouseWheelDown: 3}[msg.Button]
		if m.desc != nil {
			m.desc.Wheel(delta)
			return m, nil
		}
		if delta == 0 || m.modal() {
			return m, nil
		}
		return m, m.routeMouse(msg.X, msg.Y, delta)
	}

	// Everything else (async results, spinner ticks, cursor blinks) fans out
	// to the composer and every screen; each one ignores what isn't its own.
	var cmds []tea.Cmd
	if m.composer.Open || m.composer.Waiting() {
		cmds = append(cmds, m.composer.Update(msg))
	}
	cmds = append(cmds, m.box.Update(msg)) // what it's sending answers whenever it does
	if m.ask != nil {
		cmds = append(cmds, m.askUpdate(msg))
	}
	for _, s := range m.screens() {
		cmds = append(cmds, s.Update(msg))
	}
	return m, tea.Batch(cmds...)
}

// onPR is what the app's own keys do with the pull request on screen, or
// the one selected in a list.
var onPR = []struct {
	key ui.Key
	do  func(*Model, gh.PullRequest) tea.Cmd
}{
	{ui.K.App.CopyBranch, func(_ *Model, pr gh.PullRequest) tea.Cmd { return ui.CopyBranch(pr) }},
	{ui.K.App.Describe, (*Model).describe},
	{ui.K.Stack.Show, (*Model).showStack},
}

// modal is whether something in front of the screen has the keys.
func (m *Model) modal() bool {
	return m.composer.Open || m.box.Open() || m.confirm != nil || m.pick != nil || m.ask != nil || m.desc != nil || m.stacked != nil || m.offer != nil || m.update.open || m.help.Open || m.news.Open() || m.tour.Menu()
}

// handsOff is how long since a key before something may come up by itself.
const handsOff = 700 * time.Millisecond

// calm is whether nothing would be interrupted.
func (m *Model) calm() bool {
	return m.w > 0 && !m.modal() && !m.composer.Waiting() && !m.box.Busy() && !m.zen() && !m.top().Typing() && m.tour == nil // the tutorial has the floor
}

// shows is whether you're at a place: a route ("pullrequest", which all its
// tabs are in, or "pullrequest/diff"), or the ID of a layer on screen
// ("pr-header").
func (m *Model) shows(place string) bool {
	r := ui.Route(m.top())
	return r == place || strings.HasPrefix(r, place+"/") || m.comp != nil && m.comp.GetLayer(place) != nil
}

// WhatsNew has n tell people about new features as they come across them.
func (m *Model) WhatsNew(n *whatsnew.News) { m.news = n }

func (m *Model) askUpdate(msg tea.Msg) tea.Cmd {
	cmd, done := m.ask.Update(msg)
	if done {
		m.ask = nil
	}
	return cmd
}

// Filter takes the mouse's moves out of a program's messages and tells the
// screen, if it follows them. There are a great many, and a message redraws
// everything.
func Filter(model tea.Model, msg tea.Msg) tea.Msg {
	move, ok := msg.(tea.MouseMotionMsg)
	if !ok {
		return msg
	}
	if m, ok := model.(*Model); ok {
		if h, ok := m.top().(ui.Hoverer); ok && h.Hovers() {
			y := move.Y
			if !m.zen() {
				y-- // the header
			}
			h.Hover(move.X, y)
		}
	}
	return nil
}

// routeMouse resolves a screen coordinate to a zone via the compositor's hit
// test and delivers it to the active screen with zone-local coordinates.
func (m *Model) routeMouse(x, y, wheel int) tea.Cmd {
	if m.comp == nil {
		return nil
	}
	hit := m.comp.Hit(x, y)
	if hit.ID() == "" {
		return nil
	}
	kind, idx := ui.ParseZone(hit.ID())
	b := hit.Bounds()
	lx, ly := x-b.Min.X, y-b.Min.Y
	if wheel != 0 {
		return m.top().Update(ui.WheelMsg{Kind: kind, Index: idx, X: lx, Y: ly, Delta: wheel})
	}
	switch {
	case hit.ID() == "crumb":
		return ui.Pop()
	case kind == "page":
		return m.switchTo(idx)
	}
	now := time.Now()
	double := m.click.zone == hit.ID() && m.click.y == y && now.Sub(m.click.at) < doubleClick
	m.click.zone, m.click.y, m.click.at = hit.ID(), y, now
	if double {
		m.click.at = time.Time{}
	}
	return m.top().Update(ui.ClickMsg{Kind: kind, Index: idx, X: lx, Y: ly, Double: double})
}

// zen is whether the screen has the terminal to itself.
func (m *Model) zen() bool {
	z, ok := m.top().(ui.Immersive)
	return ok && z.Zen()
}

// bodyH: everything but the header line, the footer rule and the footer,
// which zen mode hides.
func (m *Model) bodyH() int {
	if m.zen() {
		return max(1, m.h)
	}
	return max(1, m.h-3)
}

func (m *Model) resize() {
	m.body = m.bodyH()
	m.box.SetSize(m.w, m.h)
	if m.desc != nil {
		m.desc.SetSize(m.w, m.h)
	}
	if m.stacked != nil {
		m.stacked.SetSize(m.w, m.h)
	}
	if m.offer != nil {
		m.offer.SetSize(m.w, m.h)
	}
	for _, s := range m.screens() {
		s.SetSize(m.w, m.body)
	}
}

func (m *Model) View() tea.View {
	ui.BeginFrame()
	if m.w == 0 {
		return tea.NewView("")
	}
	var layers []*lipgloss.Layer
	if m.zen() { // only what it has to say
		layers = append(layers, lipgloss.NewLayer("", m.top().View()))
		if t := m.toastLine(); len(t) > 0 {
			w := min(t.Width()+1, m.w)
			layers = append(layers, lipgloss.NewLayer(append(ui.L(ui.Gap(1)), t...).Render(w, nil)).X(m.w-w).Y(1).Z(1)) // a gap there, so it covers nothing
		}
	} else {
		layers = append(layers,
			lipgloss.NewLayer(m.header()),
			lipgloss.NewLayer("", m.top().View()).Y(1),
			lipgloss.NewLayer(ui.Rule(m.w)).Y(m.h-2),
			lipgloss.NewLayer(m.footer()).Y(m.h-1))
		layers = append(layers, m.pageTabs()...)
	}
	if len(m.stack) > 1 && !m.zen() {
		layers = append(layers, lipgloss.NewLayer(ui.L(ui.S(" ‹ back ", ui.FgS(ui.Blue))).Render(8, ui.BgRaised)).X(m.w-8).Z(1).ID("crumb"))
	}
	if m.help.Open {
		layers = append(layers, ui.Center(m.help.View(m.top().Crumb(), m.helpSections(), m.w, m.h), m.w, m.h, 20, "help"))
	}
	if m.desc != nil {
		layers = append(layers, ui.Center(m.desc.View(), m.w, m.h, 12, "description"))
	}
	if m.stacked != nil {
		layers = append(layers, ui.Center(m.stacked.View(), m.w, m.h, 12, "stack"))
	}
	if m.offer != nil {
		layers = append(layers, ui.Center(m.offer.View(), m.w, m.h, 13, "stack-offer"))
	}
	if m.ask != nil {
		layers = append(layers, ui.Center(m.ask.View(m.w), m.w, m.h, 15, "ask"))
	}
	if m.pick != nil {
		layers = append(layers, ui.Center(m.pick.View(m.w), m.w, m.h, 15, "pick"))
	}
	if m.confirm != nil {
		layers = append(layers, ui.Center(ui.ConfirmView(*m.confirm, m.w), m.w, m.h, 15, "confirm"))
	}
	if m.composer.Open {
		layers = append(layers, ui.Center(m.composer.View(m.w), m.w, m.h, 10, "composer"))
	}
	if m.box.Open() {
		layers = append(layers, ui.Center(m.box.View(), m.w, m.h, 14, "feedback"))
	}
	if m.update.open {
		layers = append(layers, ui.Center(updateView(&m.update, m.w, m.h), m.w, m.h, 30, "update"))
	}
	if m.news.Open() {
		layers = append(layers, ui.Center(m.news.View(m.w, m.h), m.w, m.h, 25, "news"))
	}
	m.comp = lipgloss.NewCompositor(layers...)

	canvas := lipgloss.NewCanvas(m.w, m.h).Compose(m.comp)
	m.drawTour(canvas) // first: what it covers isn't a hole for the background
	backdrop.Cut(canvas)
	m.frame = canvas.Render()
	v := tea.NewView(m.frame)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	if h, ok := m.top().(ui.Hoverer); ok && h.Hovers() {
		v.MouseMode = tea.MouseModeAllMotion
	}
	v.WindowTitle = "gh-review · " + m.top().Crumb()
	return v
}

func (m *Model) header() string {
	var right ui.Line
	if who := m.store.Me.Data.Login; who != "" {
		right = ui.L(ui.User(who), ui.Gap(1))
	}
	if len(m.stack) > 1 {
		right = append(right, ui.Gap(8)) // room for the ‹ back button
	}
	l := append(ui.L(brand, ui.Gap(1)), ui.Gap(m.tabsWidth()))
	for i, s := range m.stack[1:] {
		st := ui.Soft
		if i == len(m.stack)-2 {
			st = ui.Title
		}
		l = append(l, ui.S(" › ", ui.Dim), ui.S(s.Crumb(), st))
	}
	if l.Width()+right.Width() > m.w && len(right) > 1 {
		right = right[1:] // not enough room: drop the username, keep the back button
	}
	rw := min(right.Width(), m.w/3)
	return l.Render(m.w-rw, ui.BgDark) + right.RenderAligned(rw, ui.BgDark, lipgloss.Right)
}

var brand = ui.S(" ◆ gh-review ", ui.FgS(ui.Bg).Background(ui.Blue).Bold(true))

// tab is one page's label in the header: emoji, title, key hint, badge.
func (m *Model) tab(i int) ui.Line {
	p := m.pages[i]
	l := ui.L(ui.Raw(" "+p.Emoji+" "), ui.S(p.Title, ui.Soft))
	if i == m.page {
		l[1] = ui.S(p.Title, ui.Title)
	}
	l = append(l, ui.S(" "+p.Key.Label()+" ", ui.Dim))
	if b, ok := p.Screen.(badger); ok && b.Badge() != "" { // after the key, padded, with a gap
		l = append(l, ui.S(" "+b.Badge()+" ", ui.FgS(ui.Bg).Background(ui.Orange).Bold(true)), ui.Gap(1))
	}
	return l
}

func (m *Model) tabsWidth() int {
	w := 0
	for i := range m.pages {
		w += m.tab(i).Width()
	}
	return w
}

// pageTabs overlays the clickable page tabs on the header, after the brand.
func (m *Model) pageTabs() []*lipgloss.Layer {
	var out []*lipgloss.Layer
	x := ui.L(brand).Width() + 1
	for i := range m.pages {
		t := m.tab(i)
		bg := ui.BgDark
		if i == m.page {
			bg = ui.BgRaised
		}
		out = append(out, lipgloss.NewLayer(t.Render(t.Width(), bg)).X(x).Z(1).ID(ui.Zone("page", i)))
		x += t.Width()
	}
	return out
}

func (m *Model) toastLine() ui.Line {
	if m.toast.Text == "" {
		return nil
	}
	if m.toast.Err { // with the key that reports it
		ui.ShowsError(m.toast.Text)
		return ui.L(ui.S(oneLine(m.toast.Text), ui.FgS(ui.Red)), ui.S(" "+ui.K.App.Feedback.Label()+" report ", ui.Dim))
	}
	return ui.L(ui.S(oneLine(m.toast.Text)+" ", ui.FgS(ui.Green)))
}

func (m *Model) footer() string {
	right := m.toastLine()
	rw := min(right.Width(), m.w/2)
	help := ui.HelpLine(append([]ui.HelpItem{{Key: ui.K.App.Help.Label(), Desc: "help"}, {Key: ui.K.App.Feedback.Label(), Desc: "feedback"}}, ui.Bar(m.top().Help())...), m.w-rw-2)
	left := append(ui.L(ui.Gap(1)), help...)
	return left.Render(m.w-rw, ui.BgDark) + right.Render(rw, ui.BgDark)
}

// helpSections is the ? overlay's content: whatever the current screen
// registers, then the keys and mouse gestures that work everywhere.
func (m *Model) helpSections() []ui.HelpSection {
	global := ui.HelpSection{Title: "Everywhere"}
	for i, p := range m.pages {
		global.Items = append(global.Items, ui.HelpItem{Key: p.Key.Label(), Desc: p.Emoji + " " + p.Title, Off: i == m.page && len(m.stack) == 1})
	}
	global.Items = append(global.Items,
		ui.HelpItem{Key: ui.K.App.Describe.Label(), Desc: "description"},
		ui.HelpItem{Key: ui.K.Stack.Show.Label(), Desc: "its stack"},
		ui.HelpItem{Key: ui.K.App.Tour.Label(), Desc: "learn gh-review"},
		ui.HelpItem{Key: ui.K.App.GoTo.Label(), Desc: "open a link (or paste it)"},
		ui.HelpItem{Key: ui.K.App.CopyLink.Label(), Desc: "copy link"},
		ui.HelpItem{Key: ui.K.App.CopyBranch.Label(), Desc: "copy branch name"},
		ui.HelpItem{Key: ui.K.App.Open.Label(), Desc: "open in browser"},
		ui.HelpItem{Key: ui.K.App.Feedback.Label(), Desc: "feedback: a bug, an idea, a question"},
		ui.HelpItem{Key: ui.K.App.Help.Label(), Desc: "this help"},
		ui.HelpItem{Key: ui.K.App.ForceQuit.Label(), Desc: "quit"},
	)
	mouse := ui.HelpSection{Title: "Mouse", Items: []ui.HelpItem{
		{Key: "click", Desc: "select · tabs · filters"},
		{Key: "double-click", Desc: "open · comment · fold"},
		{Key: "wheel", Desc: "scroll the pane under it"},
		{Key: "‹ back", Desc: "go back", Off: len(m.stack) == 1},
	}}
	return append(m.top().Help(), global, mouse)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

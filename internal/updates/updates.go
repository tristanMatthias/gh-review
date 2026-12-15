// Package updates is the home screen: what happened on your pull requests
// that you haven't dealt with yet, as big cards. A job failed, someone
// approved, someone asked for your review. Each card's keys do its job,
// and a card goes once you've acted on it.
package updates

import (
	"cmp"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/checks"
	"github.com/tristanmatthias/gh-review/internal/stack"
	statedir "github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/store"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/ui/backdrop"
	"github.com/tristanmatthias/gh-review/internal/update"
)

const (
	most       = 9 // cards shown at once
	cardH      = 9 // each card's height, border included
	gapX, gapY = 2, 1
)

// kind is what a card is about.
type kind int

const (
	ciFailed kind = iota
	changes
	approved
	reviewAsked
	mentioned
	comments
	teamAsked // after the rest, so cards dismissed before one was added stay dismissed
	answered  // an issue you filed: someone replied, labelled or closed it
)

// look is how a kind is drawn, and what ⏎ does on it.
type look struct {
	icon, label, legend string
	fg                  color.Color
	tint, edge, glow    color.Color
	open                string
}

var looks = map[kind]look{
	ciFailed:    {"✗", "CI FAILED", "CI failed", ui.Red, ui.TintRed, ui.EdgeRed, ui.GlowRed, "open log"},
	changes:     {"✎", "CHANGES REQUESTED", "changes requested", ui.Yellow, ui.TintYellow, ui.EdgeYellow, ui.GlowYellow, "open"},
	approved:    {"✓", "APPROVED", "approved", ui.Green, ui.TintGreen, ui.EdgeGreen, ui.GlowGreen, "open"},
	reviewAsked: {"👀", "REVIEW REQUESTED", "to review", ui.Blue, ui.TintBlue, ui.EdgeBlue, ui.GlowBlue, "review"},
	teamAsked:   {"👥", "TEAM REVIEW REQUESTED", "for your team", ui.Teal, ui.BgRaised, ui.Border, ui.BgSelect, "review"},
	mentioned:   {"@", "MENTIONED", "mentions", ui.Magenta, ui.TintMagenta, ui.EdgeMagenta, ui.GlowMagenta, "reply"},
	comments:    {"💬", "NEW COMMENTS", "new comments", ui.Magenta, ui.TintMagenta, ui.EdgeMagenta, ui.GlowMagenta, "read"},
	answered:    {"📣", "YOUR FEEDBACK", "on your feedback", ui.Cyan, ui.TintCyan, ui.EdgeCyan, ui.GlowCyan, "read on GitHub"},
}

// told is what someone did on an issue you filed, by what kind of thing
// it was.
var told = map[gh.EventKind]func(gh.IssueEvent) string{
	gh.EventCommented: func(gh.IssueEvent) string { return " replied" },
	gh.EventLabeled:   func(e gh.IssueEvent) string { return " labelled it " + e.Label },
	gh.EventClosed: func(e gh.IssueEvent) string {
		return cmp.Or(map[string]string{"COMPLETED": " closed it: done ✓", "NOT_PLANNED": " closed it: not planned", "DUPLICATE": " closed it: asked already"}[e.Reason], " closed it")
	},
	gh.EventReopened: func(gh.IssueEvent) string { return " opened it again" },
}

// card is one update: on a pull request, or on an issue you filed.
type card struct {
	kind  kind
	pr    gh.PullRequest
	issue *gh.Issue
	event gh.IssueEvent // what happened on the issue
	at    time.Time
	who   string    // who did it
	quote string    // what they said
	n     int       // comments: how many
	focus *gh.Inbox // mentioned, comments: the comment to open at
}

// about is what the card is about: its title, where it is, its link.
func (c card) about() (title, where, branch, url string) {
	if is := c.issue; is != nil {
		return is.Title, is.Ref(), "yours", cmp.Or(c.event.URL, is.URL)
	}
	return c.pr.Title, fmt.Sprintf("%s#%d", c.pr.Repo, c.pr.Number), c.pr.HeadRef, c.pr.URL
}

// ciInfo is a failed run's first failure, loaded for its card.
type ciInfo struct {
	where  string // "test (ubuntu-latest) › Run tests"
	errors []string
	run    int64
	job    int64
	err    error
	ready  bool // there's no more to come
}

// key names a card so dismissing it lasts until something new happens.
func (c card) key() string {
	id := c.pr.ID
	if c.issue != nil {
		id = c.issue.ID
	}
	return fmt.Sprintf("%d:%s:%d", c.kind, id, c.at.Unix())
}

// backdropSetting is the scene behind the cards, by ID; none saves a little
// battery. seaSetting is what it was when the sea was the only one: whoever
// turned that off still has none.
var (
	backdropSetting = statedir.Setting[string]{Key: "updates.backdrop"}
	seaSetting      = statedir.Setting[bool]{Key: "updates.sea"}
)

// Background is the scene behind the cards, by ID: "ocean", "auto", "off".
func Background() string { return showing() }

func showing() string {
	def := backdrop.Ocean
	if !seaSetting.Get(true) {
		def = backdrop.Off
	}
	return backdropSetting.Get(def)
}

var dismissedSetting = statedir.Setting[map[string]bool]{Key: "updates.dismissed"}

type (
	rerunMsg string // the card whose jobs are running again
)

type Model struct {
	store     *store.Store
	marks     map[string]ui.Line // where pull requests are in their stacks
	all       []card             // every update, dismissed or not
	cards     []card             // shown
	ci        map[string]*ciInfo
	dismissed map[string]bool
	undo      []string
	sel       int
	hello     string // the greeting over the cards
	backdrop  backdrop.Backdrop
	peek      *string // the scene being looked at in the picker
	w, h      int
}

func New(st *store.Store) *Model {
	d := dismissedSetting.Get(nil)
	if d == nil {
		d = map[string]bool{}
	}
	return &Model{store: st, ci: map[string]*ciInfo{}, dismissed: d}
}

var keys = ui.Keymap[*Model]{
	{Key: ui.K.Nav.Down, Label: "hjkl", Help: "move", Icon: "↕️", Doc: "Moves around the grid of cards: `h` `j` `k` `l` or the arrow keys. The newest is top left.", Do: func(m *Model) tea.Cmd { m.move(0, 1); return nil }},
	{Key: ui.K.Nav.Up, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(0, -1); return nil }},
	{Key: ui.K.Updates.Left, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(-1, 0); return nil }},
	{Key: ui.K.Updates.Right, Hidden: true, Do: func(m *Model) tea.Cmd { m.move(1, 0); return nil }},
	{Key: ui.K.Nav.Enter, Help: "open", Icon: "📂", When: (*Model).hasCard, Do: (*Model).open,
		Doc: "Opens what the card is about where you'd act on it: a failed job's checks at the error, a review request on its files, a comment in its conversation, an approval on the pull request."},
	{Key: ui.K.Checks.Rerun, Help: "re-run", Icon: "🔁", When: (*Model).canRerun, Do: (*Model).rerun, ShotSetup: []string{"l"},
		Doc: "On a failed CI card, re-runs the failed jobs after you confirm. The card goes once they're running."},
	{Key: ui.K.Mark.Done, Help: "dismiss", Icon: "✅", When: (*Model).hasCard, Do: (*Model).dismiss,
		Doc: "Dismisses the card: you've seen it and there's nothing to do. It stays gone until something new happens on that pull request. `u` brings it back."},
	{Key: ui.K.Updates.Backdrop, Help: "background", Icon: "🏞️", Do: (*Model).pickBackdrop, ShotThen: []string{"j", "enter"},
		Doc: "Picks what moves behind the cards, and remembers; each shows as you move to it. An ocean, a sunlit canopy, rain on a city window, the aurora, a coral reef, a sea of clouds, a campfire, a meadow, the Sahara, the flooded Amazon, the rice terraces of Sa Pa, or the Earth as it is now, with its real daylight, clouds and storms (those are fetched from NASA while it shows). Auto changes with the time of day, and None saves a little battery. They notice things, too: try dismissing a card, or getting an approval. In the meadow, fireflies (butterflies by day) follow your mouse."},
	{Key: ui.K.Updates.Releases, Help: "releases", Icon: "🎁", Do: func(*Model) tea.Cmd { return ui.Emit(ui.ReleasesMsg{}) }, ShotThen: []string{"enter"},
		Doc: "Every release of gh-review and when it came out, with the one you're on selected. `enter` opens what's new in one: a clip of each new feature, then the rest as a list. The version in the corner opens it too, and after an update what's new comes up by itself."},
	{Key: ui.K.Updates.Undo, Help: "undo", Icon: "↩️", When: func(m *Model) bool { return len(m.undo) > 0 }, Do: (*Model).undoDismiss, ShotSetup: []string{"x"},
		Doc: "Brings back the last card you dismissed."},
	{Key: ui.K.List.Refresh, Help: "refresh", Icon: "🔄", Doc: "Reloads now. It also refreshes by itself every couple of minutes.", Do: (*Model).load},
	{Key: ui.K.App.Quit, Help: "quit", Icon: "🚪", Doc: "Quits gh-review. `ctrl+c` quits from anywhere.", Do: func(*Model) tea.Cmd { return tea.Quit }},
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.store.Me.Use(), m.store.PRs.Use(), m.store.Inbox.Use(), m.store.Filed.Use())
}

func (m *Model) load() tea.Cmd {
	return tea.Batch(m.store.PRs.Refresh(), m.store.Inbox.Refresh(), m.store.Filed.Refresh())
}

// ready is whether there's everything the cards are made from.
func (m *Model) ready() bool { return m.store.Me.Has && m.store.PRs.Has && m.store.Inbox.Has }

// err is what's keeping it from being ready.
func (m *Model) err() error {
	if m.ready() {
		return nil
	}
	return cmp.Or(m.store.Me.Err, m.store.PRs.Err, m.store.Inbox.Err)
}

func (m *Model) loading() bool { return m.store.PRs.Loading() || m.store.Inbox.Loading() }

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case store.ChangedMsg:
		if !m.ready() {
			return nil
		}
		me := m.store.Me.Data
		all := build(me.Login, m.store.PRs.Data, m.store.Inbox.Data, m.store.Filed.Data)
		if m.hello != "" && newlyApproved(m.all, all) {
			m.backdrop.Cheer()
		}
		m.all = all
		cmd := m.apply()
		if m.hello == "" { // one per launch, so it doesn't change under you
			m.hello = greeting(me.FirstName, ui.Now(), m.cards)
		}
		return cmd
	case rerunMsg:
		m.dismissed[string(msg)] = true
		dismissedSetting.Set(m.dismissed)
		return tea.Batch(m.apply(), ui.Toast("🔁 re-running"))
	case tea.KeyPressMsg:
		cmd, _ := keys.Handle(m, msg)
		return cmd
	case ui.ClickMsg:
		if msg.Kind == "releases" {
			return ui.Emit(ui.ReleasesMsg{})
		}
		if msg.Kind == "card" && msg.Index < len(m.cards) {
			m.sel = msg.Index
			if msg.Double {
				return m.open()
			}
		}
	}
	return nil
}

// newlyApproved is whether one of your pull requests was approved since was.
func newlyApproved(was, now []card) bool {
	return slices.ContainsFunc(now, func(c card) bool {
		return c.kind == approved && !slices.ContainsFunc(was, func(o card) bool { return o.key() == c.key() })
	})
}

// build makes the cards from your pull requests and the comments on them,
// and the issues you've filed, newest first. What a team of yours was asked
// to review comes after everything that's for you: anyone on it could do it.
func build(me string, prs []gh.PullRequest, feed []gh.Inbox, filed []gh.Issue) []card {
	out := answers(me, filed)
	latest := map[string]gh.Inbox{} // PR → its newest review with a verdict
	unread := map[string][]gh.Inbox{}
	for _, it := range feed {
		if it.Author == me || it.IsBot {
			continue
		}
		if it.Kind == gh.ActReview && (it.Review == gh.ReviewApproved || it.Review == gh.ReviewChangesRequested) {
			if l, ok := latest[it.PR.ID]; !ok || it.At.After(l.At) {
				latest[it.PR.ID] = it
			}
			continue
		}
		done := it.Thread != nil && it.Thread.IsResolved || it.Mine.Has(gh.ReactThumbsUp) || it.Mine.Has(gh.ReactEyes)
		if !done {
			unread[it.PR.ID] = append(unread[it.PR.ID], it)
		}
	}
	for _, p := range prs {
		if p.State != gh.StateOpen {
			continue
		}
		mine := p.Author == me
		if mine && (p.Checks == gh.ChecksFailure || p.Checks == gh.ChecksError) {
			out = append(out, card{kind: ciFailed, pr: p, at: p.UpdatedAt})
		}
		if r, ok := latest[p.ID]; mine && ok {
			k := approved
			if r.Review == gh.ReviewChangesRequested {
				k = changes
			}
			if (k == approved) == (p.Decision == gh.DecisionApproved) || k == changes && p.Decision == gh.DecisionChangesRequested {
				out = append(out, card{kind: k, pr: p, at: r.At, who: r.Author, quote: firstLine(r.Body)})
			}
		}
		if p.Roles.Has(gh.RoleReviewer) && !mine {
			k := reviewAsked
			if !p.Roles.Has(gh.RoleDirect) {
				k = teamAsked
			}
			out = append(out, card{kind: k, pr: p, at: p.UpdatedAt, who: p.Author})
		}
		var rest []gh.Inbox
		for _, it := range unread[p.ID] {
			if strings.Contains(it.Body, "@"+me) {
				it := it
				out = append(out, card{kind: mentioned, pr: p, at: it.At, who: it.Author, quote: firstLine(it.Body), focus: &it})
			} else {
				rest = append(rest, it)
			}
		}
		if len(rest) > 0 && (mine || p.Roles.Has(gh.RoleReviewer)) {
			newest := slices.MaxFunc(rest, func(a, b gh.Inbox) int { return a.At.Compare(b.At) })
			out = append(out, card{kind: comments, pr: p, at: newest.At, who: newest.Author, quote: firstLine(newest.Body), n: len(rest), focus: &newest})
		}
	}
	out = slices.DeleteFunc(out, func(c card) bool { // comments are noise on a card already there
		return c.kind == comments && slices.ContainsFunc(out, func(o card) bool { return o.pr.ID == c.pr.ID && o.kind != comments })
	})
	team := func(c card) int {
		if c.kind == teamAsked {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(out, func(a, b card) int {
		return cmp.Or(team(a)-team(b), b.at.Compare(a.at), cmp.Compare(a.kind, b.kind))
	})
	return out
}

// answers are the cards for issues you've filed: the latest someone else
// did on each, unless you've said something since.
func answers(me string, filed []gh.Issue) []card {
	var out []card
	for i := range filed {
		is := &filed[i]
		for _, e := range slices.Backward(is.Events) { // newest first
			if e.Actor == me && e.Kind == gh.EventCommented {
				break // you've answered: it's dealt with
			}
			if _, ok := told[e.Kind]; ok && e.Actor != me && !e.IsBot {
				out = append(out, card{kind: answered, issue: is, event: e, at: e.At, who: e.Actor, quote: firstLine(e.Body)})
				break
			}
		}
	}
	return out
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "<!--") {
			return l
		}
	}
	return ""
}

// apply picks the cards to show and loads what broke for failed CI.
func (m *Model) apply() tea.Cmd {
	m.cards = m.cards[:0]
	for _, c := range m.all {
		if !m.dismissed[c.key()] && len(m.cards) < most {
			m.cards = append(m.cards, c)
		}
	}
	m.sel = max(0, min(m.sel, len(m.cards)-1))
	var cmds []tea.Cmd
	for _, c := range m.cards {
		if c.kind == ciFailed {
			cmds = append(cmds, m.loadCI(c.pr))
		}
	}
	return tea.Batch(cmds...)
}

// loadCI finds the first job that failed on p and the errors in its log, as
// far as they're here, and loads what isn't.
func (m *Model) loadCI(p gh.PullRequest) tea.Cmd {
	q := m.store.PR(p).Checks
	if cmd := q.Use(); cmd != nil {
		return cmd
	}
	old := m.ci[p.ID]
	info := &ciInfo{err: q.Err, ready: q.Err != nil}
	if q.Has {
		info.err, info.ready = nil, true
	}
	defer func() { m.ci[p.ID] = info }()
	for _, w := range q.Data.Workflows {
		for _, j := range w.Jobs {
			if j.Outcome != gh.OutcomeFailure {
				continue
			}
			info.where, info.run, info.job = j.Name, w.ID, j.ID
			if i := j.FailedStep(); i >= 0 {
				info.where += " › " + j.Steps[i].Name
			}
			log := m.store.Log(p.Repo, j)
			switch {
			case old != nil && old.job == j.ID && old.errors != nil:
				info.errors = old.errors // it's long: read it once
			case log.Has:
				info.errors = append([]string{}, checks.FirstErrors(log.Data, 2)...)
			case log.Err == nil:
				return log.Use()
			}
			return nil
		}
	}
	return nil
}

// ---- actions ----

func (m *Model) hasCard() bool { return m.sel < len(m.cards) }

func (m *Model) cur() card { return m.cards[m.sel] }

func (m *Model) open() tea.Cmd {
	c := m.cur()
	if c.issue != nil { // it's on GitHub: there's nowhere here to read an issue
		_, where, _, url := c.about()
		return ui.OpenLink(url, where)
	}
	pr := pullrequest.New(m.store, c.pr)
	switch c.kind {
	case ciFailed:
		pr.ShowChecks()
	case reviewAsked, teamAsked:
		pr.ShowFiles()
	case mentioned, comments:
		e := c.focus
		key := e.ID
		if e.Thread != nil {
			key = e.Thread.ID
		}
		pr.FocusComment(key, e.ID)
	}
	return ui.Push(pr)
}

func (m *Model) canRerun() bool {
	if !m.hasCard() || m.cur().kind != ciFailed {
		return false
	}
	ci := m.ci[m.cur().pr.ID]
	return ci != nil && ci.run != 0
}

func (m *Model) rerun() tea.Cmd {
	c := m.cur()
	run := m.ci[c.pr.ID].run
	return ui.Confirm("Re-run failed jobs?", fmt.Sprintf("Re-runs the failed jobs on %s#%d.", c.pr.Repo, c.pr.Number),
		m.store.Rerun(c.pr, run, rerunMsg(c.key())))
}

func (m *Model) dismiss() tea.Cmd {
	k := m.cur().key()
	m.dismissed[k] = true
	m.undo = append(m.undo, k)
	dismissedSetting.Set(m.dismissed)
	m.apply()
	m.backdrop.Nudge()
	return ui.Toast("✅ dismissed · u to undo")
}

func (m *Model) undoDismiss() tea.Cmd {
	k := m.undo[len(m.undo)-1]
	m.undo = m.undo[:len(m.undo)-1]
	delete(m.dismissed, k)
	dismissedSetting.Set(m.dismissed)
	m.apply()
	for i, c := range m.cards {
		if c.key() == k {
			m.sel = i
		}
	}
	return nil
}

// ---- layout ----

// cols is how many cards go across: 3 on a wide terminal, 2, or 1.
func (m *Model) cols() int {
	switch {
	case m.w >= 3*44+2*gapX+4:
		return 3
	case m.w >= 2*46+gapX+4:
		return 2
	}
	return 1
}

func (m *Model) cardW() int {
	c := m.cols()
	return min(64, (m.w-4-(c-1)*gapX)/c)
}

func (m *Model) move(dx, dy int) {
	if len(m.cards) == 0 {
		return
	}
	c := m.cols()
	col, row := m.sel%c+dx, m.sel/c+dy
	if col < 0 || col >= c {
		return
	}
	m.sel = max(0, min(row*c+col, len(m.cards)-1))
}

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h }
func (m *Model) Crumb() string    { return "updates" }
func (m *Model) Typing() bool     { return false }

func (m *Model) Help() []ui.HelpSection { return []ui.HelpSection{keys.Section(m, "Updates")} }
func (m *Model) Shots() []ui.Shot {
	return append([]ui.Shot{{Name: "updates", Title: "Updates", Icon: "✨", Pkg: ui.PkgOf(m),
		Featured: "Opens on what needs you: a failed job, an approval, a review request, as big cards.",
		Doc:      "Everything on your pull requests that you haven't dealt with yet, as up to nine cards, newest first: CI that failed on your PR with the job and error that broke it, approvals and requests for changes with what the reviewer said, review requests with their size, mentions, new comments, and answers to the feedback you've sent. Reviews asked of a team you're in come last, after the ones that name you: to get someone's eyes on your own pull request, ask them by name. Each card's keys do its job, and a card goes once you've acted on it."}},
		keys.Shots(m)...)
}
func (m *Model) Claims() []ui.Key { return keys.Claims() }

// Link is what the selected card is about, for y and o.
func (m *Model) Link() (string, string) {
	if !m.hasCard() {
		return "", ""
	}
	if c := m.cur(); c.issue != nil {
		_, where, _, url := c.about()
		return url, where
	}
	return m.cur().pr.URL, "pull request"
}

// PR is the selected card's pull request, if it's about one.
func (m *Model) PR() (gh.PullRequest, bool) {
	if !m.hasCard() || m.cur().issue != nil {
		return gh.PullRequest{}, false
	}
	return m.cur().pr, true
}

// ---- view ----

// Repo is the project, linked from the credit under the cards.
const Repo = "https://github.com/tristanMatthias/gh-review"

// Hovers and Hover have the backdrop follow the mouse.
func (m *Model) Hovers() bool   { return m.backdrop.Hovers() }
func (m *Model) Hover(x, y int) { m.backdrop.Point(x, y) }

func (m *Model) View() *lipgloss.Layer {
	m.marks = stack.Marks(m.store.PRs.Data, m.store.KnownStack)
	root := m.view()
	m.backdrop.Show = showing() // it fades from one to the next
	if m.peek != nil {
		m.backdrop.Show = *m.peek
	}
	if scene := m.backdrop.View(m.w, m.h); scene != "" {
		root.AddLayers(lipgloss.NewLayer(scene).Z(-1).ID("backdrop")) // behind everything
	}
	credit := ui.Hyperlink("gh-review", Repo, ui.Soft.Bold(true)) + ui.Hyperlink(" by Tristan Matthias", Repo, ui.Dim)
	button := ui.L(ui.S(" ✦ "+update.Version()+" ", ui.FgS(ui.Teal).Bold(true)), ui.S(ui.K.Updates.Releases.Label()+" ", ui.Dim))
	root.AddLayers(lipgloss.NewLayer(button.Render(button.Width(), ui.BgRaised)).X(max(0, m.w-button.Width()-1)).Y(max(0, m.h-1)).Z(1).ID("releases"))
	return root.AddLayers(lipgloss.NewLayer(credit).X(max(0, (m.w-lipgloss.Width(credit))/2)).Y(max(0, m.h-1)))
}

func (m *Model) view() *lipgloss.Layer {
	root := ui.Canvas(m.h)
	switch {
	case m.err() != nil:
		return root.AddLayers(lipgloss.NewLayer(ui.Failed(m.err(), m.w)).Y(1))
	case !m.ready():
		return m.skeleton(root)
	case len(m.cards) == 0:
		return m.place(root, lipgloss.JoinVertical(lipgloss.Center, m.greetingLine(), "", "", m.caughtUp()))
	}
	cw, c := m.cardW(), m.cols()
	rows := (len(m.cards) + c - 1) / c
	headL, headR := m.header()
	gw := c*cw + (c-1)*gapX
	gridH := rows*cardH + (rows-1)*gapY
	total := 1 + 1 + gridH
	top := max(0, (m.h-total)/2)
	if total > m.h { // too tall: keep the selected card's row in view
		selRow := m.sel / c
		top = min(0, m.h-(1+1+(selRow+1)*(cardH+gapY)))
	}
	left := max(0, (m.w-gw)/2)
	root.AddLayers(lipgloss.NewLayer(headL).X(left).Y(top), lipgloss.NewLayer(headR).X(left+gw-lipgloss.Width(headR)).Y(top))
	if hello := m.greetingLine(); hello != "" && top >= 2 { // in the space above, the cards where they were
		root.AddLayers(lipgloss.NewLayer(hello).X(max(0, (m.w-lipgloss.Width(hello))/2)).Y(greetY(top)))
	}
	y0 := top + 1 + 1
	for i, cd := range m.cards {
		x, y := left+(i%c)*(cw+gapX), y0+(i/c)*(cardH+gapY)
		if y+cardH <= 0 || y >= m.h {
			continue
		}
		root.AddLayers(lipgloss.NewLayer(m.renderCard(cd, i == m.sel, cw)).X(x).Y(y).ID(ui.Zone("card", i)))
	}
	return root
}

// greetingLine is the greeting, styled.
func (m *Model) greetingLine() string {
	if m.hello == "" {
		return ""
	}
	return ui.L(ui.S(m.hello, ui.Title)).Render(lipgloss.Width(m.hello), nil)
}

// place centres one block on the screen.
func (m *Model) place(root *lipgloss.Layer, block string) *lipgloss.Layer {
	x := max(0, (m.w-lipgloss.Width(block))/2)
	y := max(0, (m.h-lipgloss.Height(block))/2)
	// a line at a time, without the spaces that pad it: they'd hide the backdrop
	for i, line := range strings.Split(block, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		lead := len(line) - len(trimmed)
		if trimmed = strings.TrimRight(trimmed, " "); trimmed != "" {
			root.AddLayers(lipgloss.NewLayer(trimmed).X(x + lead).Y(y + i))
		}
	}
	return root
}

// header is the line over the cards: how many need you, by kind.
func (m *Model) header() (left, right string) {
	n := map[kind]int{}
	for _, c := range m.cards {
		n[c.kind]++
	}
	title := ui.L(ui.S(fmt.Sprint(len(m.cards)), ui.FgS(ui.Blue).Bold(true)), ui.S(map[bool]string{true: " thing needs you", false: " things need you"}[len(m.cards) == 1], ui.Title))
	var legend ui.Line
	for _, k := range []kind{ciFailed, changes, approved, reviewAsked, mentioned, comments, teamAsked, answered} {
		if n[k] > 0 {
			l := looks[k]
			legend = append(legend, ui.S("● ", ui.FgS(l.fg)), ui.S(fmt.Sprint(n[k]), ui.Bold), ui.S(" "+l.legend+"   ", ui.Soft))
		}
	}
	extra := 0
	for _, c := range m.all {
		if !m.dismissed[c.key()] {
			extra++
		}
	}
	if extra -= len(m.cards); extra > 0 {
		legend = append(legend, ui.S(fmt.Sprint(extra)+" more", ui.Dim))
	}
	if m.loading() {
		legend = append(legend, ui.Gap(2))
		legend = append(legend, ui.Busy("refreshing")...)
	}
	// two pieces, not one padded line, so the backdrop shows between them
	return title.Render(title.Width(), nil), legend.Render(legend.Width(), nil)
}

// renderCard draws a card w wide: a tinted box, the kind across the top,
// the pull request, what happened, and on the selected card its keys.
func (m *Model) renderCard(c card, sel bool, w int) string {
	l := looks[c.kind]
	panel := ui.Panel{Fill: l.tint, PadX: 2, PadY: 1, Card: true}
	if sel {
		panel.Edge, panel.Fill = l.fg, l.glow
	}
	in := panel.Inner(w)
	bg := panel.Fill
	line := func(x ui.Line) string { return x.Render(in, bg) }

	badge := ui.L(ui.Badge{Glyph: l.icon, Label: l.label, Color: l.fg}.Pill())
	title, where, branch, _ := c.about()
	age := ui.Age(c.at)
	if ui.Ago(c.at) != "now" {
		age = append(age, ui.S(" ago", ui.Dim))
	}
	lines := []string{
		ui.Spread(badge, age, in, bg),
		ui.L().Render(in, bg),
		line(ui.L(ui.S(ui.Truncate(title, in), ui.Title))),
		line(append(append(ui.L(ui.S(where, ui.FgS(ui.Teal)), ui.S("  "+branch, ui.Dim)), m.marks[c.pr.ID]...), conflictMark(c)...)),
	}
	lines = append(lines, m.what(c, in, bg)...)
	for len(lines) < cardH-3 {
		lines = append(lines, ui.L().Render(in, bg))
	}
	lines = lines[:cardH-3]
	hint := ui.L()
	if sel {
		hint = m.hints(c)
	}
	lines = append(lines, ui.Spread(ui.L(), hint, in, bg))
	if !sel {
		lines[len(lines)-1] = ui.L().Render(in, bg)
		lines[len(lines)-1] = ui.L().Render(in, bg)
	}
	return panel.Render(lines, w)
}

// conflictMark says your pull request conflicts with its base branch, as
// GitHub has it: it can't be merged until that's sorted.
func conflictMark(c card) ui.Line {
	if c.issue != nil || !c.pr.Roles.Has(gh.RoleAuthor) || c.pr.Mergeable != gh.MergeableConflict {
		return nil
	}
	return ui.L(ui.S("  ", ui.Dim), ui.ConflictBadge.Long())
}

// what is the two lines saying what happened.
func (m *Model) what(c card, w int, bg color.Color) []string {
	who := ui.User(c.who)
	quote := func(q string) string {
		if q == "" {
			return ui.L().Render(w, bg)
		}
		return ui.L(ui.S("“"+ui.Truncate(q, w-2)+"”", ui.Soft.Italic(true))).Render(w, bg)
	}
	switch c.kind {
	case ciFailed:
		ci := m.ci[c.pr.ID]
		switch {
		case ci == nil || !ci.ready:
			return []string{ui.L(ui.Raw(ui.SkelTextOn(w*2/3, 1, bg))).Render(w, bg), ui.L(ui.Raw(ui.SkelTextOn(w/2, 2, bg))).Render(w, bg)}
		case ci.err != nil:
			return []string{ui.L(ui.S("couldn't load the checks", ui.Dim)).Render(w, bg)}
		}
		out := []string{ui.L(ui.S(ui.Truncate(ci.where, w), ui.FgS(ui.Red))).Render(w, bg)}
		for _, e := range ci.errors[:min(1, len(ci.errors))] {
			out = append(out, ui.L(ui.S(ui.Truncate(e, w), ui.FgS(ui.Red).Faint(true))).Render(w, bg))
		}
		return out
	case approved:
		ready := ui.S("✓ ready to merge", ui.FgS(ui.Green))
		if c.pr.Checks == gh.ChecksPending {
			ready = ui.S("● checks still running", ui.FgS(ui.Yellow))
		}
		return []string{ui.L(who, ui.S(" approved  ·  ", ui.Dim), ready).Render(w, bg), quote(c.quote)}
	case changes:
		return []string{ui.L(who, ui.S(" requested changes", ui.Dim)).Render(w, bg), quote(c.quote)}
	case reviewAsked, teamAsked:
		asked := map[bool]string{true: " asked your team  ·  ", false: " asked you  ·  "}[c.kind == teamAsked]
		line := append(ui.L(who, ui.S(asked, ui.Dim)), ui.Diffstat(c.pr.Additions, c.pr.Deletions)...)
		return []string{append(line, ui.S("  ·  "+ui.Plural(c.pr.Files, "file"), ui.Dim)).Render(w, bg)}
	case mentioned:
		return []string{ui.L(who, ui.S(" mentioned you", ui.Dim)).Render(w, bg), quote(c.quote)}
	case answered:
		return []string{ui.L(who, ui.S(told[c.event.Kind](c.event), ui.Dim)).Render(w, bg), quote(c.quote)}
	}
	return []string{ui.L(ui.S(ui.Plural(c.n, "new comment"), ui.Bold), ui.S("  ·  latest from ", ui.Dim), who).Render(w, bg), quote(c.quote)}
}

// hints are the selected card's keys.
func (m *Model) hints(c card) ui.Line {
	hs := []ui.Hint{{Key: "⏎", Label: looks[c.kind].open}}
	if m.canRerun() {
		hs = append(hs, ui.Hint{Key: "^r", Label: "re-run"})
	}
	hs = append(hs, ui.Hint{Key: "x", Label: "dismiss"})
	return ui.Hints(hs...)
}

// caughtUp is the screen with nothing on it.
func (m *Model) caughtUp() string {
	return lipgloss.JoinVertical(lipgloss.Center,
		ui.FgS(ui.Green).Bold(true).Render("✨  All caught up"),
		"",
		ui.Dim.Render("Nothing on your pull requests needs you right now."),
		ui.Dim.Render(fmt.Sprintf("%s reviews  ·  %s inbox", ui.K.App.Reviews.Label(), ui.K.App.Inbox.Label())))
}

// skeleton is the cards still to come, shimmering on flat cards where the
// real ones will be.
func (m *Model) skeleton(root *lipgloss.Layer) *lipgloss.Layer {
	cw, c := m.cardW(), m.cols()
	card := func(i int) string {
		p := ui.Panel{Fill: ui.BgRaised, PadX: 2, PadY: 1, Card: true}
		in, bg := p.Inner(cw), ui.BgRaised
		line := func(s string) string { return ui.L(ui.Raw(s)).Render(in, bg) }
		lines := []string{line(ui.SkelBarOn(16, i, bg)), line(""), line(ui.SkelTextOn(in*3/4, i+1, bg)), line(ui.SkelTextOn(in/2, i+2, bg)), line(ui.SkelTextOn(in*2/3, i+3, bg)), line(""), line("")}
		return p.Render(lines, cw)
	}
	// each card its own layer, so the backdrop shows in the gaps
	gw, gh := c*cw+(c-1)*gapX, 2*cardH+gapY
	left, top := max(0, (m.w-gw)/2), max(0, (m.h-gh)/2)
	for r := range 2 {
		for i := range c {
			root.AddLayers(lipgloss.NewLayer(card(r*c + i)).X(left + i*(cw+gapX)).Y(top + r*(cardH+gapY)))
		}
	}
	return root
}

// greetY is the greeting's line, given the counts start at top: halfway
// between the middle of the space above and the counts.
func greetY(top int) int {
	mid := (top - 1) / 2
	gap := top - 1 - mid // lines between it and the counts, centred
	return mid + gap/2
}

// pickBackdrop lists the scenes to choose from, and none.
func (m *Model) pickBackdrop() tea.Cmd {
	scenes := append(slices.Clone(backdrop.Scenes),
		backdrop.Scene{ID: backdrop.Auto, Name: "Auto", Icon: "🕐", About: "a different one through the day"},
		backdrop.Scene{ID: backdrop.Off, Name: "None", Icon: "🚫", About: "saves a little battery"})
	items := make([]ui.Line, len(scenes))
	for i, s := range scenes {
		items[i] = ui.L(ui.S(s.Icon+" ", ui.Plain), ui.S(fmt.Sprintf("%-10s", s.Name), ui.Bold), ui.S(s.About, ui.Dim))
	}
	at := slices.IndexFunc(scenes, func(s backdrop.Scene) bool { return s.ID == showing() })
	return ui.Emit(ui.PickMsg{Title: "Background", Items: items, At: max(0, at),
		Peek: func(i int) {
			if m.peek = nil; i >= 0 {
				m.peek = &scenes[i].ID
			}
		},
		Do: func(i int) tea.Cmd {
			m.peek = nil
			backdropSetting.Set(scenes[i].ID)
			return nil
		}})
}

// Package pullrequest is the screen for one pull request: a status header,
// and tabs for the conversation and the changed files. Review submission
// (approve / request changes / comment + queued line comments) lives here.
package pullrequest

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
	"github.com/tristanmatthias/gh-review/internal/pullrequest/checks"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/conversation"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/diff"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/session"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// pane is what a tab hosts.
type pane interface {
	SetSize(w, h int)
	Update(tea.Msg) (tea.Cmd, bool)
	View() *lipgloss.Layer
	Help() []ui.HelpSection
	// Goto moves to a place, and says whether it's there: not while what
	// it's in is loading, when it's called again.
	Goto(gh.Place) (tea.Cmd, bool)
}

// tabs declares the PR screen's tabs; the tab bar, number keys and click
// targets are all derived from it.
type tab = struct {
	Title string
	Count func(*session.Session) int
	Pane  func(*Model) pane
	Shot  string // screenshot of the tab (see ui.Shot); the first is the screen's own
	Doc   string // what the tab is for, in the docs
	Icon  string // its emoji in the docs
}

var tabs = []tab{
	{"Conversation", func(s *session.Session) int {
		if s.Detail == nil {
			return 0
		}
		return len(s.Detail.IssueComments) + len(s.Detail.Threads)
	}, func(m *Model) pane { return m.conv }, "", "", ""},
	{"Files changed", func(s *session.Session) int { return len(s.Files) }, func(m *Model) pane { return m.diff }, "pr-files",
		"The [changed files](@pullrequest/diff): a file list beside a syntax-highlighted diff, with review threads shown inline at their lines.", "📄"},
	{"Checks", checks.Count, func(m *Model) pane { return m.checks }, "pr-checks",
		"The [checks](@pullrequest/checks) that ran on the latest commit, workflow by workflow, opening on the first failure with the step that broke.", "🚦"},
}

// headerH is the boxed title card (border + title + meta + reviewers, if
// there are any + border), the tab bar and the rule under it.
func (m *Model) headerH() int {
	if d := m.s.Detail; d != nil && len(d.Reviewers) > 0 {
		return 7
	}
	return 6
}

type Model struct {
	s      *session.Session
	tab    int
	conv   *conversation.Model
	diff   *diff.Model
	checks *checks.Model
	goal   *gh.Place // where a link goes, until it has loaded
	w, h   int
}

func New(c *gh.Client, pr gh.PullRequest) *Model {
	s := session.New(c, pr)
	return &Model{s: s, conv: conversation.New(s), diff: diff.New(s), checks: checks.New(s)}
}

var keys = append(ui.TabKeys(len(tabs), func(m *Model) int { return m.tab }, (*Model).show, "`1` Conversation, `2` Files changed, `3` Checks"), ui.Keymap[*Model]{
	{Key: ui.K.PR.Submit, Help: "submit review", Icon: "🚀", Do: (*Model).submit, Shot: "pr-submit-review", Featured: "Send your line comments as one review: approve, comment or request changes.", ShotType: "Looks good, just the two notes above.",
		Doc: "Submits your review with any pending line comments. Choose the verdict when you send it: `ctrl+s` comment, `ctrl+y` approve, `ctrl+x` request changes. The summary is optional when approving or when there are pending comments."},
	{Key: ui.K.PR.Zen, Help: "zen mode", Icon: "🧘", When: func(m *Model) bool { return len(m.s.Files) > 0 }, Do: (*Model).toggleZen, Shot: "pr-zen", ShotThen: []string{"j", "j", "j", "j"},
		Featured: "Just the file in front of you, and a quiet game of reading every line.",
		Doc:      "Hides everything but the file you're reading: no header, tabs or line of keys (`?` still shows them). `t` slides the file list over the dimmed code, where `/` finds a file, `H` hides viewed ones and `esc` closes it. Threads fold to one line; `space` opens one. Press `Z` again, or `esc`, to leave.\n\nIt's also a game. Each changed line your cursor passes scores, times your **flow**, which goes up one for every 12 changed lines you read, to ×5: the circles at the bottom fill and change colour, and pulse at the top. Skimming loses it; stopping to think doesn't, and a comment scores extra. When you've read all of a file, `m` marks it viewed and brings up the next. After the last you get up to three stars: every file viewed, every line read, never skimmed."},
	{Key: ui.K.PR.Merge, Help: "merge", Icon: "🔀", When: (*Model).canMerge, Do: (*Model).merge, Shot: "pr-merge",
		Featured: "Merge when it's ready: squash, merge commit or rebase, with your own commit message.",
		Doc:      "Merges the pull request. Choose how as you confirm: `ctrl+s` squash and merge, `ctrl+g` a merge commit, `ctrl+r` rebase (only the ones the repository allows are offered). Type a commit message, first line the title, or leave it empty for GitHub's. Anything in the way, like failing checks, conflicts or missing approvals, is shown first. The box stays open while it merges, and if GitHub refuses, shows everything it said: `enter` goes back to try again, `y` copies it. On a [GitHub stack](https://docs.github.com/pull-requests/get-started/about-stacked-prs), the open pull requests below it merge with it, and are listed before you confirm."},
	{Key: ui.K.PR.Draft, Help: "draft / ready", Icon: "📝", When: (*Model).canEdit, Do: func(m *Model) tea.Cmd { return m.s.SetDraft(!m.s.PR.IsDraft) },
		Doc: "Marks a draft pull request ready for review, or turns an open one back into a draft."},
	{Key: ui.K.PR.Title, Help: "edit title", Icon: "🏷️", When: func(m *Model) bool { return m.s.Detail != nil && m.s.Detail.CanUpdate }, Do: func(m *Model) tea.Cmd { return m.s.EditTitle() },
		Doc: "Edits the pull request's title. `ctrl+s` saves, `esc` cancels. To edit the description, press `e` on it in the [conversation](@pullrequest/conversation)."},
	{Key: ui.K.List.Refresh, Help: "refresh", Icon: "🔄", Doc: "Reloads the pull request.", Do: func(m *Model) tea.Cmd { return m.s.Load() }},
	{Key: ui.K.App.Back, Help: "back", Icon: "🔙", Doc: "Goes back to where you opened it from.", Do: (*Model).back},
}...)

// Shots: each tab and what it declares, reached by its number key, plus the
// screen's own tagged keys.
func (m *Model) Shots() []ui.Shot {
	out := keys.Shots(m)
	for i, t := range tabs {
		key := ui.K.Tabs.Jump[i]
		if t.Shot != "" {
			out = append(out, ui.Shot{Name: t.Shot, Title: t.Title, Doc: t.Doc, Icon: t.Icon, KeyLabel: key, Pkg: ui.PkgOf(m), Keys: []string{key}})
		}
		if s, ok := t.Pane(m).(ui.Shooter); ok {
			out = append(out, ui.Prefixed(s.Shots(), key)...)
		}
	}
	return out
}

// ShowChecks opens the screen on the Checks tab.
func (m *Model) ShowChecks() *Model {
	m.tab = slices.IndexFunc(tabs, func(t tab) bool { return t.Title == "Checks" })
	return m
}

// ShowFiles opens the screen on the Files changed tab.
func (m *Model) ShowFiles() *Model {
	m.tab = slices.IndexFunc(tabs, func(t tab) bool { return t.Title == "Files changed" })
	return m
}

func (m *Model) Init() tea.Cmd { return tea.Batch(m.s.Load(), m.s.LoadChecks()) }

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	was := m.headerH()
	cmd := m.update(msg)
	if m.headerH() != was {
		m.SetSize(m.w, m.h)
	}
	cmd = tea.Batch(cmd, m.arrive())
	if m.pane() == pane(m.diff) {
		cmd = tea.Batch(cmd, m.diff.Fetch()) // the file it's now on, if all of it is wanted
	}
	return cmd
}

// Goto opens the tab p is in, and goes to it there as soon as it has
// loaded, unless you do something else first.
func (m *Model) Goto(p gh.Place) tea.Cmd {
	if p.Tab == gh.TabNone {
		return nil
	}
	m.show(int(p.Tab - gh.TabConversation)) // in the order of tabs
	m.goal = &p
	return m.arrive()
}

func (m *Model) arrive() tea.Cmd {
	if m.goal == nil {
		return nil
	}
	cmd, done := m.pane().Goto(*m.goal)
	if done {
		m.goal = nil
	}
	return cmd
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg.(type) {
	case tea.KeyPressMsg, ui.ClickMsg, ui.WheelMsg:
		m.goal = nil
	}
	switch msg := msg.(type) {
	case session.LoadedMsg:
		if msg.S != m.s {
			return nil
		}
		m.s.Apply(msg)
		if msg.Err != nil {
			return ui.Fail(msg.Err)
		}
		return nil
	case session.ChecksMsg:
		if msg.S != m.s {
			return nil
		}
		m.s.ApplyChecks(msg)
		load, _ := m.checks.Update(msg) // the selected job's log
		if checks.Running(m.s.Checks) { // follow them until they finish
			return tea.Batch(load, tea.Tick(checks.Poll, func(time.Time) tea.Msg { return m.s.LoadChecks()() }))
		}
		return load
	case checks.LogMsg, checks.JobsMsg:
		cmd, _ := m.checks.Update(msg)
		return cmd
	case diff.WholeMsg:
		if msg.S != m.s {
			return nil
		}
		cmd, _ := m.diff.Update(msg)
		return cmd
	case ui.DescribedMsg: // a task ticked in its description, over this
		if d := m.s.Detail; d != nil && msg.ID == m.s.PR.ID {
			d.Body = msg.Body
			m.s.Version++
		}
		return nil
	case session.UndoMsg:
		if msg.S != m.s {
			return nil
		}
		msg.Undo()
		return ui.Fail(msg.Err)
	case session.MutatedMsg:
		if msg.S != m.s {
			return nil
		}
		if msg.ClearDrafts {
			m.s.Drafts = nil
		}
		return tea.Batch(ui.Toast("✓ "+msg.Text), m.s.Load(), m.s.LoadChecks())
	case session.JumpMsg:
		m.show(1)
		m.diff.Focus(msg.Path, msg.Line, msg.Side)
		return nil
	case tea.KeyPressMsg:
		if cmd, ok := m.pane().Update(msg); ok {
			return cmd
		}
		cmd, _ := keys.Handle(m, msg)
		return cmd
	case ui.ClickMsg:
		if msg.Kind == "prtab" {
			m.show(msg.Index)
			return nil
		}
		cmd, _ := m.pane().Update(msg)
		return cmd
	case ui.WheelMsg:
		cmd, _ := m.pane().Update(msg)
		return cmd
	}
	return nil
}

// show opens a tab, leaving zen mode.
func (m *Model) show(i int) {
	m.setZen(false)
	m.tab = i
}

// Zen is whether the screen wants the whole terminal, without the app's
// header and footer.
func (m *Model) Zen() bool { return m.diff.Zen() }

func (m *Model) setZen(on bool) {
	if on != m.Zen() {
		m.diff.SetZen(on)
		m.SetSize(m.w, m.h)
	}
}

func (m *Model) toggleZen() tea.Cmd {
	if m.Zen() {
		m.setZen(false)
		return nil
	}
	m.ShowFiles()
	m.setZen(true)
	return ui.Toast(ui.K.PR.Zen.Label() + " or " + ui.K.App.Back.Label() + " to leave")
}

// back leaves zen mode, else the pull request.
func (m *Model) back() tea.Cmd {
	if m.Zen() {
		m.setZen(false)
		return nil
	}
	m.diff.Leave()
	return ui.Pop()
}

func (m *Model) pane() pane { return tabs[m.tab].Pane(m) }

func (m *Model) submit() tea.Cmd {
	n := len(m.s.Drafts)
	title := "Submit review"
	if n > 0 {
		title = "Submit review with " + ui.Plural(n, "pending comment")
	}
	var ctx []string
	cw := ui.ComposerInner(m.w)
	for _, d := range m.s.Drafts {
		ctx = append(ctx, ui.L(ui.PendingBadge.Seg(), ui.S(fmt.Sprintf(" %s:%d ", d.Path, d.Line), ui.FgS(ui.Cyan)),
			ui.S(strings.Join(strings.Fields(d.Body), " "), ui.Dim)).Render(cw, nil))
	}
	act := func(e gh.ReviewEvent) func(string) tea.Cmd {
		return func(b string) tea.Cmd { return m.s.Submit(e, b) }
	}
	return ui.Compose(ui.ComposeRequest{
		Title:   title,
		Context: ctx,
		Actions: []ui.ComposeAction{
			{Key: ui.K.Write.Send, Label: "comment", AllowEmpty: n > 0, Do: act(gh.EventComment)},
			{Key: ui.K.PR.Approve, Label: "approve", AllowEmpty: true, Do: act(gh.EventApprove)},
			{Key: ui.K.PR.RequestChanges, Label: "request changes", Do: act(gh.EventRequestChanges)},
		},
	})
}

func (m *Model) SetSize(w, h int) {
	m.w, m.h = w, h
	if !m.Zen() {
		h -= m.headerH()
	}
	for _, t := range tabs {
		t.Pane(m).SetSize(w, h)
	}
}

// Route is the open tab's: pullrequest/conversation, /diff or /checks.
func (m *Model) Route() string { return ui.PkgOf(m.pane()) }

func (m *Model) Crumb() string {
	return fmt.Sprintf("%s#%d", m.s.PR.Repo, m.s.PR.Number)
}

// Typing is true while the open tab has a text field focused, like the
// diff's search.
func (m *Model) Typing() bool {
	t, ok := m.pane().(interface{ Typing() bool })
	return ok && t.Typing()
}
func (m *Model) Help() []ui.HelpSection {
	return append(m.pane().Help(), keys.Section(m, "Pull request"))
}

// ---- view ----

func (m *Model) View() *lipgloss.Layer {
	if m.Zen() {
		return m.pane().View()
	}
	pr := m.s.PR
	root := ui.Canvas(m.h)

	title := ui.L(ui.Gap(1), ui.PRBadge(pr).Pill(), ui.S("  "+pr.Title, ui.Title), ui.S(fmt.Sprintf("  #%d", pr.Number), ui.FgS(ui.Cyan)))
	sep := ui.S("   ", ui.Dim)
	meta := ui.L(ui.Gap(1), ui.Lookup(ui.CheckBadges, pr.Checks).Long(), sep, ui.Lookup(ui.DecisionBadges, pr.Decision).Long(), sep)
	if d := m.s.Detail; d != nil {
		colour := map[bool]color.Color{true: ui.Yellow, false: ui.Muted}[d.Unresolved > 0]
		meta = append(meta, ui.S(fmt.Sprintf("● %d/%d unresolved", d.Unresolved, len(d.Threads)), ui.FgS(colour)), sep)
	}
	if pr.Mergeable == gh.MergeableConflict {
		meta = append(meta, ui.ConflictBadge.Long(), sep)
	}
	meta = append(append(meta, ui.Diffstat(pr.Additions, pr.Deletions)...), sep,
		ui.User(pr.Author), ui.S(" · ", ui.Dim), ui.S(pr.HeadRef, ui.FgS(ui.Teal)), ui.S(" → ", ui.Dim), ui.S(pr.BaseRef, ui.FgS(ui.Teal)))
	// title card: shaded, with a soft border. The border cells share the
	// card's background so there's no seam between frame and fill.
	panel := ui.Panel{Fill: ui.BgRaised}
	inner := panel.Inner(m.w)
	lines := []string{title.Render(inner, ui.BgRaised), meta.Render(inner, ui.BgRaised)}
	if d := m.s.Detail; d != nil && len(d.Reviewers) > 0 {
		lines = append(lines, append(ui.L(ui.Gap(1)), ui.Reviewers(d.Reviewers, inner-1)...).Render(inner, ui.BgRaised))
	}
	card := panel.Render(lines, m.w)
	root.AddLayers(lipgloss.NewLayer(card).ID("pr-header"))

	// tab bar: a full-width shaded strip (z 0) with the tabs and status on it (z 1)
	barY := m.headerH() - 2
	root.AddLayers(lipgloss.NewLayer(ui.L().Render(m.w, ui.BgRaised)).Y(barY))
	bar := ui.Tabs{Zone: "prtab", Active: m.tab}
	for _, t := range tabs {
		bar.Items = append(bar.Items, ui.Tab{Title: t.Title, Count: t.Count(m.s)})
	}
	root.AddLayers(bar.Layers(1, barY)...)
	x := 1 + bar.Width()
	var status ui.Line
	if m.s.Loading {
		status = append(status, ui.Busy("syncing")...)
	}
	if n := len(m.s.Drafts); n > 0 {
		status = append(status, ui.S(fmt.Sprintf("   ✎ %d pending · S to submit", n), ui.FgS(ui.Yellow)))
	}
	if len(status) > 0 {
		root.AddLayers(lipgloss.NewLayer(status.Render(status.Width(), ui.BgRaised)).X(x + 1).Y(barY).Z(1))
	}

	// the rule under the tabs fills as you review
	done, total := m.diff.Progress()
	root.AddLayers(lipgloss.NewLayer(m.diff.Bar().Render(m.w)).Y(m.headerH() - 1))
	if l := ui.L(ui.S(fmt.Sprintf("%d of %s reviewed ", done, ui.Plural(total, "line")), ui.Dim)); done > 0 && x+status.Width()+2+l.Width() <= m.w {
		root.AddLayers(lipgloss.NewLayer(l.Render(l.Width(), ui.BgRaised)).X(m.w - l.Width()).Y(barY).Z(1))
	}

	body := m.pane().View()
	return root.AddLayers(lipgloss.NewLayer("", body).Y(m.headerH()))
}

// FocusComment opens the conversation scrolled to one entry (see
// conversation.Model.Focus).
func (m *Model) FocusComment(key, comment string) *Model {
	m.tab = 0
	m.conv.Focus(key, comment)
	return m
}

// Link is what's selected in the open tab, else the pull request, for y.
func (m *Model) Link() (string, string) {
	if l, ok := m.pane().(ui.Linker); ok {
		if u, what := l.Link(); u != "" {
			return u, what
		}
	}
	return m.s.PR.URL, "pull request"
}

// PR is the pull request.
func (m *Model) PR() (gh.PullRequest, bool) { return m.s.PR, true }

// canEdit is whether you may change the pull request: it's open and you
// have write access.
func (m *Model) canEdit() bool {
	return m.s.Detail != nil && m.s.Detail.CanUpdate && m.s.PR.State == gh.StateOpen
}

func (m *Model) canMerge() bool {
	return m.canEdit() && !m.s.PR.IsDraft && len(m.s.Detail.MergeMethods) > 0
}

// mergeBlockers explains GitHub's merge state, when it's anything but clean.
var mergeBlockers = map[string]string{
	"BLOCKED":  "blocked: required reviews or checks aren't satisfied yet",
	"BEHIND":   "the branch is behind its base and may need updating first",
	"DIRTY":    "there are merge conflicts to resolve first",
	"UNSTABLE": "some checks are failing",
	"DRAFT":    "it's a draft",
	"UNKNOWN":  "GitHub is still working out whether it can merge",
}

func (m *Model) merge() tea.Cmd {
	d := m.s.Detail
	cw := ui.ComposerInner(m.w)
	ctx := []string{ui.L(ui.S(fmt.Sprintf("%s → %s", m.s.PR.HeadRef, m.s.PR.BaseRef), ui.FgS(ui.Cyan)), ui.S("  "+m.s.PR.Title, ui.Soft)).Render(cw, nil)}
	if why, ok := mergeBlockers[d.MergeState]; ok {
		ctx = append(ctx, ui.L(ui.S("⚠ "+why, ui.FgS(ui.Yellow))).Render(cw, nil))
	}
	title, into := fmt.Sprintf("Merge #%d", m.s.PR.Number), cmp.Or(d.Stack.Base, m.s.PR.BaseRef)
	if n := len(d.Stack.Below); n > 0 {
		title += fmt.Sprintf(" and %d below it", n)
		ctx = append(ctx, ui.L(ui.S("⚠ it's stacked, so these merge too:", ui.FgS(ui.Yellow))).Render(cw, nil))
		for _, p := range d.Stack.Below {
			ctx = append(ctx, ui.L(ui.S(fmt.Sprintf("  #%d", p.Number), ui.FgS(ui.Cyan)), ui.S("  "+p.Title, ui.Soft)).Render(cw, nil))
		}
	}
	how := map[gh.MergeMethod]ui.ComposeAction{
		gh.MergeSquash: {Key: ui.K.PR.Squash, Label: "squash and merge"},
		gh.MergeCommit: {Key: ui.K.PR.MergeCommit, Label: "merge commit"},
		gh.MergeRebase: {Key: ui.K.PR.Rebase, Label: "rebase"},
	}
	var acts []ui.ComposeAction
	for _, mm := range d.MergeMethods {
		a := how[mm]
		a.AllowEmpty = true
		a.Run, a.Busy = m.s.Merge(mm), "merging into "+into+"…"
		acts = append(acts, a)
	}
	return ui.Compose(ui.ComposeRequest{
		Title:       title + " into " + into,
		Context:     ctx,
		Label:       "commit message",
		Placeholder: "Optional: first line is the title. Empty uses GitHub's default.",
		Actions:     acts,
	})
}

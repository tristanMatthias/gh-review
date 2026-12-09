// Package pullrequest is the screen for one pull request: a status header,
// and tabs for the conversation and the changed files. Review submission
// (approve / request changes / comment + queued line comments) lives here.
package pullrequest

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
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
}

// tabs declares the PR screen's tabs; the tab bar, number keys and click
// targets are all derived from it.
var tabs = []struct {
	Title string
	Count func(*session.Session) int
	Pane  func(*Model) pane
	Shot  string // screenshot of the tab (see ui.Shot); the first is the screen's own
	Doc   string // what the tab is for, in the docs
	Icon  string // its emoji in the docs
}{
	{"Conversation", func(s *session.Session) int {
		if s.Detail == nil {
			return 0
		}
		return len(s.Detail.IssueComments) + len(s.Detail.Threads)
	}, func(m *Model) pane { return m.conv }, "", "", ""},
	{"Files changed", func(s *session.Session) int { return len(s.Files) }, func(m *Model) pane { return m.diff }, "pr-files",
		"The [changed files](@pullrequest/diff): a file list beside a syntax-highlighted diff, with review threads shown inline at their lines.", "📄"},
}

// headerH is the boxed title card (border + title + meta + border), the tab
// bar and the rule under it.
const headerH = 6

type Model struct {
	s    *session.Session
	tab  int
	conv *conversation.Model
	diff *diff.Model
	spin spinner.Model
	w, h int
}

func New(c *gh.Client, pr gh.PullRequest) *Model {
	s := session.New(c, pr)
	return &Model{s: s, conv: conversation.New(s), diff: diff.New(s),
		spin: spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(ui.FgS(ui.Blue)))}
}

var keys = ui.Keymap[*Model]{
	{Keys: []string{"tab"}, Label: "⇥/⇤", Help: "switch tab", Icon: "🔀", Doc: "Switches between Conversation and Files changed. `shift+tab` goes the other way.", Do: func(m *Model) tea.Cmd { m.tab = (m.tab + 1) % len(tabs); return nil }},
	{Keys: []string{"shift+tab"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.tab = (m.tab + len(tabs) - 1) % len(tabs); return nil }},
	{Keys: []string{"1"}, Label: "1/2", Help: "jump to tab", Icon: "🔢", Doc: "`1` opens Conversation, `2` Files changed.", Hidden: true, Do: func(m *Model) tea.Cmd { m.tab = 0; return nil }},
	{Keys: []string{"2"}, Hidden: true, Do: func(m *Model) tea.Cmd { m.tab = 1; return nil }},
	{Keys: []string{"S"}, Help: "submit review", Icon: "🚀", Do: (*Model).submit, Shot: "pr-submit-review", Featured: "Send your line comments as one review: approve, comment or request changes.", ShotType: "Looks good, just the two notes above.",
		Doc: "Submits your review with any pending line comments. Choose the verdict when you send it: `ctrl+s` comment, `ctrl+y` approve, `ctrl+x` request changes. The summary is optional when approving or when there are pending comments."},
	{Keys: []string{"M"}, Help: "merge", Icon: "🔀", When: (*Model).canMerge, Do: (*Model).merge, Shot: "pr-merge",
		Featured: "Merge when it's ready: squash, merge commit or rebase, with your own commit message.",
		Doc:      "Merges the pull request. Choose how as you confirm: `ctrl+s` squash and merge, `ctrl+g` a merge commit, `ctrl+r` rebase (only the ones the repository allows are offered). Type a commit message, first line the title, or leave it empty for GitHub's. Anything in the way, like failing checks, conflicts or missing approvals, is shown first."},
	{Keys: []string{"D"}, Help: "draft / ready", Icon: "📝", When: (*Model).canEdit, Do: func(m *Model) tea.Cmd { return m.s.SetDraft(!m.s.PR.IsDraft) },
		Doc: "Marks a draft pull request ready for review, or turns an open one back into a draft."},
	{Keys: []string{"o"}, Help: "browser", Icon: "🌐", Doc: "Opens the pull request on github.com.", Do: func(m *Model) tea.Cmd {
		return func() tea.Msg {
			if err := gh.OpenInBrowser(m.s.PR.URL); err != nil {
				return ui.ToastMsg{Text: err.Error(), Err: true}
			}
			return nil
		}
	}},
	{Keys: []string{"R"}, Help: "refresh", Icon: "🔄", Doc: "Reloads the pull request.", Do: func(m *Model) tea.Cmd { return tea.Batch(m.s.Load(), m.spin.Tick) }},
	{Keys: []string{"esc", "q"}, Help: "back", Icon: "🔙", Doc: "Goes back to where you opened it from.", Do: func(*Model) tea.Cmd { return ui.Pop() }},
}

// Shots: each tab and what it declares, reached by its number key, plus the
// screen's own tagged keys.
func (m *Model) Shots() []ui.Shot {
	out := keys.Shots(m)
	for i, t := range tabs {
		key := strconv.Itoa(i + 1)
		if t.Shot != "" {
			out = append(out, ui.Shot{Name: t.Shot, Title: t.Title, Doc: t.Doc, Icon: t.Icon, KeyLabel: key, Pkg: ui.PkgOf(m), Keys: []string{key}})
		}
		if s, ok := t.Pane(m).(ui.Shooter); ok {
			out = append(out, ui.Prefixed(s.Shots(), key)...)
		}
	}
	return out
}

func (m *Model) Init() tea.Cmd { return tea.Batch(m.s.Load(), m.spin.Tick) }

func (m *Model) Update(msg tea.Msg) tea.Cmd {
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
		return tea.Batch(ui.Toast("✓ "+msg.Text), m.s.Load(), m.spin.Tick)
	case session.JumpMsg:
		m.tab = 1
		m.diff.Focus(msg.Path, msg.Line, msg.Side)
		return nil
	case spinner.TickMsg:
		if !m.s.Loading {
			return nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return cmd
	case tea.KeyPressMsg:
		if cmd, ok := m.pane().Update(msg); ok {
			return cmd
		}
		cmd, _ := keys.Handle(m, msg)
		return cmd
	case ui.ClickMsg:
		if msg.Kind == "prtab" {
			m.tab = msg.Index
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

func (m *Model) pane() pane { return tabs[m.tab].Pane(m) }

func (m *Model) submit() tea.Cmd {
	n := len(m.s.Drafts)
	title := "Submit review"
	if n > 0 {
		title = fmt.Sprintf("Submit review with %d pending comment%s", n, map[bool]string{true: "", false: "s"}[n == 1])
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
			{Key: "ctrl+s", Label: "comment", AllowEmpty: n > 0, Do: act(gh.EventComment)},
			{Key: "ctrl+y", Label: "approve", AllowEmpty: true, Do: act(gh.EventApprove)},
			{Key: "ctrl+x", Label: "request changes", Do: act(gh.EventRequestChanges)},
		},
	})
}

func (m *Model) SetSize(w, h int) {
	m.w, m.h = w, h
	for _, t := range tabs {
		t.Pane(m).SetSize(w, h-headerH)
	}
}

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
	pr := m.s.PR
	root := lipgloss.NewLayer(strings.Repeat("\n", max(0, m.h-1)))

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
	meta = append(meta, ui.S(fmt.Sprintf("+%d", pr.Additions), ui.FgS(ui.Green)), ui.S(" ", ui.Dim),
		ui.S(fmt.Sprintf("-%d", pr.Deletions), ui.FgS(ui.Red)), sep,
		ui.S("@"+pr.Author, ui.FgS(ui.Magenta)), ui.S(" · ", ui.Dim), ui.S(pr.HeadRef, ui.FgS(ui.Teal)), ui.S(" → ", ui.Dim), ui.S(pr.BaseRef, ui.FgS(ui.Teal)))
	// title card: shaded, with a soft border. The border cells share the
	// card's background so there's no seam between frame and fill.
	card := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.Border).BorderBackground(ui.BgRaised).
		Render(title.Render(m.w-2, ui.BgRaised) + "\n" + meta.Render(m.w-2, ui.BgRaised))
	root.AddLayers(lipgloss.NewLayer(card))

	// tab bar: a full-width shaded strip (z 0) with the tabs and status on it (z 1)
	const barY = 4
	root.AddLayers(lipgloss.NewLayer(ui.L().Render(m.w, ui.BgRaised)).Y(barY))
	x := 1
	for i, t := range tabs {
		label := ui.L(ui.S(" "+t.Title+" ", ui.Soft), ui.S(fmt.Sprintf("%d ", t.Count(m.s)), ui.Dim))
		var bg color.Color = ui.BgRaised
		if i == m.tab {
			label = ui.L(ui.S(" "+t.Title+" ", ui.FgS(ui.Bg).Bold(true)), ui.S(fmt.Sprintf("%d ", t.Count(m.s)), ui.FgS(ui.BgRaised)))
			bg = ui.Blue
		}
		root.AddLayers(lipgloss.NewLayer(label.Render(label.Width(), bg)).X(x).Y(barY).Z(1).ID(ui.Zone("prtab", i)))
		x += label.Width() + 1
	}
	var status ui.Line
	if m.s.Loading {
		status = append(status, ui.S(m.spin.View()+" syncing", ui.Dim))
	}
	if n := len(m.s.Drafts); n > 0 {
		status = append(status, ui.S(fmt.Sprintf("   ✎ %d pending · S to submit", n), ui.FgS(ui.Yellow)))
	}
	if len(status) > 0 {
		root.AddLayers(lipgloss.NewLayer(status.Render(status.Width(), ui.BgRaised)).X(x + 1).Y(barY).Z(1))
	}

	root.AddLayers(lipgloss.NewLayer(ui.FgS(ui.Border).Render(strings.Repeat("─", m.w))).Y(headerH - 1))

	body := m.pane().View()
	return root.AddLayers(lipgloss.NewLayer("", body).Y(headerH))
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
	how := map[gh.MergeMethod]ui.ComposeAction{
		gh.MergeSquash: {Key: "ctrl+s", Label: "squash and merge"},
		gh.MergeCommit: {Key: "ctrl+g", Label: "merge commit"},
		gh.MergeRebase: {Key: "ctrl+r", Label: "rebase"},
	}
	var acts []ui.ComposeAction
	for _, mm := range d.MergeMethods {
		a := how[mm]
		a.AllowEmpty = true
		a.Do = func(msg string) tea.Cmd { return m.s.Merge(mm, msg) }
		acts = append(acts, a)
	}
	return ui.Compose(ui.ComposeRequest{
		Title:       fmt.Sprintf("Merge #%d into %s", m.s.PR.Number, m.s.PR.BaseRef),
		Context:     ctx,
		Label:       "commit message",
		Placeholder: "Optional: first line is the title. Empty uses GitHub's default.",
		Actions:     acts,
	})
}

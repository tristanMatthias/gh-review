// Package session is the shared state of one open pull request — its detail,
// diff and locally queued review comments — plus every action you can take on
// it, expressed as tea.Cmds.
package session

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/bluekeyes/go-gitdiff/gitdiff"

	"github.com/tristanmatthias/gh-review/internal/conflicts"
	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/stack"
	"github.com/tristanmatthias/gh-review/internal/store"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Session shows the store's copy of the pull request: Sync takes it as it is
// now.
type Session struct {
	GH     *gh.Client
	PR     gh.PullRequest
	Detail *gh.Detail
	Files  []*gitdiff.File // with Detail: which are viewed is in that
	Drafts []gh.DraftThread
	// Checks is what ran on the head commit; nil until loaded. ChecksErr
	// is why it couldn't load, shown in the Checks tab only.
	Checks    *gh.Checks
	ChecksErr error
	// Conflicts is where it clashes with its base branch, once they're
	// known; nil until then, and if it doesn't. ConflictsErr is why they
	// couldn't be found.
	Conflicts    *conflicts.Report
	ConflictsErr error
	// Stack is the whole stack it's in, Stack{} until that's known and if
	// it's in none.
	Stack   stack.Stack
	Version int // bumps whenever anything changes, so views can memoise

	store *store.Store
	pr    *store.PR
	seen  int // the pr's version it has
}

type (
	// JumpMsg asks the PR screen to show a location in the diff.
	JumpMsg struct {
		Path string
		Line int
		Side gh.Side
	}
	// ConflictsMsg asks the PR screen to show its conflicts.
	ConflictsMsg struct{}
	// pollMsg is that checks which were running may have got further.
	pollMsg struct {
		s     *Session
		loads int64
	}
)

func New(st *store.Store, pr gh.PullRequest) *Session {
	s := &Session{GH: st.GH, PR: pr, store: st, pr: st.PR(pr), seen: -1}
	s.Sync()
	return s
}

// Sync takes what's changed in the store.
func (s *Session) Sync() {
	if s.pr.Version() == s.seen {
		return
	}
	s.seen = s.pr.Version()
	s.PR, s.Detail, s.Drafts, s.ChecksErr = s.pr.Now(), s.pr.Detail.Data, s.pr.Drafts(), s.pr.Checks.Err
	if s.Detail != nil {
		s.Files = s.pr.Diff.Data
	}
	if s.pr.Checks.Has {
		c := s.pr.Checks.Data
		s.Checks = &c
	}
	s.Stack = s.pr.Stack.Data
	s.Conflicts, s.ConflictsErr = nil, s.pr.Conflicts.Err
	if q := s.pr.Conflicts; q.Has && s.Conflicting() {
		r := q.Data
		s.Conflicts = &r
	}
	s.Version++
}

// Loading is whether any of what's shown is on its way.
func (s *Session) Loading() bool {
	return s.pr != nil && (s.pr.Detail.Loading() || s.pr.Diff.Loading() || s.pr.Conflicts.Loading() && s.FindingConflicts())
}

// Conflicting is whether GitHub says it has conflicts with its base branch.
func (s *Session) Conflicting() bool {
	state := ""
	if s.Detail != nil {
		state = s.Detail.MergeState
	}
	return conflicts.Expected(s.PR, state)
}

// FindingConflicts is whether they're on their way.
func (s *Session) FindingConflicts() bool {
	return s.Conflicting() && s.Conflicts == nil && s.ConflictsErr == nil
}

// DiffMoved is whether Files are from before the latest push.
func (s *Session) DiffMoved() bool { return s.pr.Diff.Loading() }

// Open loads what isn't here and what may have changed; Refresh loads
// everything again.
func (s *Session) Open() tea.Cmd    { return tea.Batch(s.pr.Open(), s.pr.UseConflicts()) }
func (s *Session) Refresh() tea.Cmd { return s.pr.Refresh() }

// Update follows the store.
func (s *Session) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case store.ChangedMsg:
		s.Sync()
		d, f, c := s.pr.Detail, s.pr.Diff, s.pr.Checks
		find := s.pr.UseConflicts() // as soon as GitHub says there are some
		switch {
		case msg.Loaded == d && d.Err != nil && !d.Has: // with something to show, the store says
			return ui.Fail(d.Err)
		case msg.Loaded == f && f.Err != nil && !f.Has:
			return tea.Batch(find, ui.Fail(f.Err))
		case msg.Loaded == c && c.Has && running(c.Data): // follow them until they finish
			loads := c.Loads()
			return tea.Batch(find, tea.Tick(pollEvery, func(time.Time) tea.Msg { return pollMsg{s, loads} }))
		}
		return find
	case store.StaleMsg:
		return tea.Batch(s.pr.Detail.Invalidate(), s.pr.Stack.Invalidate())
	case pollMsg:
		if msg.s == s && msg.loads == s.pr.Checks.Loads() { // else someone has looked since
			return s.pr.Checks.Refresh()
		}
	}
	return nil
}

// pollEvery is how often checks that are still running are loaded again.
const pollEvery = 10 * time.Second

// running is whether any of them still are.
func running(c gh.Checks) bool {
	for _, w := range c.Workflows {
		if !w.Outcome.Done() {
			return true
		}
	}
	for _, e := range c.External {
		if !e.Outcome.Done() {
			return true
		}
	}
	return false
}

// Rerun re-runs a workflow run's failed jobs.
func (s *Session) Rerun(w gh.Workflow) tea.Cmd {
	return s.store.Rerun(s.PR, w.ID, ui.ToastMsg{Text: "✓ re-running " + w.Name})
}

// Log, Jobs and File are what the tabs load as you look at them.
func (s *Session) Log(j gh.Job) *store.Query[string]           { return s.store.Log(s.PR.Repo, j) }
func (s *Session) Jobs(run gh.Workflow) *store.Query[[]gh.Job] { return s.store.Jobs(s.PR.Repo, run) }
func (s *Session) File(path string) *store.Query[string] {
	return s.store.File(s.PR.Repo, s.PR.HeadSHA, path)
}

// ---- actions ----

// now takes a change the store has just made, for what's done next with it.
func (s *Session) now(cmd tea.Cmd) tea.Cmd { s.Sync(); return cmd }

func (s *Session) Comment(body string) tea.Cmd {
	return s.now(s.store.Comment(s.PR, body, "comment posted"))
}

func (s *Session) Reply(threadID, body string) tea.Cmd {
	return s.now(s.store.Reply(s.PR, threadID, body, "reply posted"))
}

// ---- editing ----

// edit asks for a text's new version; id is what it's of.
func (s *Session) edit(id string, r ui.EditRequest) tea.Cmd {
	what := r.Label
	if what == "" {
		what = "comment"
	}
	pr := s.PR.ID // Saved runs off Update: nothing of the session is read there
	r.Saved = func(body string) tea.Msg {
		saved := s.store.SavedBody(pr, id, body)
		if r.OneLine {
			saved = s.store.SavedTitle(id, body)
		}
		return tea.BatchMsg{saved, ui.Toast("✓ " + what + " saved")}
	}
	return ui.Edit(r)
}

// EditComment edits a top-level comment.
func (s *Session) EditComment(c gh.Comment) tea.Cmd {
	return s.edit(c.ID, ui.EditRequest{Title: "Edit " + ui.Whose(c.Yours, c.Author, "comment"), Text: c.Body,
		Save: func(b string) error { return s.GH.EditComment(c.ID, b) }})
}

// EditThreadComment edits a comment in a review thread.
func (s *Session) EditThreadComment(t gh.Thread, c gh.Comment) tea.Cmd {
	return s.edit(c.ID, ui.EditRequest{Title: fmt.Sprintf("Edit %s on %s:%d", ui.Whose(c.Yours, c.Author, "comment"), t.Path, t.Line), Text: c.Body,
		Save: func(b string) error { return s.GH.EditThreadComment(c.ID, b) }})
}

// EditReview edits a review's summary.
func (s *Session) EditReview(r gh.Review) tea.Cmd {
	return s.edit(r.ID, ui.EditRequest{Title: "Edit " + ui.Whose(r.Yours, r.Author, "review"), Label: "review", Text: r.Body,
		Save: func(b string) error { return s.GH.EditReview(r.ID, b) }})
}

// EditDescription edits the pull request's description.
func (s *Session) EditDescription() tea.Cmd {
	return s.edit(s.PR.ID, ui.EditRequest{Title: fmt.Sprintf("Edit the description of #%d", s.PR.Number), Label: "description", Text: s.Detail.Body, AllowEmpty: true,
		Save: func(b string) error { return s.GH.EditDescription(s.PR.ID, b) }})
}

// EditTitle edits the pull request's title.
func (s *Session) EditTitle() tea.Cmd {
	return s.edit(s.PR.ID, ui.EditRequest{Title: fmt.Sprintf("Edit the title of #%d", s.PR.Number), Label: "title", Text: s.PR.Title, OneLine: true,
		Save: func(b string) error { return s.GH.EditTitle(s.PR.ID, b) }})
}

// A Text is something you may change the tasks of: whose body it is, and
// how to save it.
type Text struct {
	ID   string
	Save func(id, body string) error
}

// SetTask ticks a task.
func (s *Session) SetTask(t Text, p ui.MarkdownPart, on bool) tea.Cmd {
	return s.now(s.store.SetTask(s.PR.ID, t.ID, p, on, t.Save))
}

// EditDraft changes a pending comment, which is only here so far.
func (s *Session) EditDraft(i int) tea.Cmd {
	d := s.Drafts[i]
	return ui.Compose(ui.ComposeRequest{
		Title:   fmt.Sprintf("Edit your pending comment on %s:%d", d.Path, d.Line),
		Initial: d.Body,
		Actions: []ui.ComposeAction{{Key: ui.K.Write.Send, Label: "save", Do: func(b string) tea.Cmd {
			ds := slices.Clone(s.Drafts)
			if i < len(ds) {
				ds[i].Body = b
			}
			return s.setDrafts(ds, "pending comment saved")
		}}},
	})
}

// setDrafts keeps the pending comments in the store, where they outlive this
// screen.
func (s *Session) setDrafts(ds []gh.DraftThread, done string) tea.Cmd {
	s.pr.SetDrafts(ds)
	s.Sync()
	return tea.Batch(ui.Emit(store.ChangedMsg{}), ui.Toast(done))
}

func (s *Session) AddDraft(d gh.DraftThread) tea.Cmd {
	ds := append(slices.Clone(s.Drafts), d)
	return s.setDrafts(ds, fmt.Sprintf("added to review · %d pending · S to submit", len(ds)))
}

func (s *Session) DropDraft(i int) tea.Cmd {
	if i < 0 || i >= len(s.Drafts) {
		return nil
	}
	return s.setDrafts(slices.Delete(slices.Clone(s.Drafts), i, i+1), "draft discarded")
}

func (s *Session) ToggleResolved(t gh.Thread) tea.Cmd {
	verb := map[bool]string{true: "thread resolved", false: "thread reopened"}[!t.IsResolved]
	return s.now(s.store.SetResolved(s.PR.ID, t.ID, !t.IsResolved, verb))
}

// React adds your reaction to a comment or review, or takes it away: 👀
// for viewed, 👍 for done (see the inbox list).
func (s *Session) React(id string, r gh.Reaction, on bool) tea.Cmd {
	verb := map[gh.Reaction][2]string{gh.ReactEyes: {"no longer viewed", "👀 viewed"}, gh.ReactThumbsUp: {"back on your list", "✓ done"}}[r]
	return s.now(s.store.React(s.PR.ID, id, r, on, verb[map[bool]int{false: 0, true: 1}[on]]))
}

func (s *Session) PostLine(d gh.DraftThread) tea.Cmd {
	return s.now(s.store.Review(s.PR, gh.EventComment, "", []gh.DraftThread{d}, "comment posted"))
}

func (s *Session) Submit(event gh.ReviewEvent, body string) tea.Cmd {
	return s.now(s.store.SubmitReview(s.PR, event, body, "review submitted: "+strings.ToLower(strings.ReplaceAll(string(event), "_", " "))))
}

// Merge merges the pull request as it is now, with the stack it's shown
// with. message is the commit's: its first line the headline, the rest the
// body; empty leaves GitHub's default.
func (s *Session) Merge(method gh.MergeMethod) func(message string) (string, tea.Cmd, error) {
	pr, stack := s.PR, s.Detail.Stack
	return func(message string) (string, tea.Cmd, error) {
		head, body, _ := strings.Cut(strings.TrimSpace(message), "\n")
		queued, err := s.GH.Merge(pr, stack, method, strings.TrimSpace(head), strings.TrimSpace(body))
		if err != nil {
			return "", nil, err
		}
		what := fmt.Sprintf("#%d", pr.Number)
		if n := len(stack.Below); n > 0 {
			what += fmt.Sprintf(" and %d below it", n)
		}
		if queued {
			return what + " in the merge queue", nil, nil
		}
		return "merged " + what, s.store.Merged(pr, stack.Below), nil
	}
}

// SetDraft turns the pull request into a draft, or marks it ready for review.
func (s *Session) SetDraft(draft bool) tea.Cmd {
	return s.now(s.store.SetDraft(s.PR, draft, map[bool]string{true: "converted to draft", false: "ready for review"}[draft]))
}

// Viewed reports whether you've marked path as viewed.
func (s *Session) Viewed(path string) bool { return s.Detail != nil && s.Detail.Viewed[path] }

// ToggleViewed flips a file's viewed mark.
func (s *Session) ToggleViewed(path string) tea.Cmd {
	if s.Detail == nil {
		return nil
	}
	return s.now(s.store.SetViewed(s.PR.ID, path, !s.Viewed(path)))
}

// Threads returns the review threads anchored in path.
func (s *Session) Threads(path string) []gh.Thread {
	if s.Detail == nil {
		return nil
	}
	var out []gh.Thread
	for _, t := range s.Detail.Threads {
		if t.Path == path {
			out = append(out, t)
		}
	}
	return out
}

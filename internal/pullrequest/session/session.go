// Package session is the shared state of one open pull request — its detail,
// diff and locally queued review comments — plus every action you can take on
// it, expressed as tea.Cmds.
package session

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/bluekeyes/go-gitdiff/gitdiff"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

type Session struct {
	GH     *gh.Client
	PR     gh.PullRequest
	Detail *gh.Detail
	Files  []*gitdiff.File
	Drafts []gh.DraftThread
	// Checks is what ran on the head commit; nil until loaded. ChecksErr
	// is why it couldn't load, shown in the Checks tab only.
	Checks    *gh.Checks
	ChecksErr error
	Loading   bool
	Err       error
	Version   int // bumps whenever anything changes, so views can memoise

	ticks ticks
}

type (
	LoadedMsg struct {
		S      *Session
		Detail *gh.Detail
		Files  []*gitdiff.File
		Err    error
	}
	// MutatedMsg reports a successful write; the PR screen toasts and reloads.
	MutatedMsg struct {
		S           *Session
		Text        string
		ClearDrafts bool
	}
	ChangedMsg struct{} // local-only change (drafts)
	// UndoMsg reverts an optimistic change whose write failed.
	UndoMsg struct {
		S    *Session
		Err  error
		Undo func()
	}
	// ChecksMsg is the checks, (re)loaded.
	ChecksMsg struct {
		S      *Session
		Checks gh.Checks
		Err    error
	}
	// JumpMsg asks the PR screen to show a location in the diff.
	JumpMsg struct {
		Path string
		Line int
		Side gh.Side
	}
)

func New(c *gh.Client, pr gh.PullRequest) *Session { return &Session{GH: c, PR: pr} }

func (s *Session) Load() tea.Cmd {
	s.Loading = true
	return func() tea.Msg {
		var (
			wg     sync.WaitGroup
			detail *gh.Detail
			raw    string
			e1, e2 error
		)
		wg.Go(func() { detail, e1 = s.GH.Detail(s.PR.ID) })
		wg.Go(func() { raw, e2 = s.GH.Diff(s.PR.Repo, s.PR.Number) })
		wg.Wait()
		if e1 != nil {
			return LoadedMsg{S: s, Err: e1}
		}
		if e2 != nil {
			return LoadedMsg{S: s, Detail: detail, Err: fmt.Errorf("diff: %w", e2)}
		}
		files, _, err := gitdiff.Parse(strings.NewReader(raw))
		return LoadedMsg{S: s, Detail: detail, Files: files, Err: err}
	}
}

func (s *Session) Apply(m LoadedMsg) {
	s.Loading, s.Err = false, m.Err
	if m.Detail != nil {
		s.Detail, s.PR = m.Detail, m.Detail.PullRequest
		s.PR.Roles = s.PR.Roles | m.Detail.Roles
	}
	if m.Files != nil {
		s.Files = m.Files
	}
	s.Version++
}

// LoadChecks fetches what ran on the head commit.
func (s *Session) LoadChecks() tea.Cmd {
	return func() tea.Msg {
		c, err := s.GH.Checks(s.PR.Repo, s.PR.HeadSHA, s.PR.HeadRef)
		return ChecksMsg{S: s, Checks: c, Err: err}
	}
}

// ApplyChecks takes loaded checks; a failed reload keeps the last ones.
func (s *Session) ApplyChecks(m ChecksMsg) {
	s.ChecksErr = m.Err
	if m.Err == nil {
		s.Checks = &m.Checks
	}
	s.Version++
}

// Rerun re-runs a workflow run's failed jobs.
func (s *Session) Rerun(w gh.Workflow) tea.Cmd {
	return s.do("re-running "+w.Name, func() error { return s.GH.RerunFailed(s.PR.Repo, w.ID) })
}

// ---- actions ----

// do runs a write in the background and reports it as a MutatedMsg / toast.
func (s *Session) do(done string, f func() error) tea.Cmd {
	return func() tea.Msg {
		if err := f(); err != nil {
			return ui.ToastMsg{Text: err.Error(), Err: true}
		}
		return MutatedMsg{S: s, Text: done}
	}
}

func (s *Session) Comment(body string) tea.Cmd {
	return s.do("comment posted", func() error { return s.GH.Comment(s.PR.ID, body) })
}

func (s *Session) Reply(threadID, body string) tea.Cmd {
	return s.do("reply posted", func() error { return s.GH.Reply(threadID, body) })
}

// ---- editing ----

func (s *Session) edit(r ui.EditRequest) tea.Cmd {
	what := r.Label
	if what == "" {
		what = "comment"
	}
	r.Saved = func(string) tea.Msg { return MutatedMsg{S: s, Text: what + " saved"} }
	return ui.Edit(r)
}

// EditComment edits a top-level comment.
func (s *Session) EditComment(c gh.Comment) tea.Cmd {
	return s.edit(ui.EditRequest{Title: "Edit " + ui.Whose(c.Yours, c.Author, "comment"), Text: c.Body,
		Save: func(b string) error { return s.GH.EditComment(c.ID, b) }})
}

// EditThreadComment edits a comment in a review thread.
func (s *Session) EditThreadComment(t gh.Thread, c gh.Comment) tea.Cmd {
	return s.edit(ui.EditRequest{Title: fmt.Sprintf("Edit %s on %s:%d", ui.Whose(c.Yours, c.Author, "comment"), t.Path, t.Line), Text: c.Body,
		Save: func(b string) error { return s.GH.EditThreadComment(c.ID, b) }})
}

// EditReview edits a review's summary.
func (s *Session) EditReview(r gh.Review) tea.Cmd {
	return s.edit(ui.EditRequest{Title: "Edit " + ui.Whose(r.Yours, r.Author, "review"), Label: "review", Text: r.Body,
		Save: func(b string) error { return s.GH.EditReview(r.ID, b) }})
}

// EditDescription edits the pull request's description.
func (s *Session) EditDescription() tea.Cmd {
	return s.edit(ui.EditRequest{Title: fmt.Sprintf("Edit the description of #%d", s.PR.Number), Label: "description", Text: s.Detail.Body, AllowEmpty: true,
		Save: func(b string) error { return s.GH.EditDescription(s.PR.ID, b) }})
}

// EditTitle edits the pull request's title.
func (s *Session) EditTitle() tea.Cmd {
	return s.edit(ui.EditRequest{Title: fmt.Sprintf("Edit the title of #%d", s.PR.Number), Label: "title", Text: s.PR.Title, OneLine: true,
		Save: func(b string) error { return s.GH.EditTitle(s.PR.ID, b) }})
}

// A Text is something you may change the tasks of: whose body it is, and
// how to save it.
type Text struct {
	ID   string
	Save func(id, body string) error
}

// body is where a text is kept.
func (s *Session) body(id string) *string {
	d := s.Detail
	if d == nil {
		return nil
	}
	if id == s.PR.ID {
		return &d.Body
	}
	for i := range d.IssueComments {
		if c := &d.IssueComments[i]; c.ID == id {
			return &c.Body
		}
	}
	for i := range d.Reviews {
		if r := &d.Reviews[i]; r.ID == id {
			return &r.Body
		}
	}
	for i := range d.Threads {
		for j := range d.Threads[i].Comments {
			if c := &d.Threads[i].Comments[j]; c.ID == id {
				return &c.Body
			}
		}
	}
	return nil
}

// ticks are the tasks on their way to GitHub, one at a time: each is a
// change to a whole text, so two at once would undo one another.
type ticks struct {
	sync.Mutex
	saving sync.Mutex
	want   map[string]bool // as last set, by text and line
}

// SetTask ticks a task at once and saves it in the background, to the text
// as it is on GitHub by then, so nobody's edits are lost. It's undone if
// that fails.
func (s *Session) SetTask(t Text, p ui.MarkdownPart, on bool) tea.Cmd {
	set := func(on bool) {
		if b := s.body(t.ID); b != nil {
			*b, _ = ui.SetTask(*b, p, on)
			s.Version++
		}
	}
	set(on)
	key := t.ID + " " + p.Key()
	s.ticks.Lock()
	if s.ticks.want == nil {
		s.ticks.want = map[string]bool{}
	}
	s.ticks.want[key] = on
	s.ticks.Unlock()
	return func() tea.Msg {
		s.ticks.saving.Lock()
		defer s.ticks.saving.Unlock()
		s.ticks.Lock()
		on := s.ticks.want[key] // changed your mind while the last one was saving
		s.ticks.Unlock()
		now, err := s.GH.Body(t.ID)
		if err == nil {
			next, ok := ui.SetTask(now, p, on)
			switch {
			case !ok:
				err = errors.New("that task has changed on GitHub: R to refresh")
			case next != now:
				err = t.Save(t.ID, next)
			}
		}
		if err != nil {
			return UndoMsg{S: s, Err: err, Undo: func() { set(!on) }}
		}
		return nil
	}
}

// EditDraft changes a pending comment, which is only here so far.
func (s *Session) EditDraft(i int) tea.Cmd {
	d := s.Drafts[i]
	return ui.Compose(ui.ComposeRequest{
		Title:   fmt.Sprintf("Edit your pending comment on %s:%d", d.Path, d.Line),
		Initial: d.Body,
		Actions: []ui.ComposeAction{{Key: ui.K.Write.Send, Label: "save", Do: func(b string) tea.Cmd {
			s.Drafts[i].Body = b
			s.Version++
			return tea.Batch(ui.Emit(ChangedMsg{}), ui.Toast("pending comment saved"))
		}}},
	})
}

func (s *Session) ToggleResolved(t gh.Thread) tea.Cmd {
	verb := map[bool]string{true: "thread resolved", false: "thread reopened"}[!t.IsResolved]
	return s.do(verb, func() error { return s.GH.SetResolved(t.ID, !t.IsResolved) })
}

// React adds your reaction to a comment or review, or takes it away: 👀
// for viewed, 👍 for done (see the inbox list).
func (s *Session) React(id string, r gh.Reaction, on bool) tea.Cmd {
	verb := map[gh.Reaction][2]string{gh.ReactEyes: {"no longer viewed", "👀 viewed"}, gh.ReactThumbsUp: {"back on your list", "✓ done"}}[r]
	return s.do(verb[map[bool]int{false: 0, true: 1}[on]], func() error { return s.GH.React(id, r, on) })
}

func (s *Session) PostLine(d gh.DraftThread) tea.Cmd {
	return s.do("comment posted", func() error {
		return s.GH.SubmitReview(s.PR.ID, gh.EventComment, "", []gh.DraftThread{d})
	})
}

func (s *Session) AddDraft(d gh.DraftThread) tea.Cmd {
	s.Drafts = append(s.Drafts, d)
	s.Version++
	return tea.Batch(ui.Emit(ChangedMsg{}), ui.Toast(fmt.Sprintf("added to review · %d pending · S to submit", len(s.Drafts))))
}

func (s *Session) DropDraft(i int) tea.Cmd {
	if i < 0 || i >= len(s.Drafts) {
		return nil
	}
	s.Drafts = append(s.Drafts[:i:i], s.Drafts[i+1:]...)
	s.Version++
	return tea.Batch(ui.Emit(ChangedMsg{}), ui.Toast("draft discarded"))
}

func (s *Session) Submit(event gh.ReviewEvent, body string) tea.Cmd {
	drafts := append([]gh.DraftThread(nil), s.Drafts...)
	return func() tea.Msg {
		if err := s.GH.SubmitReview(s.PR.ID, event, body, drafts); err != nil {
			return ui.ToastMsg{Text: err.Error(), Err: true}
		}
		return MutatedMsg{S: s, Text: "review submitted: " + strings.ToLower(strings.ReplaceAll(string(event), "_", " ")), ClearDrafts: true}
	}
}

// Merge merges the pull request. message is the commit's: its first line
// the headline, the rest the body; empty leaves GitHub's default.
func (s *Session) Merge(method gh.MergeMethod, message string) tea.Cmd {
	head, body, _ := strings.Cut(strings.TrimSpace(message), "\n")
	return s.do("merged #"+fmt.Sprint(s.PR.Number), func() error {
		return s.GH.Merge(s.PR.ID, method, strings.TrimSpace(head), strings.TrimSpace(body))
	})
}

// SetDraft turns the pull request into a draft, or marks it ready for review.
func (s *Session) SetDraft(draft bool) tea.Cmd {
	done := map[bool]string{true: "converted to draft", false: "ready for review"}[draft]
	return s.do(done, func() error { return s.GH.SetDraft(s.PR.ID, draft) })
}

// Viewed reports whether you've marked path as viewed.
func (s *Session) Viewed(path string) bool { return s.Detail != nil && s.Detail.Viewed[path] }

// ToggleViewed flips a file's viewed mark immediately and syncs it in the
// background, undoing it if GitHub refuses.
func (s *Session) ToggleViewed(path string) tea.Cmd {
	if s.Detail == nil {
		return nil
	}
	set := func(v bool) { s.Detail.Viewed[path] = v; s.Version++ }
	was := s.Viewed(path)
	set(!was)
	return func() tea.Msg {
		if err := s.GH.SetViewed(s.PR.ID, path, !was); err != nil {
			return UndoMsg{S: s, Err: err, Undo: func() { set(was) }}
		}
		return nil
	}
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

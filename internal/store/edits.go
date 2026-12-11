package store

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Everything you can change. Each is made here at once, wherever the thing
// shows, and on GitHub in the background: see Write. done is what to say once
// it has worked.

// sending starts the ID of what GitHub hasn't given one yet. It can't be
// answered or marked until it has.
const sending = "sending:"

var errSending = errors.New("that's still being sent: try again in a moment")

func (s *Store) send(id string, write func() error) func() error {
	if strings.HasPrefix(id, sending) {
		return func() error { return errSending }
	}
	return write
}

func (s *Store) newID() string {
	s.ids++
	return fmt.Sprint(sending, s.ids)
}

func said(done string) tea.Msg {
	if done == "" {
		return nil
	}
	return ui.ToastMsg{Text: "✓ " + done}
}

// Comment says something on the pull request.
func (s *Store) Comment(pr gh.PullRequest, body, done string) tea.Cmd {
	c := s.mine(body)
	return s.Write(func() error { return s.GH.Comment(pr.ID, body) }, said(done),
		s.detail(pr.ID, func(d *gh.Detail) {
			if !has(d.IssueComments, c) {
				d.IssueComments = append(d.IssueComments, c)
				d.Comments = len(d.IssueComments)
			}
		}),
		s.inbox(func(all []gh.Inbox) []gh.Inbox {
			if slices.ContainsFunc(all, func(it gh.Inbox) bool { return it.Kind == gh.ActComment && it.PR.ID == pr.ID && same(comment(it), c) }) {
				return all
			}
			return append(all, gh.Inbox{Ownership: c.Ownership, PR: s.listed(pr), Kind: gh.ActComment, ID: c.ID, Author: c.Author, Body: body, At: c.CreatedAt})
		}))
}

// Reply adds to a review thread.
func (s *Store) Reply(pr gh.PullRequest, thread, body, done string) tea.Cmd {
	c := s.mine(body)
	return s.Write(s.send(thread, func() error { return s.GH.Reply(thread, body) }), said(done),
		s.detail(pr.ID, func(d *gh.Detail) {
			for i := range d.Threads {
				if t := &d.Threads[i]; t.ID == thread && !has(t.Comments, c) {
					t.Comments = append(t.Comments, c)
				}
			}
		}),
		s.inbox(func(all []gh.Inbox) []gh.Inbox {
			i := slices.IndexFunc(all, func(it gh.Inbox) bool { return it.Thread != nil && it.Thread.ID == thread })
			if i < 0 || has(all[i].Thread.Comments, c) {
				return all
			}
			t := *all[i].Thread
			t.Comments = append(slices.Clone(t.Comments), c)
			for j := range all {
				if all[j].Thread != nil && all[j].Thread.ID == thread {
					all[j].Thread = &t
				}
			}
			return append(all, gh.Inbox{Ownership: c.Ownership, PR: all[i].PR, Kind: gh.ActThread, ID: c.ID, Author: c.Author, Body: body, At: c.CreatedAt,
				Thread: &t, Index: len(t.Comments) - 1})
		}))
}

// Review sends a review with line comments. Yours is no longer asked for.
// What it does to the pull request's decision is GitHub's to say.
func (s *Store) Review(pr gh.PullRequest, event gh.ReviewEvent, body string, drafts []gh.DraftThread, done string, more ...Edit) tea.Cmd {
	me := s.Me.Data.Login
	r := gh.Review{Ownership: gh.Ownership{Yours: true}, ID: s.newID(), Author: me, Body: body, CreatedAt: ui.Now(),
		State: map[gh.ReviewEvent]gh.ReviewState{gh.EventApprove: gh.ReviewApproved, gh.EventRequestChanges: gh.ReviewChangesRequested}[event]}
	if r.State == "" {
		r.State = gh.ReviewCommented
	}
	var threads []gh.Thread
	for _, d := range drafts {
		threads = append(threads, gh.Thread{ID: s.newID(), ReviewID: r.ID, Path: d.Path, Line: d.Line, StartLine: d.StartLine, Side: d.Side,
			Comments: []gh.Comment{s.mine(d.Body)}})
	}
	edits := append([]Edit{
		s.detail(pr.ID, func(d *gh.Detail) {
			if slices.ContainsFunc(d.Reviews, func(x gh.Review) bool { return x.State == r.State && same(written(x), written(r)) }) {
				return
			}
			d.Reviews = append(d.Reviews, r)
			d.Threads = append(d.Threads, threads...)
			if me != d.Author {
				was := slices.IndexFunc(d.Reviewers, func(x gh.Reviewer) bool { return !x.Team && x.Name == me })
				switch {
				case was < 0:
					d.Reviewers = append(d.Reviewers, gh.Reviewer{Name: me, State: r.State})
				case r.State != gh.ReviewCommented || d.Reviewers[was].State == "": // a comment doesn't take back a verdict
					d.Reviewers[was] = gh.Reviewer{Name: me, State: r.State}
				}
				gh.SortReviewers(d.Reviewers)
			}
		}),
		s.PRs.Edit(func(all []gh.PullRequest) []gh.PullRequest {
			return each(all, func(p *gh.PullRequest) {
				if p.ID != pr.ID {
					return
				}
				p.ThreadCount += len(threads)
				p.Unresolved += len(threads)
				if p.Author != me {
					p.Roles = p.Roles&^(gh.RoleReviewer|gh.RoleDirect) | gh.RoleInvolved
				}
			})
		}),
		s.inbox(func(all []gh.Inbox) []gh.Inbox {
			on := s.listed(pr)
			there := func(c gh.Comment) bool {
				return slices.ContainsFunc(all, func(it gh.Inbox) bool { return it.PR.ID == pr.ID && same(comment(it), c) })
			}
			if (r.State != gh.ReviewCommented || strings.TrimSpace(body) != "") && !there(written(r)) {
				all = append(all, gh.Inbox{Ownership: r.Ownership, PR: on, Kind: gh.ActReview, ID: r.ID, Author: me, Body: body, At: r.CreatedAt, Review: r.State})
			}
			for _, t := range threads {
				if c := t.Comments[0]; !there(c) {
					all = append(all, gh.Inbox{Ownership: c.Ownership, PR: on, Kind: gh.ActThread, ID: c.ID, Author: me, Body: c.Body, At: c.CreatedAt, Thread: &t})
				}
			}
			return all
		}),
	}, more...)
	return s.Write(func() error { return s.GH.SubmitReview(pr.ID, event, body, drafts) }, said(done), edits...)
}

// SubmitReview is a Review with the line comments waiting on the pull
// request.
func (s *Store) SubmitReview(pr gh.PullRequest, event gh.ReviewEvent, body, done string) tea.Cmd {
	p := s.PR(pr)
	return s.Review(pr, event, body, slices.Clone(p.drafts), done, p.sendDrafts())
}

// React adds your reaction to a comment or review, or takes it away.
func (s *Store) React(pr, id string, r gh.Reaction, on bool, done string) tea.Cmd {
	set := func(mine *gh.Reactions) {
		*mine = slices.DeleteFunc(slices.Clone(*mine), func(x gh.Reaction) bool { return x == r })
		if on {
			*mine = append(*mine, r)
		}
	}
	return s.Write(s.send(id, func() error { return s.GH.React(id, r, on) }), said(done),
		s.detail(pr, func(d *gh.Detail) {
			eachComment(d, func(c *gh.Comment) {
				if c.ID == id {
					set(&c.Mine)
				}
			})
			for i := range d.Reviews {
				if d.Reviews[i].ID == id {
					set(&d.Reviews[i].Mine)
				}
			}
		}),
		s.inbox(func(all []gh.Inbox) []gh.Inbox {
			for i := range all {
				if all[i].ID == id {
					set(&all[i].Mine)
				}
			}
			return all
		}))
}

// SetResolved resolves or reopens a review thread.
func (s *Store) SetResolved(pr, id string, on bool, done string) tea.Cmd {
	return s.Write(s.send(id, func() error { return s.GH.SetResolved(id, on) }), said(done),
		s.detail(pr, func(d *gh.Detail) {
			for i := range d.Threads {
				if d.Threads[i].ID == id {
					d.Threads[i].IsResolved = on
				}
			}
		}),
		s.inbox(func(all []gh.Inbox) []gh.Inbox {
			for i := range all {
				if t := all[i].Thread; t != nil && t.ID == id {
					set := *t
					set.IsResolved = on
					all[i].Thread = &set
				}
			}
			return all
		}),
		s.PRs.Edit(func(all []gh.PullRequest) []gh.PullRequest {
			return each(all, func(p *gh.PullRequest) {
				if p.ID == pr {
					p.Unresolved = max(0, min(p.ThreadCount, p.Unresolved+map[bool]int{true: -1, false: 1}[on]))
				}
			})
		}))
}

// SetViewed marks a file viewed, or not.
func (s *Store) SetViewed(pr, path string, on bool) tea.Cmd {
	return s.Write(func() error { return s.GH.SetViewed(pr, path, on) }, nil,
		s.detail(pr, func(d *gh.Detail) { d.Viewed[path] = on }))
}

// SetDraft turns the pull request into a draft, or marks it ready.
func (s *Store) SetDraft(pr gh.PullRequest, draft bool, done string) tea.Cmd {
	p := s.PR(pr)
	return s.Write(func() error { return s.GH.SetDraft(pr.ID, draft) },
		doMsg{func() tea.Cmd { return tea.Batch(ui.Emit(said(done)), p.Checks.Invalidate()) }}, // being ready starts some
		s.pr(pr.ID, func(p *gh.PullRequest) { p.IsDraft = draft })...)
}

// Rerun runs a workflow's failed jobs again, then loads the checks. then is
// sent once they're running, if any.
func (s *Store) Rerun(pr gh.PullRequest, run int64, then ...tea.Msg) tea.Cmd {
	return s.Write(func() error { return s.GH.RerunFailed(pr.Repo, run) }, doMsg{func() tea.Cmd {
		cmds := []tea.Cmd{s.PR(pr).Checks.Invalidate()}
		for _, m := range then {
			cmds = append(cmds, ui.Emit(m))
		}
		return tea.Batch(cmds...)
	}})
}

// SetTask ticks a task in a text of the pull request. It's saved to the text
// as it is on GitHub by then, so nobody's edits are lost.
func (s *Store) SetTask(pr, id string, task ui.MarkdownPart, on bool, save func(id, body string) error) tea.Cmd {
	write := s.tasks.Save(id, task, on, s.GH.Body, save)
	return s.Write(s.send(id, func() error { _, err := write(); return err }), nil,
		s.body(pr, id, func(b string) string { b, _ = ui.SetTask(b, task, on); return b })...)
}

// Merged is that a pull request has been, with those numbered below in its
// stack.
func (s *Store) Merged(pr gh.PullRequest, below []gh.PullRequest) tea.Cmd {
	is := func(p gh.PullRequest) bool {
		return p.ID == pr.ID || p.Repo == pr.Repo && slices.ContainsFunc(below, func(b gh.PullRequest) bool { return b.Number == p.Number })
	}
	return s.did(func() []Edit {
		return []Edit{
			s.detail(pr.ID, func(d *gh.Detail) { d.State = gh.StateMerged }),
			s.PRs.Edit(func(all []gh.PullRequest) []gh.PullRequest { return slices.DeleteFunc(slices.Clone(all), is) }),
			s.inbox(func(all []gh.Inbox) []gh.Inbox {
				return slices.DeleteFunc(all, func(it gh.Inbox) bool { return is(it.PR) })
			}),
		}
	})
}

// SavedBody is that a text of the pull request now says body: its
// description, whose ID is the pull request's, a comment or a review.
func (s *Store) SavedBody(pr, id, body string) tea.Cmd {
	return s.did(func() []Edit { return s.body(pr, id, func(string) string { return body }) })
}

// SavedTitle is that the pull request is now called title.
func (s *Store) SavedTitle(pr, title string) tea.Cmd {
	return s.did(func() []Edit { return s.pr(pr, func(p *gh.PullRequest) { p.Title = title }) })
}

// did makes edits GitHub already has. They're made in Update, as what's
// said to have been done usually is from a command, off it.
func (s *Store) did(edits func() []Edit) tea.Cmd {
	return ui.Emit(doMsg{func() tea.Cmd {
		for _, e := range edits() {
			e.apply()
			e.sent()()
		}
		return ui.Emit(ChangedMsg{})
	}})
}

// ---- edits to each part ----

// detail edits a copy of a pull request's detail, if it's here.
func (s *Store) detail(id string, f func(*gh.Detail)) Edit {
	p, ok := s.prs.items[id]
	if !ok {
		return Edit{apply: func() {}, undo: func() {}, sent: func() func() { return func() {} }}
	}
	return p.it.Detail.Edit(func(d *gh.Detail) *gh.Detail {
		if d == nil {
			return nil
		}
		c := *d
		c.IssueComments, c.Reviews, c.Reviewers, c.Threads = slices.Clone(d.IssueComments), slices.Clone(d.Reviews), slices.Clone(d.Reviewers), slices.Clone(d.Threads)
		for i := range c.Threads {
			c.Threads[i].Comments = slices.Clone(c.Threads[i].Comments)
		}
		if c.Viewed = maps.Clone(d.Viewed); c.Viewed == nil {
			c.Viewed = map[string]bool{}
		}
		f(&c)
		c.ThreadCount, c.Unresolved = len(c.Threads), 0
		for _, t := range c.Threads {
			if !t.IsResolved {
				c.Unresolved++
			}
		}
		return &c
	})
}

// inbox edits a copy of every comment. Threads are shared: replace them.
func (s *Store) inbox(f func([]gh.Inbox) []gh.Inbox) Edit {
	return s.Inbox.Edit(func(all []gh.Inbox) []gh.Inbox { return f(slices.Clone(all)) })
}

// pr edits the pull request itself, everywhere it is.
func (s *Store) pr(id string, f func(*gh.PullRequest)) []Edit {
	one := func(p *gh.PullRequest) {
		if p.ID == id {
			f(p)
		}
	}
	return []Edit{
		s.detail(id, func(d *gh.Detail) { one(&d.PullRequest) }),
		s.PRs.Edit(func(all []gh.PullRequest) []gh.PullRequest { return each(all, one) }),
		s.inbox(func(all []gh.Inbox) []gh.Inbox { return each(all, func(it *gh.Inbox) { one(&it.PR) }) }),
	}
}

// body edits a text of the pull request, everywhere it is.
func (s *Store) body(pr, id string, f func(string) string) []Edit {
	return []Edit{
		s.detail(pr, func(d *gh.Detail) {
			if id == pr {
				d.Body = f(d.Body)
			}
			eachComment(d, func(c *gh.Comment) {
				if c.ID == id {
					c.Body = f(c.Body)
				}
			})
			for i := range d.Reviews {
				if r := &d.Reviews[i]; r.ID == id {
					r.Body = f(r.Body)
				}
			}
		}),
		s.inbox(func(all []gh.Inbox) []gh.Inbox {
			return each(all, func(it *gh.Inbox) {
				if it.ID == id {
					it.Body = f(it.Body)
				}
			})
		}),
	}
}

func eachComment(d *gh.Detail, f func(*gh.Comment)) {
	for i := range d.IssueComments {
		f(&d.IssueComments[i])
	}
	for i := range d.Threads {
		for j := range d.Threads[i].Comments {
			f(&d.Threads[i].Comments[j])
		}
	}
}

// each is all, with f having changed each one; all is left alone.
func each[T any](all []T, f func(*T)) []T {
	out := slices.Clone(all)
	for i := range out {
		f(&out[i])
	}
	return out
}

// listed is pr as the lists have it, with what it is to you.
func (s *Store) listed(pr gh.PullRequest) gh.PullRequest {
	for _, p := range s.PRs.Data {
		if p.ID == pr.ID {
			return p
		}
	}
	return pr
}

// mine is something you've just written.
func (s *Store) mine(body string) gh.Comment {
	return gh.Comment{Ownership: gh.Ownership{Yours: true}, ID: s.newID(), Author: s.Me.Data.Login, Body: body, CreatedAt: ui.Now()}
}

func comment(it gh.Inbox) gh.Comment {
	return gh.Comment{ID: it.ID, Author: it.Author, Body: it.Body, CreatedAt: it.At}
}

func written(r gh.Review) gh.Comment {
	return gh.Comment{ID: r.ID, Author: r.Author, Body: r.Body, CreatedAt: r.CreatedAt}
}

// has is whether c has come back from GitHub already, in a load that left
// just after it was sent: it would show twice.
func has(cs []gh.Comment, c gh.Comment) bool {
	return slices.ContainsFunc(cs, func(x gh.Comment) bool { return same(x, c) })
}

// same is whether x, from GitHub, is c, sent from here. Their clocks may
// not quite agree.
func same(x, c gh.Comment) bool {
	text := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	return !strings.HasPrefix(x.ID, sending) && x.Author == c.Author && text(x.Body) == text(c.Body) && x.CreatedAt.After(c.CreatedAt.Add(-time.Minute))
}

// Package store is everything the app knows from GitHub, once: pages don't
// keep their own copies, they show what's here. So a thing is downloaded one
// time however many pages show it, and a change made on one shows on all.
//
//   - A Query is one thing from GitHub, kept up to date. Pages call Use when
//     they start, read Data whenever they draw, and get a ChangedMsg when it's
//     different.
//   - Write changes something on GitHub, and what's here at once: it's undone
//     if GitHub says no.
//   - A PR is everything about one pull request, as queries of its own. It's
//     kept when you leave it, so opening it again is instant.
//   - Anything written through the client, by whatever means, has what it may
//     have changed loaded again (see Sync).
//
// To add something: a field on Store, and its query in New. Like a page, the
// store is only touched from Update; only fetch and write run elsewhere.
package store

import (
	"time"

	tea "charm.land/bubbletea/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// refreshEvery is how often the lists are loaded again when nothing has
// changed here.
const refreshEvery = 2 * time.Minute

// Me is who's logged in.
type Me struct{ Login, FirstName string }

type Store struct {
	GH    *gh.Client
	Me    *Query[Me]
	PRs   *Query[[]gh.PullRequest] // the open ones you have a part in
	Inbox *Query[[]gh.Inbox]       // the comments on them
	Filed *Query[[]gh.Issue]       // the issues you've filed, and what's happened on them

	prs   cache[*PR]
	logs  cache[*Query[string]]
	jobs  cache[*Query[[]gh.Job]]
	files cache[*Query[string]]

	searches cache[*Query[[]gh.Issue]] // for issues like one being written

	tasks         ui.TaskSaver
	wrote, marked int64 // the client's changes that have been dealt with
	writing       int   // changes shown here that GitHub hasn't answered yet
	ids           int   // made up for what it hasn't got yet
}

func New(c *gh.Client) *Store {
	s := &Store{
		GH: c,
		Me: query(0, func() (Me, error) {
			login, err := c.Viewer()
			if err != nil {
				return Me{}, err
			}
			return Me{login, c.FirstName()}, nil
		}),
		PRs:   query(refreshEvery, c.PullRequests),
		Inbox: query(refreshEvery, c.Inbox),
		prs:   cache[*PR]{most: keepPRs, keep: func(p *PR) bool { return len(p.drafts) > 0 }},
		logs:  cache[*Query[string]]{most: keepLogs},
		jobs:  cache[*Query[[]gh.Job]]{most: keepJobs},
		files: cache[*Query[string]]{most: keepFiles},

		searches: cache[*Query[[]gh.Issue]]{most: keepSearches},
	}
	s.Filed = query(refreshEvery, s.filed(s.FiledIDs()))
	return s
}

// ChangedMsg tells every screen that something here is different. Loaded is
// the query that has just been loaded, or nil for a change made here.
type ChangedMsg struct{ Loaded any }

// StaleMsg is that something has been written to GitHub: whatever pull
// request a screen has open may have changed.
type StaleMsg struct{}

// doMsg brings what happened elsewhere back to Update.
type doMsg struct{ do func() tea.Cmd }

// Update takes the store's own messages. The app gives it every one first.
func (s *Store) Update(msg tea.Msg) (cmd tea.Cmd, mine bool) {
	if m, ok := msg.(doMsg); ok {
		return m.do(), true
	}
	return nil, false
}

// Sync loads again what's out of date, once something has been written to
// GitHub. The client counts what it writes, so nothing has to say so. The app
// calls it after every message. While a change is being sent it waits, as a
// load then might or might not have it.
func (s *Store) Sync() tea.Cmd {
	wrote, marked := s.GH.Wrote(), s.GH.Marked()
	if s.writing > 0 || wrote == s.wrote && marked == s.marked {
		return nil
	}
	cmds := []tea.Cmd{s.Inbox.Invalidate(), ui.Emit(StaleMsg{})}
	if wrote != s.wrote { // your 👀 and 👍 are only on the comments
		cmds = append(cmds, s.PRs.Invalidate())
	}
	s.wrote, s.marked = wrote, marked
	return tea.Batch(cmds...)
}

// An Edit is a change to a query's data that GitHub has yet to agree to: see
// Query.Edit.
type Edit struct {
	apply, undo func()
	sent        func() func() // asked once it's written: what settles it
}

// Write makes edits here at once, and runs write in the background. If that
// fails they're undone, and it says why; if not, done is sent, if any. With
// edits, what it returns must be run.
func (s *Store) Write(write func() error, done tea.Msg, edits ...Edit) tea.Cmd {
	if len(edits) > 0 {
		s.writing++
	}
	for _, e := range edits {
		e.apply()
	}
	changed := ui.Emit(ChangedMsg{})
	finish := func() {
		if len(edits) > 0 {
			s.writing--
		}
	}
	run := func() tea.Msg {
		if err := write(); err != nil {
			return doMsg{func() tea.Cmd {
				finish()
				for _, e := range edits {
					e.undo()
				}
				return tea.Batch(changed, ui.Fail(err))
			}}
		}
		settle := make([]func(), len(edits))
		for i, e := range edits {
			settle[i] = e.sent()
		}
		return doMsg{func() tea.Cmd {
			finish()
			for _, f := range settle {
				f()
			}
			if done == nil {
				return nil
			}
			return ui.Emit(done)
		}}
	}
	if len(edits) == 0 {
		return run
	}
	return tea.Batch(changed, run)
}

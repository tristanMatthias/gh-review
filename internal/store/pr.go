package store

import (
	"fmt"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/bluekeyes/go-gitdiff/gitdiff"

	"github.com/tristanmatthias/gh-review/internal/conflicts"
	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/stack"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// How much is kept of what there's one of for each pull request, job or
// file. What was used longest ago makes way for more.
const (
	keepPRs   = 30
	keepLogs  = 20 // they can be megabytes
	keepJobs  = 50
	keepFiles = 200
)

// PR is everything about one pull request. It's kept after you leave it, so
// it's there at once when you come back, and so are the comments you haven't
// sent.
type PR struct {
	Detail *Query[*gh.Detail]      // Data is nil until it Has
	Diff   *Query[[]*gitdiff.File] // of the head commit: only loaded again when that moves
	Checks *Query[gh.Checks]       // what ran on it
	// Conflicts is where it clashes with its base branch. It's only
	// loaded when asked for (see UseConflicts), and again when either
	// branch moves.
	Conflicts *Query[conflicts.Report]
	// Stack is the whole stack it's in (see package stack), Stack{} if
	// none. Once it's loaded, the rest of the stack has it too.
	Stack *Query[stack.Stack]

	drafts    []gh.DraftThread
	changes   int
	known     gh.PullRequest // the newest there is of it, from anywhere
	checks    func(gh.PullRequest) func() (gh.Checks, error)
	conflicts func(gh.PullRequest) func() (conflicts.Report, error)
	stack     func(gh.PullRequest) func() (stack.Stack, error)
}

// PR is the store's copy of pr.
func (s *Store) PR(pr gh.PullRequest) *PR {
	p := s.prs.get(pr.ID, func() *PR { return s.newPR(pr) })
	if pr.UpdatedAt.After(p.known.UpdatedAt) {
		p.moved(pr)
	}
	return p
}

func (s *Store) newPR(pr gh.PullRequest) *PR {
	c, id, repo, n := s.GH, pr.ID, pr.Repo, pr.Number
	p := &PR{known: pr, checks: func(pr gh.PullRequest) func() (gh.Checks, error) {
		return func() (gh.Checks, error) { return c.Checks(pr.Repo, pr.HeadSHA, pr.HeadRef) }
	}}
	p.Checks = query(0, p.checks(pr))
	p.conflicts = func(pr gh.PullRequest) func() (conflicts.Report, error) {
		return func() (conflicts.Report, error) {
			if pr.Mergeable == gh.MergeableYes || pr.State != gh.StateOpen { // it doesn't conflict, or not any more
				return conflicts.Report{Ours: pr.BaseRef, Theirs: pr.HeadRef}, nil
			}
			return conflicts.Find(c, pr)
		}
	}
	p.Conflicts = query(0, p.conflicts(pr))
	p.stack = func(pr gh.PullRequest) func() (stack.Stack, error) {
		return func() (stack.Stack, error) {
			f, err := c.Family(pr.ID)
			if err != nil {
				return stack.Stack{}, err
			}
			return stack.Of(pr, f), nil
		}
	}
	p.Stack = query(0, p.stack(pr))
	p.Stack.then = func() tea.Cmd { s.shareStack(p.Stack.base); return nil }
	p.Detail = query(0, func() (*gh.Detail, error) {
		var (
			wg    sync.WaitGroup
			d     *gh.Detail
			err   error
			stack gh.Stack
			who   []gh.Reviewer
		)
		wg.Go(func() { d, err = c.Detail(id) })
		wg.Go(func() { stack, _ = c.Stack(id) })   // merging asks again, and minds if it's wrong
		wg.Go(func() { who, _ = c.Reviewers(id) }) // an extra: the page does without
		wg.Wait()
		if err != nil {
			return nil, err
		}
		d.Stack, d.Reviewers = stack, who
		return d, nil
	})
	p.Detail.then = func() tea.Cmd {
		p.moved(p.Detail.base.PullRequest)
		return tea.Batch(p.Diff.catchUp(), p.Checks.catchUp(), p.Conflicts.catchUp())
	}
	p.Diff = query(0, func() ([]*gitdiff.File, error) {
		raw, err := c.Diff(repo, n)
		if err != nil {
			return nil, fmt.Errorf("diff: %w", err)
		}
		files, _, err := gitdiff.Parse(strings.NewReader(raw))
		return files, err
	})
	return p
}

// moved takes newer word of the pull request. If it's on another commit or
// branch, its diff and checks are out of date.
func (p *PR) moved(pr gh.PullRequest) {
	was := p.known
	if pr.Roles == 0 { // only the lists know them
		pr.Roles = was.Roles
	}
	p.known = pr
	p.Checks.fetch, p.Conflicts.fetch, p.Stack.fetch = p.checks(pr), p.conflicts(pr), p.stack(pr)
	if pr.HeadRef != was.HeadRef || pr.BaseRef != was.BaseRef || pr.State != was.State {
		p.Stack.stale = true
	}
	if pr.HeadSHA != was.HeadSHA || pr.BaseRef != was.BaseRef {
		p.Diff.stale, p.Checks.stale = true, true
	}
	if pr.HeadSHA != was.HeadSHA || pr.BaseSHA != was.BaseSHA || pr.BaseRef != was.BaseRef || (pr.Mergeable == gh.MergeableConflict) != (was.Mergeable == gh.MergeableConflict) {
		p.Conflicts.stale = true
	}
}

// shareStack gives a stack to every one in it that hasn't got one: they're
// in the same stack.
func (s *Store) shareStack(st stack.Stack) {
	for _, m := range st.Members {
		if q := s.PR(m).Stack; !q.Has && !q.busy {
			q.set(st)
		}
	}
}

// MakeStack makes a chain of branches a GitHub stack, and says how it went
// with a stack.MadeMsg. Once it's one, each of it asks GitHub for its stack
// again.
func (s *Store) MakeStack(st stack.Stack) tea.Cmd {
	return func() tea.Msg {
		err := s.GH.MakeStack(st.Repo, st.Numbers())
		return doMsg{func() tea.Cmd {
			cmds := []tea.Cmd{ui.Emit(stack.MadeMsg{Key: st.Key, Err: err})}
			for _, p := range st.Members {
				if err == nil {
					cmds = append(cmds, s.PR(p).Stack.Invalidate())
				}
			}
			return tea.Batch(cmds...)
		}}
	}
}

// KnownStack is the whole stack pr is in, if it's been loaded: it isn't
// loaded for asking.
func (s *Store) KnownStack(pr gh.PullRequest) (stack.Stack, bool) {
	if x, ok := s.prs.items[pr.ID]; ok && x.it.Stack.Has {
		return x.it.Stack.Data, true
	}
	return stack.Stack{}, false
}

// UseConflicts loads the conflicts, if GitHub says there are any, and
// they aren't here. If they couldn't be had, it doesn't try again until
// something moves.
func (p *PR) UseConflicts() tea.Cmd {
	d := p.Detail
	if !d.Has || !conflicts.Expected(p.Now(), d.Data.MergeState) || p.Conflicts.Err != nil && !p.Conflicts.stale {
		return nil
	}
	return p.Conflicts.Use()
}

// Open loads what's missing, and what may have changed since it was last
// looked at; what there is shows meanwhile.
func (p *PR) Open() tea.Cmd {
	return tea.Batch(p.Detail.Refresh(), p.Diff.Use(), p.Checks.Refresh(), p.Stack.Use())
}

// Refresh loads all of it again.
func (p *PR) Refresh() tea.Cmd {
	return tea.Batch(p.Detail.Refresh(), p.Diff.Refresh(), p.Checks.Refresh(), p.Stack.Refresh())
}

// Now is the pull request as it is.
func (p *PR) Now() gh.PullRequest {
	if !p.Detail.Has {
		return p.known
	}
	pr := p.Detail.Data.PullRequest
	pr.Roles = p.known.Roles
	return pr
}

// Version goes up whenever any of it changes.
func (p *PR) Version() int {
	return p.changes + p.Detail.changes + p.Diff.changes + p.Checks.changes + p.Conflicts.changes + p.Stack.changes
}

// Drafts are your line comments that haven't been sent.
func (p *PR) Drafts() []gh.DraftThread { return p.drafts }

func (p *PR) SetDrafts(ds []gh.DraftThread) { p.drafts = ds; p.changes++ }

// sendDrafts empties them at once, and gives them back if GitHub says no.
func (p *PR) sendDrafts() Edit {
	var was []gh.DraftThread
	return Edit{
		apply: func() { was = p.drafts; p.SetDrafts(nil) },
		undo:  func() { p.SetDrafts(append(was[:len(was):len(was)], p.drafts...)) },
		sent:  func() func() { return func() {} },
	}
}

// Log is a finished job's log, Jobs an earlier run's jobs, and File a file
// at a commit. None of them change.
func (s *Store) Log(repo string, j gh.Job) *Query[string] {
	return s.logs.get(fmt.Sprint(repo, " ", j.ID, " ", j.Completed.Unix()), func() *Query[string] {
		return query(0, func() (string, error) { return s.GH.JobLog(repo, j.ID) })
	})
}

func (s *Store) Jobs(repo string, run gh.Workflow) *Query[[]gh.Job] {
	return s.jobs.get(fmt.Sprint(repo, " ", run.ID, " ", run.Attempt, " ", run.Updated.Unix()), func() *Query[[]gh.Job] {
		return query(0, func() ([]gh.Job, error) { return s.GH.Jobs(repo, run.ID) })
	})
}

func (s *Store) File(repo, sha, path string) *Query[string] {
	return s.files.get(repo+" "+sha+" "+path, func() *Query[string] {
		return query(0, func() (string, error) { return s.GH.File(repo, sha, path) })
	})
}

// cache keeps the things used last. keep is for what mustn't go.
type cache[T any] struct {
	most  int
	keep  func(T) bool
	items map[string]*cached[T]
	clock int
}

type cached[T any] struct {
	it   T
	used int
}

func (c *cache[T]) get(key string, make func() T) T {
	c.clock++
	x, ok := c.items[key]
	if !ok {
		if c.items == nil {
			c.items = map[string]*cached[T]{}
		}
		if len(c.items) >= c.most {
			c.drop()
		}
		x = &cached[T]{it: make()}
		c.items[key] = x
	}
	x.used = c.clock
	return x.it
}

func (c *cache[T]) drop() {
	oldest := ""
	for k, x := range c.items {
		if (c.keep == nil || !c.keep(x.it)) && (oldest == "" || x.used < c.items[oldest].used) {
			oldest = k
		}
	}
	delete(c.items, oldest)
}

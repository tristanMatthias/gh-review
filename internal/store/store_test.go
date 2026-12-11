package store

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/github/githubtest"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// run runs the store's commands until there are none, as the app would, and
// is what else came of them. A query's timer isn't waited for: use every 0.
func run(s *Store, cmd tea.Cmd) (got []tea.Msg) {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, c := range b {
			got = append(got, run(s, c)...)
		}
		return got
	}
	if next, mine := s.Update(msg); mine {
		return run(s, next)
	}
	return append(got, msg)
}

// server is a list kept elsewhere.
type server struct {
	list  []string
	err   error
	loads int
}

func (s *server) query() *Query[[]string] {
	return query(0, func() ([]string, error) { s.loads++; return slices.Clone(s.list), s.err })
}

func add(x string) func([]string) []string {
	return func(l []string) []string { return append(slices.Clone(l), x) }
}

func want(t *testing.T, q *Query[[]string], words string) {
	t.Helper()
	if got := strings.Join(q.Data, " "); got != words {
		t.Errorf("have %q, want %q", got, words)
	}
}

func TestLoadedOnceHoweverManyUseIt(t *testing.T) {
	on := &server{list: []string{"a"}}
	q, s := on.query(), &Store{}
	if !q.Loading() {
		t.Error("nothing's been asked for yet, but it will be: show that it's loading")
	}
	first, second := q.Use(), q.Use()
	run(s, second)
	run(s, first)
	run(s, q.Use())
	if want(t, q, "a"); on.loads != 1 || q.Loading() {
		t.Errorf("%d loads, loading %v", on.loads, q.Loading())
	}
}

func TestChangedWhileLoading(t *testing.T) {
	on := &server{list: []string{"a"}}
	q, s := on.query(), &Store{}
	if q.Invalidate() != nil {
		t.Error("nobody uses it: it needn't be loaded")
	}
	load := q.Use()
	for range 2 {
		if q.Invalidate() != nil {
			t.Error("two loads at once")
		}
	}
	run(s, load)
	if on.loads != 2 {
		t.Errorf("%d loads, want the first and one more for what changed", on.loads)
	}
}

func TestWriteShowsAtOnce(t *testing.T) {
	on := &server{list: []string{"a"}}
	q, s := on.query(), &Store{}
	run(s, q.Use())

	stale := q.Refresh()() // it left GitHub before the write
	write := s.Write(func() error { on.list = append(on.list, "b"); return nil }, "done", q.Edit(add("b")))
	want(t, q, "a b")
	run(s, func() tea.Msg { return stale })
	want(t, q, "a b") // and can't take it back
	if got := run(s, write); !slices.Contains(got, tea.Msg("done")) {
		t.Errorf("no word of it being done: %v", got)
	}
	run(s, q.Refresh())
	want(t, q, "a b") // GitHub has it now: not twice
	on.list = []string{"c"}
	run(s, q.Refresh())
	want(t, q, "c") // and it's GitHub's from here
}

func TestWriteRefused(t *testing.T) {
	on := &server{list: []string{"a"}}
	q, s := on.query(), &Store{}
	run(s, q.Use())
	no := s.Write(func() error { return errors.New("no") }, "done", q.Edit(add("b")))
	yes := s.Write(func() error { return nil }, nil, q.Edit(add("c")))
	want(t, q, "a b c")
	got := run(s, no)
	want(t, q, "a c") // only that one goes
	if slices.Contains(got, tea.Msg("done")) || !slices.ContainsFunc(got, func(m tea.Msg) bool { t, ok := m.(ui.ToastMsg); return ok && t.Err }) {
		t.Errorf("should say why, and nothing else: %v", got)
	}
	run(s, yes)
	want(t, q, "a c")
}

func TestFailedRefreshKeepsWhatThereIs(t *testing.T) {
	on := &server{list: []string{"a"}}
	q, s := on.query(), &Store{}
	run(s, q.Use())
	on.err = errors.New("offline")
	toasts := 0
	for range 3 {
		for _, m := range run(s, q.Refresh()) {
			if _, ok := m.(ui.ToastMsg); ok {
				toasts++
			}
		}
	}
	if want(t, q, "a"); toasts != 1 || q.Err == nil {
		t.Errorf("%d toasts, want it said once; err %v", toasts, q.Err)
	}
}

func TestEditsLeaveTheirInputAlone(t *testing.T) {
	c, _ := githubtest.New(t)
	s := New(c)
	th := &gh.Thread{ID: "T"}
	old := []gh.Inbox{{ID: "1", Body: "x", Thread: th}, {ID: "2", Mine: gh.Reactions{gh.ReactEyes}}}
	s.Inbox.base, s.Inbox.Data, s.Inbox.Has = old, old, true
	s.SetResolved("PR", "T", true, "")
	s.React("PR", "2", gh.ReactThumbsUp, true, "")
	for _, e := range s.body("PR", "1", func(string) string { return "y" }) {
		e.apply()
	}
	if d := s.Inbox.Data; !d[0].Thread.IsResolved || d[0].Body != "y" || !d[1].Mine.Has(gh.ReactThumbsUp) || !d[1].Mine.Has(gh.ReactEyes) {
		t.Errorf("not edited: %+v", d)
	}
	if th.IsResolved || old[0].Body != "x" || len(old[1].Mine) != 1 {
		t.Error("what was loaded was edited too: it couldn't be undone")
	}
}

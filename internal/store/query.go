package store

import (
	"slices"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// A Query is one thing from GitHub, loaded one at a time and as often as it
// needs to be. Data is what it is now: the last that was loaded, with the
// edits it doesn't have yet made to it. Treat it as read-only: everyone
// shares it.
type Query[T any] struct {
	Data T
	Has  bool  // it's been loaded, so Data is real
	Err  error // why the last load failed; Data is still the one before

	fetch func() (T, error)
	every time.Duration // 0 for what doesn't change

	base  T // as loaded, without the edits
	edits []*edit[T]
	busy  bool
	again bool         // out of date before it has even arrived
	n     atomic.Int64 // loads begun
}

type edit[T any] struct {
	change func(T) T
	sent   bool
	at     int64 // loads begun by when GitHub had it: later ones have it too
}

func query[T any](every time.Duration, fetch func() (T, error)) *Query[T] {
	return &Query[T]{fetch: fetch, every: every}
}

// Loading is whether it's on its way, or about to be.
func (q *Query[T]) Loading() bool { return q.busy || !q.Has && q.Err == nil }

// Use loads it, unless it's here or on its way already.
func (q *Query[T]) Use() tea.Cmd {
	if q.Has {
		return nil
	}
	return q.Refresh()
}

// Refresh loads it again, unless that's happening.
func (q *Query[T]) Refresh() tea.Cmd {
	if q.busy {
		return nil
	}
	q.busy = true
	n := q.n.Add(1)
	return func() tea.Msg {
		data, err := q.fetch()
		return doMsg{func() tea.Cmd { return q.loaded(n, data, err) }}
	}
}

// Invalidate loads it again because it has changed: if it's on its way, once
// more after that, as that may be from before. What nobody uses isn't loaded.
func (q *Query[T]) Invalidate() tea.Cmd {
	switch {
	case q.busy:
		q.again = true
		return nil
	case !q.Has && q.Err == nil:
		return nil
	}
	return q.Refresh()
}

func (q *Query[T]) loaded(n int64, data T, err error) tea.Cmd {
	q.busy = false
	cmds := []tea.Cmd{ui.Emit(ChangedMsg{Loaded: q})}
	if err != nil && q.Has && q.Err == nil { // there's still the old to show: say so, once
		cmds = append(cmds, ui.Fail(err))
	}
	if q.Err = err; err == nil {
		q.base, q.Has = data, true
		q.edits = slices.DeleteFunc(q.edits, func(e *edit[T]) bool { return e.sent && n > e.at })
		q.work()
	}
	switch {
	case q.again:
		q.again = false
		cmds = append(cmds, q.Refresh())
	case q.every > 0:
		cmds = append(cmds, tea.Tick(q.every, func(time.Time) tea.Msg {
			return doMsg{func() tea.Cmd {
				if q.n.Load() != n { // loaded since: that one has its own timer
					return nil
				}
				return q.Refresh()
			}}
		}))
	}
	return tea.Batch(cmds...)
}

// work makes the edits to what was loaded.
func (q *Query[T]) work() {
	q.Data = q.base
	for _, e := range q.edits {
		q.Data = e.change(q.Data)
	}
}

// Edit is change made to the data, for Write. It's made again to whatever is
// loaded until GitHub has it, so a load from just before can't bring the old
// back. change returns a new T, and leaves the one it's given alone.
func (q *Query[T]) Edit(change func(T) T) Edit {
	e := &edit[T]{change: change}
	return Edit{
		apply: func() { q.edits = append(q.edits, e); q.work() },
		undo: func() {
			q.edits = slices.DeleteFunc(q.edits, func(x *edit[T]) bool { return x == e })
			q.work()
		},
		sent: func() func() {
			at := q.n.Load() // right after the write, so any load from here on has it
			return func() { e.sent, e.at = true, at }
		},
	}
}

package store

import (
	"slices"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// What can be changed here and on GitHub together.

// React adds your reaction to a comment, or takes it away.
func (s *Store) React(id string, r gh.Reaction, on bool) (func() error, Edit) {
	return func() error { return s.GH.React(id, r, on) }, s.eachInbox(func(it *gh.Inbox) {
		if it.ID != id {
			return
		}
		it.Mine = slices.DeleteFunc(slices.Clone(it.Mine), func(x gh.Reaction) bool { return x == r })
		if on {
			it.Mine = append(it.Mine, r)
		}
	})
}

// SetResolved resolves or reopens a review thread.
func (s *Store) SetResolved(id string, on bool) (func() error, Edit) {
	return func() error { return s.GH.SetResolved(id, on) }, s.eachInbox(func(it *gh.Inbox) {
		if it.Thread != nil && it.Thread.ID == id {
			t := *it.Thread
			t.IsResolved = on
			it.Thread = &t
		}
	})
}

// SetBody is what a comment says from now on.
func (s *Store) SetBody(id, body string) Edit {
	return s.eachInbox(func(it *gh.Inbox) {
		if it.ID == id {
			it.Body = body
		}
	})
}

// eachInbox edits a copy of every comment.
func (s *Store) eachInbox(f func(*gh.Inbox)) Edit {
	return s.Inbox.Edit(func(all []gh.Inbox) []gh.Inbox {
		out := slices.Clone(all)
		for i := range out {
			f(&out[i])
		}
		return out
	})
}

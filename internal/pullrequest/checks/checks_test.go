package checks

import (
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/github/sim"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/session"
	"github.com/tristanmatthias/gh-review/internal/store"
)

// Anything changing in the store reaches the tab, and its checks may not
// have come yet.
func TestChangedBeforeChecksCome(t *testing.T) {
	st := store.New(sim.New().Client())
	m := New(session.New(st, gh.PullRequest{Number: 412}))
	if m.s.Checks != nil {
		t.Fatal("checks already here")
	}
	m.Update(store.ChangedMsg{})
	if len(m.rows) != 0 {
		t.Errorf("rows without checks: %d", len(m.rows))
	}
}

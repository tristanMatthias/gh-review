package e2e

import (
	"slices"
	"testing"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// GitHub won't take a stacked pull request's merge the usual way, and
// merges the open ones under it too: you see which before you confirm.
func TestMergeStacked(t *testing.T) {
	gh.MergePoll = time.Millisecond
	start := func() (*Session, *simPR, *simPR) {
		s := Start(t, t.TempDir())
		at := func(n int) *simPR {
			return s.World.PRs[slices.IndexFunc(s.World.PRs, func(p *simPR) bool { return p.Repo == "acme/api" && p.Number == n })]
		}
		low, high := at(418), at(419)
		s.World.Stack(low, high)
		return s, low, high
	}
	open := func(s *Session) {
		s.Press("O")
		s.Type("acme/api#419")
		s.Press("enter", "M")
	}

	s, low, high := start()
	low.State = "MERGED" // what it's stacked on is in already
	open(s)
	s.Contains("Merge #419 into main")
	s.Lacks("these merge too")
	s.Press("ctrl+s")
	s.Contains("merged #419")
	if high.State != "MERGED" {
		t.Error("it didn't merge")
	}

	s, low, high = start()
	open(s)
	s.Contains("Merge #419 and 1 below it into main", "these merge too", "#418", "auth: extract token store")
	s.Press("ctrl+s")
	s.Contains("merged #419 and 1 below it")
	if low.State != "MERGED" || high.State != "MERGED" {
		t.Error("they didn't both merge")
	}

	s, low, _ = start() // GitHub's reason, when it can't
	low.Mergeable = "CONFLICTING"
	open(s)
	s.Press("ctrl+s")
	s.Contains("couldn't merge: #418 has conflicts")

	s, low, high = start() // one comes back under it once you're looking
	low.State = "CLOSED"
	open(s)
	low.State = "OPEN"
	s.Press("ctrl+s")
	s.Contains("its stack has changed")
	if low.State != "OPEN" || high.State != "OPEN" {
		t.Error("merged what wasn't shown")
	}
}

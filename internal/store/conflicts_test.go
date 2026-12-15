package store

import (
	"slices"
	"testing"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// A pull request's conflicts are only worked out when GitHub says it has
// some, once for each pair of commits, and again when either branch moves.
func TestConflictsCached(t *testing.T) {
	s, w, clean := world(t)
	if settle(s, clean.UseConflicts()); w.Asked("Compare") != 0 || clean.Conflicts.Has {
		t.Fatal("looked for conflicts on a pull request that has none")
	}

	i := slices.IndexFunc(s.PRs.Data, func(p gh.PullRequest) bool { return p.Repo == "acme/infra" && p.Number == 88 })
	p := s.PR(s.PRs.Data[i])
	if settle(s, p.UseConflicts()); p.Conflicts.Has {
		t.Fatal("loaded before the pull request said it conflicts")
	}
	settle(s, p.Open())
	settle(s, p.UseConflicts())
	if !p.Conflicts.Has || len(p.Conflicts.Data.Files) != 3 || p.Conflicts.Data.Ours != "main" {
		t.Fatalf("%+v, %v", p.Conflicts.Data, p.Conflicts.Err)
	}
	settle(s, p.UseConflicts())
	settle(s, p.Refresh())
	if n := w.Asked("Compare"); n != 2 {
		t.Errorf("compared %d times for one pair of commits, want 2", n)
	}

	moved := p.Now() // main moved on, and a list hears of it first
	moved.BaseSHA, moved.UpdatedAt = "elsewhere", moved.UpdatedAt.Add(time.Hour)
	s.PR(moved)
	settle(s, p.UseConflicts())
	if n := w.Asked("Compare"); n != 3 || p.Conflicts.Err == nil {
		t.Fatalf("compared %d times, %v: the simulator doesn't know that commit", n, p.Conflicts.Err)
	}
	settle(s, p.UseConflicts())
	if n := w.Asked("Compare"); n != 3 {
		t.Error("tried again when nothing had changed")
	}
	settle(s, p.Refresh()) // GitHub has it on the real commits again
	if !p.Conflicts.Has || p.Conflicts.Err != nil || w.Asked("Compare") != 5 {
		t.Errorf("not loaded again once it moved back: %d compares, %v", w.Asked("Compare"), p.Conflicts.Err)
	}
}

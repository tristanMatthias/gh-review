package activity

import (
	"testing"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func at(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }

func byKey(t *testing.T, acts []gh.Activity) map[string]entry {
	t.Helper()
	out := map[string]entry{}
	for _, e := range classify(newContext("me", acts), acts, at(0)) {
		out[e.ID] = e
	}
	return out
}

func TestReasonsAndNeeds(t *testing.T) {
	mine := gh.PullRequest{ID: "PR1", Author: "me"}
	theirs := gh.PullRequest{ID: "PR2", Author: "bob"}
	thread := &gh.Thread{ID: "T1", Comments: []gh.Comment{{ID: "c1", Author: "me"}, {ID: "c2", Author: "bob"}}}
	resolved := &gh.Thread{ID: "T2", IsResolved: true, Comments: []gh.Comment{{ID: "r1", Author: "me"}, {ID: "r2", Author: "bob"}}}
	acts := []gh.Activity{
		{ID: "mention", PR: theirs, Author: "bob", Body: "cc @me please", At: at(1)},
		{ID: "not-mention", PR: theirs, Author: "bob", Body: "email bob@me.com", At: at(1)},
		{ID: "c1", PR: theirs, Kind: gh.ActThread, Author: "me", Thread: thread, Index: 0, At: at(1)},
		{ID: "c2", PR: theirs, Kind: gh.ActThread, Author: "bob", Thread: thread, Index: 1, At: at(2)},
		{ID: "r2", PR: theirs, Kind: gh.ActThread, Author: "bob", Thread: resolved, Index: 1, At: at(2)},
		{ID: "changes", PR: mine, Kind: gh.ActReview, Review: gh.ReviewChangesRequested, Author: "bob", At: at(3)},
		{ID: "approved", PR: mine, Kind: gh.ActReview, Review: gh.ReviewApproved, Author: "bob", At: at(3)},
		{ID: "bot", PR: mine, Author: "ci[bot]", IsBot: true, At: at(6)},
		{ID: "answered", PR: mine, Author: "bob", At: at(4)},
		{ID: "my-answer", PR: mine, Author: "me", At: at(5)},
	}
	got := byKey(t, acts)
	for id, want := range map[string]struct {
		why   string
		needs bool
	}{
		"mention":     {"mention", true},
		"not-mention": {"other", false},
		"c1":          {"mine", false},
		"c2":          {"reply", true},
		"r2":          {"reply", false},   // resolved
		"changes":     {"changes", false}, // I commented on the PR afterwards
		"approved":    {"approved", false},
		"answered":    {"yourpr", false},
		"my-answer":   {"mine", false},
		"bot":         {"yourpr", false},
	} {
		if e := got[id]; e.why.Key != want.why || e.needs != want.needs {
			t.Errorf("%s: got (%s, needs=%v), want (%s, needs=%v)", id, e.why.Key, e.needs, want.why, want.needs)
		}
	}
	if !got["answered"].yours || got["my-answer"].yours {
		t.Error("yours should be others' activity on my PRs")
	}
	if !got["c2"].unread {
		t.Error("activity after the seen mark should be unread")
	}
}

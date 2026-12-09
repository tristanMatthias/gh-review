package activity

import (
	"testing"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func at(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }

func TestReasons(t *testing.T) {
	mine := gh.PullRequest{ID: "PR1", Author: "me"}
	theirs := gh.PullRequest{ID: "PR2", Author: "bob"}
	thread := &gh.Thread{ID: "T1", Comments: []gh.Comment{{ID: "c1", Author: "me"}, {ID: "c2", Author: "bob"}}}
	acts := []gh.Activity{
		{ID: "mention", PR: theirs, Author: "bob", Body: "cc @me please", At: at(1)},
		{ID: "not-mention", PR: theirs, Author: "bob", Body: "email bob@me.com", At: at(1)},
		{ID: "reply", PR: theirs, Author: "bob", Thread: thread, Index: 1, At: at(2)},
		{ID: "changes", PR: mine, Author: "bob", Kind: gh.ActReview, Review: gh.ReviewChangesRequested, At: at(3)},
		{ID: "yours", PR: mine, Author: "bob", At: at(4)},
		{ID: "own", PR: mine, Author: "me", At: at(5)},
	}
	c := newContext("me", acts)
	want := map[string]string{"mention": "mention", "not-mention": "other", "reply": "reply", "changes": "changes", "yours": "yourpr", "own": "mine"}
	for _, a := range acts {
		if got := why(c, a).Key; got != want[a.ID] {
			t.Errorf("%s: reason %s, want %s", a.ID, got, want[a.ID])
		}
	}
}

func TestStatus(t *testing.T) {
	resolved := &gh.Thread{IsResolved: true}
	for _, c := range []struct {
		name string
		a    gh.Activity
		want status
	}{
		{"new", gh.Activity{Author: "bob"}, todo},
		{"👀", gh.Activity{Author: "bob", Mine: gh.Reactions{gh.ReactEyes}}, viewed},
		{"👍", gh.Activity{Author: "bob", Mine: gh.Reactions{gh.ReactEyes, gh.ReactThumbsUp}}, done},
		{"resolved thread", gh.Activity{Author: "bob", Thread: resolved}, done},
		{"your own", gh.Activity{Author: "me"}, done},
	} {
		if got := statusOf(c.a, "me"); got != c.want {
			t.Errorf("%s: status %d, want %d", c.name, got, c.want)
		}
	}
}

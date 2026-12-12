package store

import (
	"slices"
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

const home = "tristanMatthias/gh-review"

// What you file is followed from then on, by this run and the next.
func TestFiledIsFollowed(t *testing.T) {
	t.Setenv("GH_REVIEW_STATE_DIR", t.TempDir())
	s, w, _ := world(t)
	s.Filed.every = 0
	settle(s, s.Filed.Use()) // Updates uses it
	is, then, err := s.FileIssue(home, gh.NewIssue{Title: "💡 Snooze a card"})()
	if err != nil {
		t.Fatal(err)
	}
	settle(s, then)
	if !s.Filed.Has || len(s.Filed.Data) != 1 || s.Filed.Data[0].Number != is.Number {
		t.Fatalf("filed: %+v (%v)", s.Filed.Data, s.Filed.Err)
	}

	w.Happen(home, is.Number, "tristanMatthias", "IssueComment", "Good idea!")
	next := New(w.Client()) // the next run
	next.Filed.every = 0
	settle(next, next.Filed.Use())
	if len(next.Filed.Data) != 1 || len(next.Filed.Data[0].Events) != 1 || next.Filed.Data[0].Events[0].Body != "Good idea!" {
		t.Fatalf("next run: %+v", next.Filed.Data)
	}
}

// A search for issues like a title is one search for its words however
// they're put; and a 👍 shows on it at once, or goes back if GitHub says no.
func TestSimilarAndUpvote(t *testing.T) {
	for _, refused := range []bool{false, true} {
		s, w, _ := world(t)
		q := s.Similar(home, "The diff JUMPS")
		if s.Similar(home, "diff jumps!") != q {
			t.Fatal("the same words searched twice")
		}
		settle(s, q.Use())
		if !q.Has || len(q.Data) == 0 || q.Data[0].Number != 31 {
			t.Fatalf("found %+v (%v)", q.Data, q.Err)
		}
		up := q.Data[0].ThumbsUp
		if refused {
			w.Refuse = "no"
		}
		cmd := s.Upvote(q.Data[0], true, "👍")
		if got := q.Data[0]; got.ThumbsUp != up+1 || !got.Mine.Has(gh.ReactThumbsUp) {
			t.Fatalf("not at once: %+v", got)
		}
		toasts := settle(s, cmd)
		settle(s, q.Refresh())
		ups := slices.Contains(w.IssueNumbered(home, 31).Reactions["THUMBS_UP"], "alex")
		if got := q.Data[0]; refused == (got.ThumbsUp != up) || ups == refused {
			t.Errorf("refused=%v: %+v, on GitHub %v, toasts %q", refused, got, ups, toasts)
		}
	}
}

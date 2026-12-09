package github_test

import (
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/github/githubtest"
)

func TestActivity(t *testing.T) {
	c, _ := githubtest.New(t)
	acts, err := c.Activity()
	if err != nil {
		t.Fatal(err)
	}
	// PR1 is in two searches but its activity appears once:
	// 2 comments + 1 review (pending and empty COMMENTED are dropped) + 2 thread comments.
	if len(acts) != 5 {
		for _, a := range acts {
			t.Log(a.Kind, a.ID)
		}
		t.Fatalf("got %d activities, want 5", len(acts))
	}
	for i := 1; i < len(acts); i++ {
		if acts[i].At.After(acts[i-1].At) {
			t.Fatalf("not newest first at %d", i)
		}
	}
	kinds := map[gh.ActivityKind]int{}
	for _, a := range acts {
		kinds[a.Kind]++
		if a.PR.ID != "PR1" {
			t.Errorf("activity %s has PR %q", a.ID, a.PR.ID)
		}
	}
	if kinds[gh.ActComment] != 2 || kinds[gh.ActReview] != 1 || kinds[gh.ActThread] != 2 {
		t.Errorf("kinds = %v", kinds)
	}
	for _, a := range acts {
		switch a.ID {
		case "R1":
			if a.Review != gh.ReviewChangesRequested || a.URL != "https://github.com/o/r/pull/1" {
				t.Errorf("review activity = %+v", a)
			}
		case "TC2":
			if a.Thread == nil || a.Thread.ID != "T1" || a.Index != 1 {
				t.Errorf("thread activity = %+v", a)
			}
		case "C2":
			if !a.IsBot {
				t.Error("bot comment not flagged")
			}
		}
	}
}

func TestActivityAllFail(t *testing.T) {
	c, f := githubtest.New(t)
	for _, r := range []string{"author", "review-requested", "involves"} {
		f.Fail[r] = 500
	}
	if _, err := c.Activity(); err == nil {
		t.Fatal("want an error when every search fails")
	}
}

package store

import (
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/github/sim"
)

// A pull request's stack is asked for once, and the others in it have it
// from then: moving through a stack costs nothing more.
func TestStackShared(t *testing.T) {
	w := sim.New()
	s := New(w.Client())
	at := func(n int) gh.PullRequest {
		pr, err := s.GH.Find(gh.Ref{Repo: "acme/api", Number: n})
		if err != nil {
			t.Fatal(err)
		}
		return pr
	}
	rotate, revoke, store := at(419), at(420), at(418)

	run(s, s.PR(rotate).Stack.Use())
	st := s.PR(rotate).Stack.Data
	if !st.In() || len(st.Members) != 4 || !st.Native || st.Index(rotate.ID) != 2 {
		t.Fatalf("stack %+v", st)
	}
	for _, p := range []gh.PullRequest{revoke, store} {
		q := s.PR(p).Stack
		if !q.Has || q.Use() != nil || q.Data.Index(p.ID) < 0 {
			t.Errorf("#%d hasn't got the stack", p.Number)
		}
	}
	if n := w.Asked("Family"); n != 1 {
		t.Errorf("asked %d times", n)
	}

	run(s, s.PR(store).Refresh()) // R asks again
	if n := w.Asked("Family"); n != 2 {
		t.Errorf("refresh: asked %d times", n)
	}

	solo := at(412)
	run(s, s.PR(solo).Stack.Use())
	if q := s.PR(solo).Stack; !q.Has || q.Data.In() {
		t.Errorf("#412 is in a stack: %+v", q.Data)
	}
}

package reviews

import (
	"testing"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

func pr(n int, head, base string, age time.Duration) gh.PullRequest {
	return gh.PullRequest{ID: head, Number: n, Repo: "o/r", HeadRef: head, BaseRef: base, UpdatedAt: time.Now().Add(-age)}
}

func TestGroup(t *testing.T) {
	prs := []gh.PullRequest{
		pr(3, "me/pro-3-checkout-8-tax", "me/pro-2-checkout-7-cart", time.Minute),
		pr(9, "solo", "main", 2*time.Minute),
		pr(1, "me/pro-1-checkout-6-auth", "main", time.Hour),
		pr(2, "me/pro-2-checkout-7-cart", "me/pro-1-checkout-6-auth", time.Hour),
	}
	rows := group(prs, map[string]bool{})
	var got []string
	for _, e := range rows {
		switch {
		case e.header():
			got = append(got, "stack:"+e.stack.Name)
		case e.nested():
			got = append(got, "  "+e.pr.HeadRef[:8])
		default:
			got = append(got, e.pr.HeadRef)
		}
	}
	want := []string{"stack:checkout", "  me/pro-1", "  me/pro-2", "  me/pro-3", "solo"}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	if !rows[3].last || rows[1].last {
		t.Fatal("last flag wrong")
	}

	folded := group(prs, map[string]bool{rows[0].stack.Key: true})
	if len(folded) != 2 || !folded[0].header() {
		t.Fatalf("fold: %d rows", len(folded))
	}
}

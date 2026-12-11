package e2e

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/github/sim"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

func TestReviewers(t *testing.T) {
	s := Start(t, t.TempDir())
	open := func(pr string) { s.Press("O"); s.Type(pr); s.Press("enter") }
	open("acme/api#412")
	s.Contains("✗ @mira   ◌ @priya   ◌ @devon   ◌ platform")
	s.Press("2")
	s.Contains("✗ @mira") // on every tab
	open("acme/web#233")
	s.Contains("↻ @sam   ◌ @mira") // pushed to since
	open("acme/infra#85")
	s.Lacks("◌ @")
}

// The latest verdict counts, over later comments, and being asked again
// over both; the author's own replies don't.
func TestReviewersLatest(t *testing.T) {
	w := sim.New()
	p := w.PRs[0]
	ann, bob, cat := sim.User{Login: "ann"}, sim.User{Login: "bob"}, sim.User{Login: "cat"}
	p.Asked, p.AskedTeams = []sim.User{cat}, nil
	p.Reviews = []sim.Review{
		{Author: ann, State: "CHANGES_REQUESTED"}, {Author: ann, State: "APPROVED"}, {Author: ann, State: "COMMENTED"},
		{Author: bob, State: "COMMENTED"}, {Author: cat, State: "CHANGES_REQUESTED"}, {Author: p.Author, State: "COMMENTED"},
	}
	rs, err := w.Client().Reviewers(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ansi.Strip(ui.Reviewers(rs, 80).Render(40, nil)), "✓ @ann   💬 @bob   ◌ @cat"; got[:len(want)] != want {
		t.Errorf("%q", got)
	}
}

func TestReviewersThatDontFit(t *testing.T) {
	rs := []gh.Reviewer{{Name: "ann"}, {Name: "bob"}, {Name: "cat"}, {Name: "dan"}}
	for w, want := range map[int]string{33: "◌ @ann   ◌ @bob   ◌ @cat   ◌ @dan", 32: "◌ @ann   ◌ @bob   ◌ @cat   +1", 20: "◌ @ann   ◌ @bob   +2"} {
		l := ui.Reviewers(rs, w)
		if got := ansi.Strip(l.Render(l.Width(), nil)); got != want || l.Width() > w {
			t.Errorf("in %d: %q", w, got)
		}
	}
}

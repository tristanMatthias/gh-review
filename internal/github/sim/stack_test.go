package sim

import (
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// numbers is the pull requests' numbers, in order.
func numbers(prs []gh.PullRequest) (out []int) {
	for _, p := range prs {
		out = append(out, p.Number)
	}
	return
}

// Family has the whole of GitHub's stack, merged ones too, and the
// repository's open pull requests in one question; a server without stacks
// is asked only for those.
func TestFamily(t *testing.T) {
	w := New()
	rotate := w.prByNumber("acme/api", 419)
	f, err := w.Client().Family(rotate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := numbers(f.Native.Members); len(got) != 4 || got[0] != 416 || got[3] != 420 {
		t.Fatalf("members %v", got)
	}
	if f.Native.Base != "main" || f.Native.Members[0].State != gh.StateMerged || f.Native.Members[2].Checks != gh.ChecksFailure {
		t.Fatalf("stack %+v", f.Native)
	}
	if got := numbers(f.Native.Below); len(got) != 1 || got[0] != 418 { // only the open ones merge with it
		t.Fatalf("below %v", got)
	}
	for _, p := range f.Open {
		if p.Repo != "acme/api" || p.State != gh.StateOpen {
			t.Fatalf("open: %+v", p)
		}
	}
	if len(f.Open) < 4 || w.Asked("Family") != 1 || w.Asked("Chain") != 0 {
		t.Fatalf("%d open, asked %d + %d", len(f.Open), w.Asked("Family"), w.Asked("Chain"))
	}

	w.NoStacks = true
	f, err = w.Client().Family(rotate.ID)
	if err != nil || f.Native.Base != "" || len(f.Open) < 4 || w.Asked("Chain") != 1 {
		t.Fatalf("without stacks: %v %+v", err, f.Native)
	}
}

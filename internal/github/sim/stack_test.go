package sim

import (
	"strings"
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

// A chain of branches is made a GitHub stack, from the bottom; if the bottom
// of it is one already, the rest go on top. GitHub says no to what isn't a
// chain, and a server without stacks has no way to.
func TestMakeStack(t *testing.T) {
	w := New()
	w.Stacks = nil
	c := w.Client()
	rotate := w.prByNumber("acme/api", 419)
	if err := c.MakeStack("acme/api", []int{418, 419}); err != nil {
		t.Fatal(err)
	}
	f, _ := c.Family(rotate.ID)
	if got := numbers(f.Native.Members); len(got) != 2 || got[1] != 419 || !f.Stacks {
		t.Fatalf("made %v", got)
	}
	if err := c.MakeStack("acme/api", []int{418, 419, 420}); err != nil { // grows it
		t.Fatal(err)
	}
	f, _ = c.Family(rotate.ID)
	if got := numbers(f.Native.Members); len(got) != 3 || got[2] != 420 || len(w.Stacks) != 1 {
		t.Fatalf("grown %v, %d stacks", got, len(w.Stacks))
	}
	if err := c.MakeStack("acme/api", []int{418, 419, 420}); err != nil || w.Asked("Stacks POST") != 2 { // nothing to do
		t.Fatalf("again: %v, posted %d times", err, w.Asked("Stacks POST"))
	}

	w.Stacks = nil
	err := c.MakeStack("acme/api", []int{418, 420})
	if err == nil || !strings.Contains(err.Error(), "#420 isn't based on #418's branch") || len(w.Stacks) != 0 {
		t.Fatalf("not a chain: %v", err)
	}
	w.NoStacks = true
	if err := c.MakeStack("acme/api", []int{418, 419}); err == nil {
		t.Fatal("made a stack where there are none")
	}
	f, _ = c.Family(rotate.ID)
	if f.Stacks {
		t.Fatal("stacks where there are none")
	}
}

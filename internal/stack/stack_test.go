package stack

import (
	"slices"
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

func pr(n int, head, base string, state gh.PRState) gh.PullRequest {
	return gh.PullRequest{ID: head, Number: n, Repo: "o/r", HeadRef: head, BaseRef: base, State: state}
}

func numbers(s Stack) (out []int) {
	for _, p := range s.Members {
		out = append(out, p.Number)
	}
	return
}

var (
	auth   = pr(1, "me/pro-1-checkout-6-auth", "main", gh.StateOpen)
	cart   = pr(2, "me/pro-2-checkout-7-cart", "me/pro-1-checkout-6-auth", gh.StateOpen)
	tax    = pr(3, "me/pro-3-checkout-8-tax", "me/pro-2-checkout-7-cart", gh.StateOpen)
	solo   = pr(9, "solo", "main", gh.StateOpen)
	merged = pr(5, "old", "main", gh.StateMerged)
	after  = pr(6, "after-old", "old", gh.StateOpen) // on a branch that was merged
)

func TestOf(t *testing.T) {
	open := []gh.PullRequest{tax, solo, auth, cart, after}
	for _, c := range []struct {
		name string
		pr   gh.PullRequest
		f    gh.Family
		want []int
	}{
		{"the middle: below and above", cart, gh.Family{Open: open}, []int{1, 2, 3}},
		{"the bottom", auth, gh.Family{Open: open}, []int{1, 2, 3}},
		{"the top", tax, gh.Family{Open: open}, []int{1, 2, 3}},
		{"in none", solo, gh.Family{Open: open}, nil},
		{"on a merged branch: only open ones chain", after, gh.Family{Open: open}, nil},
		{"not among the open ones it was given", cart, gh.Family{Open: []gh.PullRequest{tax, auth}}, []int{1, 2, 3}},
		{"merged itself, with an open one on it", merged, gh.Family{Open: open}, []int{5, 6}},
		{"GitHub's, merged and closed ones too", cart, gh.Family{Open: open, Native: gh.Stack{Base: "main", Members: []gh.PullRequest{merged, auth, cart, pr(4, "gone", "x", gh.StateClosed)}}}, []int{5, 1, 2, 4}},
	} {
		got := Of(c.pr, c.f)
		if !slices.Equal(numbers(got), c.want) {
			t.Errorf("%s: %v, want %v", c.name, numbers(got), c.want)
		}
		if got.In() != (c.want != nil) {
			t.Errorf("%s: In() = %v", c.name, got.In())
		}
	}

	s := Of(cart, gh.Family{Open: open})
	if s.Name != "checkout" || s.Base != "main" || s.Native || s.Index(cart.ID) != 1 {
		t.Errorf("chain: %+v", s)
	}
	if up, ok := s.Step(cart.ID, 1); !ok || up.Number != 3 {
		t.Errorf("above: %v %v", up.Number, ok)
	}
	if down, ok := s.Step(cart.ID, -1); !ok || down.Number != 1 {
		t.Errorf("below: %v %v", down.Number, ok)
	}
	if _, ok := s.Step(tax.ID, 1); ok {
		t.Error("something above the top")
	}

	fresh := cart
	fresh.Title = "newer"
	n := Of(fresh, gh.Family{Native: gh.Stack{Base: "main", Members: []gh.PullRequest{merged, auth, cart}}})
	if !n.Native || n.Members[2].Title != "newer" || n.Name != "checkout" { // named for the ones still to merge
		t.Errorf("native: %+v", n)
	}
}

func TestChains(t *testing.T) {
	prs := []gh.PullRequest{tax, solo, auth, cart}
	gs := Chains(prs)
	if len(gs) != 2 || gs[0].Stack != nil || gs[0].PR != 1 || !slices.Equal(numbers(*gs[1].Stack), []int{1, 2, 3}) {
		t.Fatalf("groups %+v", gs)
	}

	fork := pr(7, "main", "main", gh.StateOpen) // someone's main, from their fork
	fork.Repo, fork.Fork = "o/r", true
	for _, g := range Chains([]gh.PullRequest{fork, solo}) {
		if g.Stack != nil {
			t.Fatalf("a fork's main stacked %v", numbers(*g.Stack))
		}
	}
}

func TestName(t *testing.T) {
	for _, c := range []struct {
		heads []string
		want  string
	}{
		{[]string{"me/abc-1183-checkout-6-auth", "me/abc-1176-checkout-8-tax"}, "checkout"},
		{[]string{"sam/abc-1057-checkout-6-command", "sam/abc-1057-checkout-5-start"}, "ABC-1057 checkout"},
		{[]string{"a/x", "a/y"}, "a/x"},
	} {
		var ms []gh.PullRequest
		for _, h := range c.heads {
			ms = append(ms, gh.PullRequest{HeadRef: h})
		}
		if got := Name(ms); got != c.want {
			t.Errorf("Name(%v) = %q, want %q", c.heads, got, c.want)
		}
	}
}

func TestWorstChecks(t *testing.T) {
	ps := []gh.PullRequest{{Checks: gh.ChecksSuccess}, {Checks: gh.ChecksPending}, {Checks: gh.ChecksFailure}}
	if got := WorstChecks(ps); got != gh.ChecksFailure {
		t.Errorf("worst %s", got)
	}
	if got := WorstChecks(nil); got != gh.ChecksNone {
		t.Errorf("none %s", got)
	}
}

// A mark is from the chain among the list's pull requests, until the whole
// stack is known.
func TestMarks(t *testing.T) {
	none := func(gh.PullRequest) (Stack, bool) { return Stack{}, false }
	m := Marks([]gh.PullRequest{tax, solo, auth, cart}, none)
	if got := m[cart.ID].Text(); got != "  ⧉ 2/3" {
		t.Errorf("chain: %q", got)
	}
	if m[solo.ID] != nil {
		t.Error("marked one in no stack")
	}
	whole := Of(cart, gh.Family{Native: gh.Stack{Base: "main", Members: []gh.PullRequest{merged, auth, cart, tax}}})
	known := func(gh.PullRequest) (Stack, bool) { return whole, true }
	if got := Marks([]gh.PullRequest{tax, auth, cart}, known)[cart.ID].Text(); got != "  ⧉ 3/4" {
		t.Errorf("known: %q", got)
	}
}

// A chain is offered as a GitHub stack only where GitHub has stacks, while
// every one of it is open, and not once it's GitHub's own.
func TestUnofficial(t *testing.T) {
	open := []gh.PullRequest{auth, cart, tax}
	s := Of(cart, gh.Family{Open: open, Stacks: true})
	if !s.Unofficial() || !slices.Equal(s.Numbers(), []int{1, 2, 3}) {
		t.Fatalf("a chain where there are stacks: %v %v", s.Unofficial(), s.Numbers())
	}
	if Of(cart, gh.Family{Open: open}).Unofficial() {
		t.Error("offered where there are no stacks")
	}
	if !Of(cart, gh.Family{Open: open}).Chain() {
		t.Error("not a chain where there are no stacks")
	}
	if Of(merged, gh.Family{Open: []gh.PullRequest{after}, Stacks: true}).Unofficial() {
		t.Error("offered with a merged one in it")
	}
	native := gh.Family{Native: gh.Stack{Base: "main", Members: open}, Open: open, Stacks: true}
	if Of(cart, native).Unofficial() || Of(cart, native).Chain() {
		t.Error("offered GitHub's own stack")
	}
	mine := s
	mine.Members = []gh.PullRequest{{Author: "alex"}, {Author: "alex"}}
	if !mine.By("alex") || mine.By("priya") || mine.By("") {
		t.Error("By")
	}
	mine.Members[1].Author = "priya"
	if mine.By("alex") {
		t.Error("By someone else's")
	}
}

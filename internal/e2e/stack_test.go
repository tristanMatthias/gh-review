package e2e

import (
	"slices"
	"strings"
	"testing"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// GitHub won't take a stacked pull request's merge the usual way, and
// merges the open ones under it too: you see which before you confirm.
func TestMergeStacked(t *testing.T) {
	gh.MergePoll = time.Millisecond
	start := func() (*Session, *simPR, *simPR) {
		s := Start(t, t.TempDir())
		at := func(n int) *simPR {
			return s.World.PRs[slices.IndexFunc(s.World.PRs, func(p *simPR) bool { return p.Repo == "acme/api" && p.Number == n })]
		}
		low, high := at(418), at(419)
		s.World.Stack(low, high)
		return s, low, high
	}
	open := func(s *Session) {
		s.Press("O")
		s.Type("acme/api#419")
		s.Press("enter", "M")
	}

	s, low, high := start()
	low.State = "MERGED" // what it's stacked on is in already
	open(s)
	s.Contains("Merge #419 into main")
	s.Lacks("these merge too")
	s.Press("ctrl+s")
	s.Contains("merged #419")
	if high.State != "MERGED" {
		t.Error("it didn't merge")
	}

	s, low, high = start()
	open(s)
	s.Contains("Merge #419 and 1 below it into main", "these merge too", "#418", "auth: extract token store")
	s.Press("ctrl+s")
	s.Contains("merged #419 and 1 below it")
	if low.State != "MERGED" || high.State != "MERGED" {
		t.Error("they didn't both merge")
	}

	s, low, _ = start() // GitHub's reason, when it can't
	low.Mergeable = "CONFLICTING"
	open(s)
	s.Press("ctrl+s")
	s.Contains("That didn't work", "#418 has conflicts", "copy the error")
	low.Mergeable = "MERGEABLE"
	s.Press("enter", "ctrl+s") // it's still there to try again
	s.Contains("✓ merged #419 and 1 below it")
	s.Press("space")
	s.Lacks("✓ merged #419 and 1 below it\n", "commit message")

	s, low, high = start() // one comes back under it once you're looking
	low.State = "CLOSED"
	open(s)
	low.State = "OPEN"
	s.Press("ctrl+s")
	s.Contains("its stack has changed")
	s.Press("esc")
	s.Lacks("That didn't work")
	if low.State != "OPEN" || high.State != "OPEN" {
		t.Error("merged what wasn't shown")
	}

	s, low, high = start() // all of a refusal, wherever GitHub puts it
	low.State, high.Draft = "MERGED", false
	open(s)
	high.State = "CLOSED"
	s.Press("ctrl+s")
	s.Contains("GitHub said no (400", "#419 isn't open")
}

// a opens the stack a pull request is in, from the list or the pull
// request: top to bottom, the merged one faded at the bottom, over main.
// j/k move, a number opens the one at that place, enter the one selected,
// in place of the one on screen, so esc goes back to the list.
func TestStackModal(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "j", "j") // Mine: #412, the stack's row, #418
	s.Press("a")
	if s.App.Overlay() != "stack" {
		t.Fatalf("overlay %q", s.App.Overlay())
	}
	s.Contains("Stack · auth/token-store", "GitHub stack · #418 is 2 of 4", "└ main", "auth: add a refresh token table", "✗ failing", "1-4 jump")
	v := s.View()
	v = v[strings.Index(v, "Stack ·"):] // the modal, not the list behind it
	order := []string{"auth: revoke sessions", "auth: rotate refresh", "auth: extract token", "auth: add a refresh", "└ main"}
	for i := 1; i < len(order); i++ {
		if strings.Index(v, order[i-1]) > strings.Index(v, order[i]) {
			t.Fatalf("%q isn't above %q:\n%s", order[i-1], order[i], v)
		}
	}
	s.Press("esc")
	if s.App.Overlay() != "" || s.App.Depth() != 1 {
		t.Fatal("esc didn't close it")
	}

	s.Press("a", "k", "enter") // up one: #419
	s.Contains("auth: rotate refresh tokens on use", "3 of 4 in stack auth/token-store")
	if s.App.Depth() != 2 {
		t.Fatalf("depth %d", s.App.Depth())
	}
	s.Press("a", "4") // straight to the top, in its place
	s.Contains("auth: revoke sessions on password change", "4 of 4 in stack")
	s.Press("a", "1") // the merged one
	s.Contains("auth: add a refresh token table", "1 of 4 in stack", "merged")
	if s.App.Depth() != 2 {
		t.Fatalf("screens piled up: depth %d", s.App.Depth())
	}
	s.Press("esc")
	if s.App.Depth() != 1 || s.App.Overlay() != "" {
		t.Fatal("esc didn't go back to the list")
	}
	s.Contains("Mine", "REPO")
}

// ctrl+j and ctrl+k open the one below and above, on the same tab; one in
// no stack says so in the modal, and has neither.
func TestStackSteps(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("O")
	s.Type("acme/api#419")
	s.Press("enter", "2") // its files
	s.Contains("3 of 4 in stack auth/token-store", "internal/auth/refresh.go")
	s.Press("ctrl+j")
	s.Contains("2 of 4 in stack", "auth: extract token store", "internal/auth/store.go")
	s.Press("ctrl+k", "ctrl+k")
	s.Contains("4 of 4 in stack", "internal/auth/password.go")
	s.Press("ctrl+k") // nothing above the top
	s.Contains("4 of 4 in stack", "it's the top of its stack")
	if s.App.Depth() != 2 {
		t.Fatalf("depth %d", s.App.Depth())
	}
	if n := s.World.Asked("Family"); n != 1 {
		t.Errorf("the stack was asked for %d times", n)
	}

	s.Press("esc", "O")
	s.Type("acme/web#233")
	s.Press("enter")
	s.Lacks("in stack")
	s.Press("a")
	s.Contains("#233 isn't in a stack")
}

// Where GitHub has no stacks, a chain of branches is one.
func TestStackChain(t *testing.T) {
	s := Start(t, t.TempDir())
	s.World.NoStacks = true
	s.Press("O")
	s.Type("acme/api#419")
	s.Press("enter")
	s.Contains("2 of 3 in stack auth/token-store")
	s.Press("a")
	s.Contains("branches · #419 is 2 of 3")
	s.Lacks("auth: add a refresh token table")
}

// Opening a pull request in a chain of branches GitHub hasn't made a stack
// offers to make it one: ctrl+s does, and then it is, for everyone.
func TestStackOffer(t *testing.T) {
	start := func(dir string) *Session {
		s := Start(t, dir)
		s.World.Stacks = nil // alex's auth chain, as GitHub has it: three pull requests
		return s
	}
	open := func(s *Session, pr string) {
		s.Press("O")
		s.Type(pr)
		s.Press("enter")
	}

	s := start(t.TempDir())
	open(s, "acme/api#419")
	if s.App.Overlay() != "stack-offer" {
		t.Fatalf("overlay %q", s.App.Overlay())
	}
	s.Contains("Make it a GitHub stack?", "#418, #419 and #420 are a chain of branches", "auth: revoke sessions", "└ main", "^s make it a stack")
	s.Press("ctrl+s")
	s.Contains("✓ #418, #419 and #420 are a GitHub stack", "2 of 3 in stack")
	if s.App.Overlay() != "" || len(s.World.Stacks) != 1 || len(s.World.Stacks[0]) != 3 {
		t.Fatalf("overlay %q, stacks %v", s.App.Overlay(), s.World.Stacks)
	}
	s.Press("a")
	s.Contains("GitHub stack · #419 is 2 of 3")
	s.Lacks("make it a GitHub stack")

	// esc: not now, nor again this run
	s = start(t.TempDir())
	open(s, "acme/api#419")
	s.Press("esc")
	if s.App.Overlay() != "" || s.App.Depth() != 2 {
		t.Fatalf("esc: overlay %q, depth %d", s.App.Overlay(), s.App.Depth())
	}
	s.Press("ctrl+j") // #418, in the same chain
	s.Contains("1 of 3 in stack")
	if s.App.Overlay() != "" {
		t.Fatal("asked again")
	}
	s.Press("a", "ctrl+s") // unless you ask
	if s.App.Overlay() != "stack-offer" {
		t.Fatalf("from the stack: overlay %q", s.App.Overlay())
	}

	// n: never, for these
	dir := t.TempDir()
	s = start(dir)
	open(s, "acme/api#419")
	s.Press("n")
	s.Contains("you won't be asked about these again")
	s = start(dir)
	open(s, "acme/api#420")
	s.Contains("3 of 3 in stack")
	if s.App.Overlay() != "" {
		t.Fatal("asked after never")
	}

	// GitHub says no: why, and try again
	s = start(t.TempDir())
	s.World.Refuse = "Resource not accessible by integration"
	open(s, "acme/api#419")
	s.Press("ctrl+s")
	s.Contains("Resource not accessible by integration", "^s try again")
	s.World.Refuse = ""
	s.Press("ctrl+s")
	s.Contains("are a GitHub stack")

	// not all yours: it's not for you to ask
	s = start(t.TempDir())
	for _, p := range s.World.PRs {
		if p.Repo == "acme/api" && p.Number == 420 {
			p.Author.Login = "priya"
		}
	}
	open(s, "acme/api#419")
	s.Contains("2 of 3 in stack")
	if s.App.Overlay() != "" {
		t.Fatal("asked about someone else's")
	}
}

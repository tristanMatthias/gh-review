// Package stack is stacked pull requests: chains where each one is based on
// the one before's branch, and GitHub's own stacks. The Reviews list groups
// them (Chains); a pull request's whole stack, merged and closed ones too,
// is Of it, and the stack modal shows it.
package stack

import (
	"slices"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// Stack is pull requests where each targets the previous one's head branch.
// Members are ordered bottom (closest to the trunk) to top: merge order.
type Stack struct {
	Key     string // the same for every member's
	Name    string
	Repo    string
	Base    string // the branch the bottom one targets: the trunk
	Members []gh.PullRequest
	Native  bool // it's GitHub's own stack, not only a chain of branches
	// Stackable is that GitHub has stacks where it is, so a chain could
	// be made one (see Unofficial).
	Stackable bool
}

// Chain is whether it's only a chain of branches, which could be made a
// GitHub stack: every one is open, as a stack can only be made of those.
func (s Stack) Chain() bool {
	return s.In() && !s.Native && !slices.ContainsFunc(s.Members, func(p gh.PullRequest) bool { return p.State != gh.StateOpen })
}

// Unofficial is whether it's a chain GitHub could make a stack, but
// hasn't: on github.com, people see its pull requests one by one.
func (s Stack) Unofficial() bool { return s.Chain() && s.Stackable }

// By is whether login wrote every one of it.
func (s Stack) By(login string) bool {
	return login != "" && !slices.ContainsFunc(s.Members, func(p gh.PullRequest) bool { return p.Author != login })
}

// Numbers are its pull requests' numbers, from the bottom.
func (s Stack) Numbers() []int {
	out := make([]int, len(s.Members))
	for i, p := range s.Members {
		out[i] = p.Number
	}
	return out
}

// In is whether there's a stack: two or more.
func (s Stack) In() bool { return len(s.Members) > 1 }

// Index is where the pull request with id is, from the bottom; -1 if it
// isn't in it.
func (s Stack) Index(id string) int {
	return slices.IndexFunc(s.Members, func(p gh.PullRequest) bool { return p.ID == id })
}

// Step is the member d places above the one with id (below, for d < 0),
// if there is one.
func (s Stack) Step(id string, d int) (gh.PullRequest, bool) {
	i := s.Index(id)
	if i < 0 || i+d < 0 || i+d >= len(s.Members) {
		return gh.PullRequest{}, false
	}
	return s.Members[i+d], true
}

// Updated is when any of it last changed.
func (s Stack) Updated() (t time.Time) {
	for _, p := range s.Members {
		if p.UpdatedAt.After(t) {
			t = p.UpdatedAt
		}
	}
	return
}

// Live is whether a pull request is still to be merged.
func Live(p gh.PullRequest) bool { return p.State != gh.StateMerged && p.State != gh.StateClosed }

// Of is the whole stack pr is in, from what GitHub said about it. GitHub's
// own stack comes first; else it's the chain of open pull requests through
// pr. Stack{} is none.
func Of(pr gh.PullRequest, f gh.Family) Stack {
	if n := f.Native; n.Base != "" && len(n.Members) > 0 {
		ms := slices.Clone(n.Members)
		if i := slices.IndexFunc(ms, func(p gh.PullRequest) bool { return p.ID == pr.ID }); i >= 0 {
			ms[i] = pr // as the caller has it: the newest
		}
		return named(Stack{Repo: pr.Repo, Base: n.Base, Members: ms, Native: true})
	}
	prs := []gh.PullRequest{pr} // whatever its state: it's the one asked about
	for _, p := range f.Open {
		if p.ID != pr.ID {
			prs = append(prs, p)
		}
	}
	for _, g := range chains(prs, func(i int) bool { return i == 0 || Live(prs[i]) }) {
		if g.Stack != nil && g.Stack.Index(pr.ID) >= 0 {
			st := *g.Stack
			st.Stackable = f.Stacks
			return st
		}
	}
	return Stack{}
}

// named gives a stack its key and name.
func named(s Stack) Stack {
	s.Key = s.Repo + ":" + s.Members[0].HeadRef
	live := slices.DeleteFunc(slices.Clone(s.Members), func(p gh.PullRequest) bool { return !Live(p) })
	if len(live) == 0 {
		live = s.Members
	}
	s.Name = Name(live)
	return s
}

// checkSeverity orders CI states worst-first, for summarising a stack.
var checkSeverity = []gh.CheckState{gh.ChecksFailure, gh.ChecksError, gh.ChecksPending, gh.ChecksExpected, gh.ChecksSuccess, gh.ChecksNone}

// WorstChecks is the worst CI of any of them.
func WorstChecks(prs []gh.PullRequest) gh.CheckState {
	for _, st := range checkSeverity {
		for _, p := range prs {
			if p.Checks == st {
				return st
			}
		}
	}
	return gh.ChecksNone
}

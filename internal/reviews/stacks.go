package reviews

import (
	"slices"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/stack"
)

// Stack is a stack of the list's pull requests (see stack.Chains), and
// whether it's folded to its header row.
type Stack struct {
	stack.Stack
	Folded bool
}

// entry is one list row: a stack header, or a pull request (nested one level
// when it belongs to a stack).
type entry struct {
	stack *Stack
	pr    *gh.PullRequest
	last  bool // last member of its stack (for the tree glyph)
}

func (e entry) header() bool { return e.pr == nil }
func (e entry) nested() bool { return e.pr != nil && e.stack != nil }

func (e entry) id() string {
	if e.header() {
		return "stack:" + e.stack.Key
	}
	return e.pr.ID
}

// group finds stacks among prs and flattens everything into rows, keeping
// the list ordered by most recent inbox (a stack sorts by its newest PR).
func group(prs []gh.PullRequest, folded map[string]bool) []entry {
	type unit struct {
		stack *Stack
		pr    int
		at    time.Time
	}
	var units []unit
	for _, g := range stack.Chains(prs) {
		if g.Stack == nil {
			units = append(units, unit{pr: g.PR, at: prs[g.PR].UpdatedAt})
			continue
		}
		s := &Stack{Stack: *g.Stack, Folded: folded[g.Stack.Key]}
		units = append(units, unit{stack: s, at: s.Updated()})
	}
	slices.SortStableFunc(units, func(a, b unit) int { return b.at.Compare(a.at) })

	var rows []entry
	for _, u := range units {
		if u.stack == nil {
			rows = append(rows, entry{pr: &prs[u.pr]})
			continue
		}
		rows = append(rows, entry{stack: u.stack})
		if u.stack.Folded {
			continue
		}
		for i := range u.stack.Members {
			rows = append(rows, entry{stack: u.stack, pr: &u.stack.Members[i], last: i == len(u.stack.Members)-1})
		}
	}
	return rows
}

func sum(prs []gh.PullRequest, f func(gh.PullRequest) int) (n int) {
	for _, p := range prs {
		n += f(p)
	}
	return
}

func count(prs []gh.PullRequest, f func(gh.PullRequest) bool) (n int) {
	for _, p := range prs {
		if f(p) {
			n++
		}
	}
	return
}

package ui

import (
	"fmt"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// PRCells are how a pull request's facts are shown in a row of a table, the
// same in every list of them: the Reviews list, a stack.
//
//	{Title: "CI", Width: 11, Cell: ui.PRCells.Checks}
var PRCells = struct {
	State, Number, Title, Author, Checks, Decision, Changes, Age func(gh.PullRequest) Line
}{
	State:  func(p gh.PullRequest) Line { return L(PRBadge(p).Seg()) },
	Number: func(p gh.PullRequest) Line { return L(S(fmt.Sprintf("%d", p.Number), FgS(Cyan))) },
	Title: func(p gh.PullRequest) Line {
		st := Plain
		if p.IsDraft {
			st = Soft.Italic(true)
		}
		if p.Mergeable == gh.MergeableConflict && p.State == gh.StateOpen {
			return L(ConflictBadge.Seg(), S(" "+p.Title, st))
		}
		return L(S(p.Title, st))
	},
	Author:   func(p gh.PullRequest) Line { return L(User(p.Author)) },
	Checks:   func(p gh.PullRequest) Line { return L(Lookup(CheckBadges, p.Checks).Long()) },
	Decision: func(p gh.PullRequest) Line { return L(Lookup(DecisionBadges, p.Decision).Long()) },
	Changes:  func(p gh.PullRequest) Line { return Diffstat(p.Additions, p.Deletions) },
	Age:      func(p gh.PullRequest) Line { return Age(p.UpdatedAt) },
}

// Faded is a line greyed out, for something that's done with: a merged or
// closed pull request among open ones.
func (l Line) Faded() Line {
	out := make(Line, len(l))
	for i, s := range l {
		out[i] = S(s.Text, Dim)
	}
	return out
}

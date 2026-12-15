package stack

import (
	"fmt"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Marks are where each of prs is in its stack, by ID, for a card or a row:
// "⧉ 2/4". It's the whole stack where known has it loaded, else the chain
// among prs: nothing is asked of GitHub for it.
func Marks(prs []gh.PullRequest, known func(gh.PullRequest) (Stack, bool)) map[string]ui.Line {
	out := map[string]ui.Line{}
	for _, g := range Chains(prs) {
		if g.Stack == nil {
			if s, ok := known(prs[g.PR]); ok && s.In() {
				out[prs[g.PR].ID] = Mark(s, prs[g.PR].ID)
			}
			continue
		}
		for _, p := range g.Stack.Members {
			s, ok := known(p)
			if !ok || s.Index(p.ID) < 0 {
				s = *g.Stack
			}
			out[p.ID] = Mark(s, p.ID)
		}
	}
	return out
}

// Mark is where the pull request with id is in s: "⧉ 2/4".
func Mark(s Stack, id string) ui.Line {
	i := s.Index(id)
	if !s.In() || i < 0 {
		return nil
	}
	return ui.L(ui.S("  ⧉ ", ui.FgS(ui.Blue)), ui.S(fmt.Sprintf("%d/%d", i+1, len(s.Members)), ui.Soft))
}

package stack

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// Group is one of what Chains finds: a stack, or the pull request at index
// PR, which is in none.
type Group struct {
	Stack *Stack
	PR    int
}

// Chains finds the stacks among prs: each member targets the one before's
// head branch. Only open ones stack: branches that were merged long ago, or
// a release branch's, would gather unrelated pull requests. Groups are in
// the order of their first pull request in prs.
func Chains(prs []gh.PullRequest) []Group {
	return chains(prs, func(i int) bool { return Live(prs[i]) })
}

// chains is Chains, with which of prs may be linked.
func chains(prs []gh.PullRequest, links func(int) bool) []Group {
	ref := func(repo, branch string) string { return repo + ":" + branch }
	byHead := make(map[string]int, len(prs))
	for i, p := range prs {
		if links(i) && !p.Fork { // a fork's main isn't this repository's
			byHead[ref(p.Repo, p.HeadRef)] = i
		}
	}
	children := map[int][]int{}
	hasParent := make([]bool, len(prs))
	for i, p := range prs {
		if j, ok := byHead[ref(p.Repo, p.BaseRef)]; ok && j != i && links(i) {
			children[j] = append(children[j], i)
			hasParent[i] = true
		}
	}

	var out []Group
	seen := make([]bool, len(prs))
	for i := range prs {
		if hasParent[i] {
			continue
		}
		seen[i] = true
		if len(children[i]) == 0 {
			out = append(out, Group{PR: i})
			continue
		}
		s := &Stack{Repo: prs[i].Repo, Base: prs[i].BaseRef}
		var walk func(int)
		walk = func(j int) {
			s.Members = append(s.Members, prs[j])
			kids := children[j]
			slices.SortFunc(kids, func(a, b int) int { return cmp.Compare(prs[a].Number, prs[b].Number) })
			for _, k := range kids {
				if !seen[k] {
					seen[k] = true
					walk(k)
				}
			}
		}
		walk(i)
		*s = named(*s)
		out = append(out, Group{Stack: s})
	}
	for i := range prs { // anything stuck in a cycle is in none
		if !seen[i] {
			out = append(out, Group{PR: i})
		}
	}
	return out
}

var (
	branchToken = regexp.MustCompile(`[a-z]+-\d{3,}|[a-z0-9]+`) // "abc-1057" stays one ticket token
	ticketToken = regexp.MustCompile(`^[a-z]+-\d{3,}$`)
	noiseToken  = regexp.MustCompile(`^(\d+[a-z]?|[a-z]{1,3}|feat|fix|chore)$`)
)

// Name derives a label from the words every member's branch shares,
// e.g. abc-1183-checkout-6-auth + abc-1176-checkout-8-tax → "checkout",
// and a shared ticket is kept: abc-1057-a + abc-1057-b → "ABC-1057".
// It falls back to the bottom one's branch.
func Name(members []gh.PullRequest) string {
	count := map[string]int{}
	var order []string
	for _, p := range members {
		branch := p.HeadRef
		if _, rest, ok := strings.Cut(branch, "/"); ok {
			branch = rest // drop the "owner/" prefix
		}
		uniq := map[string]bool{}
		for _, t := range branchToken.FindAllString(strings.ToLower(branch), -1) {
			if noiseToken.MatchString(t) || uniq[t] {
				continue
			}
			uniq[t] = true
			if count[t] == 0 {
				order = append(order, t)
			}
			count[t]++
		}
	}
	var common []string
	for _, t := range order {
		if count[t] == len(members) {
			if ticketToken.MatchString(t) {
				t = strings.ToUpper(t)
			}
			common = append(common, t)
		}
	}
	if len(common) == 0 {
		return members[0].HeadRef
	}
	return strings.Join(common, " ")
}

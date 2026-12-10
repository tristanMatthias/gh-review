package reviews

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// Stack is a chain of pull requests where each one targets the previous one's
// head branch. Members are ordered bottom (closest to the trunk) → top, i.e.
// merge order.
type Stack struct {
	Key     string
	Name    string
	Repo    string
	Base    string // the branch the bottom PR targets
	Members []gh.PullRequest
	Folded  bool
}

func (s *Stack) Updated() (t time.Time) {
	for _, p := range s.Members {
		if p.UpdatedAt.After(t) {
			t = p.UpdatedAt
		}
	}
	return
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

func live(p gh.PullRequest) bool { return p.State != gh.StateMerged && p.State != gh.StateClosed }

// group finds stacks among prs and flattens everything into rows, keeping
// the list ordered by most recent inbox (a stack sorts by its newest PR).
// Only open ones stack: branches that were merged long ago, or a release
// branch's, would gather unrelated pull requests.
func group(prs []gh.PullRequest, folded map[string]bool) []entry {
	ref := func(repo, branch string) string { return repo + ":" + branch }
	byHead := make(map[string]int, len(prs))
	for i, p := range prs {
		if live(p) {
			byHead[ref(p.Repo, p.HeadRef)] = i
		}
	}
	children := map[int][]int{}
	hasParent := make([]bool, len(prs))
	for i, p := range prs {
		if j, ok := byHead[ref(p.Repo, p.BaseRef)]; ok && j != i && live(p) {
			children[j] = append(children[j], i)
			hasParent[i] = true
		}
	}

	type unit struct {
		stack *Stack
		pr    int
		at    time.Time
	}
	var units []unit
	seen := make([]bool, len(prs))
	for i := range prs {
		if hasParent[i] {
			continue
		}
		seen[i] = true
		if len(children[i]) == 0 {
			units = append(units, unit{pr: i, at: prs[i].UpdatedAt})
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
		s.Key = ref(s.Repo, s.Members[0].HeadRef)
		s.Name = stackName(s.Members)
		s.Folded = folded[s.Key]
		units = append(units, unit{stack: s, at: s.Updated()})
	}
	for i := range prs { // anything stuck in a cycle still gets shown
		if !seen[i] {
			units = append(units, unit{pr: i, at: prs[i].UpdatedAt})
		}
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

var (
	branchToken = regexp.MustCompile(`[a-z]+-\d{3,}|[a-z0-9]+`) // "abc-1057" stays one ticket token
	ticketToken = regexp.MustCompile(`^[a-z]+-\d{3,}$`)
	noiseToken  = regexp.MustCompile(`^(\d+[a-z]?|[a-z]{1,3}|feat|fix|chore)$`)
)

// stackName derives a label from the words every member's branch shares,
// e.g. abc-1183-checkout-6-auth + abc-1176-checkout-8-tax → "checkout",
// and a shared ticket is kept: abc-1057-a + abc-1057-b → "ABC-1057".
// It falls back to the bottom PR's branch.
func stackName(members []gh.PullRequest) string {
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

// checkSeverity orders CI states worst-first, for summarising a stack.
var checkSeverity = []gh.CheckState{gh.ChecksFailure, gh.ChecksError, gh.ChecksPending, gh.ChecksExpected, gh.ChecksSuccess, gh.ChecksNone}

func worstChecks(prs []gh.PullRequest) gh.CheckState {
	for _, st := range checkSeverity {
		for _, p := range prs {
			if p.Checks == st {
				return st
			}
		}
	}
	return gh.ChecksNone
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

package github

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	graphql "github.com/cli/shurcooL-graphql"
)

// Inbox gathers recent discussion across every pull request in the reviews
// searches — top-level comments, reviews and thread comments — newest first.
// One batched query per search, not one per PR.
func (c *Client) Inbox() ([]Inbox, error) {
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		errs  []error
		seen  = map[string]bool{}
		roles = map[string]Role{} // a PR can turn up in several searches
		out   []Inbox
	)
	for _, src := range inboxSearches {
		wg.Go(func() {
			var q feedQuery
			err := c.gql.Query("Inbox", &q, map[string]any{"query": graphql.String(src.Query + " sort:updated-desc")})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			for _, n := range q.Search.Nodes {
				roles[n.PullRequest.ID] |= src.Role
				if p := n.PullRequest; !seen[p.ID] {
					seen[p.ID] = true
					out = append(out, p.inbox()...)
				}
			}
		})
	}
	wg.Wait()
	if len(out) == 0 && len(errs) > 0 {
		return nil, errs[0]
	}
	for i := range out {
		out[i].PR.Roles = roles[out[i].PR.ID]
	}
	slices.SortFunc(out, func(a, b Inbox) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(a.ID, b.ID)) }) // ID: stable on ties
	return out, nil
}

// inboxSearches are the reviews's, except that review requests count
// only when they name you: review-requested:@me also matches requests to
// any team you're on (CODEOWNERS), which can be most of a company's PRs.
var inboxSearches = func() []struct {
	Role  Role
	Query string
} {
	out := slices.Clone(Reviews)
	for i := range out {
		if out[i].Role == RoleReviewer {
			out[i].Query = strings.Replace(out[i].Query, "review-requested:@me", "user-review-requested:@me", 1)
		}
	}
	return out
}()

func (p feedPR) inbox() []Inbox {
	pr := p.prCore.toDomain()
	var out []Inbox
	for _, c := range p.Comments.Nodes {
		out = append(out, Inbox{Ownership: c.ownership.toDomain(), PR: pr, Kind: ActComment, ID: c.ID, Author: c.Author.login(), IsBot: c.Author.bot(), Body: c.Body, URL: c.URL, At: c.CreatedAt, Mine: c.ReactionGroups.mine()})
	}
	for _, r := range p.Reviews.Nodes {
		if r.State == string(ReviewPending) || (r.State == string(ReviewCommented) && strings.TrimSpace(r.Body) == "") {
			continue // carriers for thread comments, which appear on their own
		}
		at := r.CreatedAt
		if r.SubmittedAt != nil {
			at = *r.SubmittedAt
		}
		out = append(out, Inbox{Ownership: r.ownership.toDomain(), PR: pr, Kind: ActReview, ID: r.ID, Author: r.Author.login(), IsBot: r.Author.bot(), Body: r.Body, URL: pr.URL, At: at, Review: ReviewState(r.State), Mine: r.ReactionGroups.mine()})
	}
	for _, n := range p.ReviewThreads.Nodes {
		t := threadOf(n.ID, n.Path, n.DiffSide, n.Line, n.StartLine, n.IsResolved, n.IsOutdated, n.Comments.Nodes)
		for i, c := range t.Comments {
			out = append(out, Inbox{Ownership: c.Ownership, PR: pr, Kind: ActThread, ID: c.ID, Author: c.Author, IsBot: c.IsBot, Body: c.Body, URL: c.URL, At: c.CreatedAt, Thread: &t, Index: i, Mine: c.Mine})
		}
	}
	return out
}

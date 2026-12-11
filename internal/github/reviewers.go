package github

import (
	"cmp"
	"slices"

	graphql "github.com/cli/shurcooL-graphql"
)

type latestReview struct {
	Author *actor
	State  string
	Commit *struct{ Oid string }
}

// reviewersQuery has GitHub work out where everyone is: their latest
// verdict, and their latest review of any kind.
type reviewersQuery struct {
	Node struct {
		PullRequest struct {
			HeadRefOid     string
			Author         *actor
			ReviewRequests struct {
				Nodes []struct {
					RequestedReviewer struct {
						Typename string                 `graphql:"__typename"`
						Actor    struct{ Login string } `graphql:"... on Actor"`
						Team     struct{ Name string }  `graphql:"... on Team"`
					}
				}
			} `graphql:"reviewRequests(first: 50)"`
			Verdicts struct{ Nodes []latestReview } `graphql:"verdicts: latestOpinionatedReviews(first: 100)"`
			Latest   struct{ Nodes []latestReview } `graphql:"latest: latestReviews(first: 100)"`
		} `graphql:"... on PullRequest"`
	} `graphql:"node(id: $id)"`
}

// Reviewers is who has reviewed a pull request and who has been asked to:
// changes asked for, approvals of older commits, approvals, comments, then
// those still to come. With an error, it's whoever GitHub would tell: a
// token that can't read teams still gets the people.
func (c *Client) Reviewers(id string) ([]Reviewer, error) {
	var q reviewersQuery
	err := c.gql.Query("Reviewers", &q, map[string]any{"id": graphql.ID(id)})
	p := q.Node.PullRequest

	var out []Reviewer
	has := func(name string) bool {
		return slices.ContainsFunc(out, func(r Reviewer) bool { return !r.Team && r.Name == name })
	}
	for _, r := range p.ReviewRequests.Nodes { // first: someone asked again is being waited for
		switch who := r.RequestedReviewer; {
		case who.Team.Name != "":
			out = append(out, Reviewer{Name: who.Team.Name, Team: true})
		case who.Actor.Login != "":
			out = append(out, Reviewer{Name: who.Actor.Login})
		}
	}
	add := func(rs []latestReview, dismissed bool) {
		for _, r := range rs {
			name, state := r.Author.login(), ReviewState(r.State)
			if name == p.Author.login() || has(name) || state == ReviewPending || (state == ReviewDismissed) != dismissed {
				continue
			}
			out = append(out, Reviewer{Name: name, State: state,
				Stale: state == ReviewApproved && r.Commit != nil && r.Commit.Oid != p.HeadRefOid})
		}
	}
	add(p.Verdicts.Nodes, false)
	add(p.Latest.Nodes, false)
	add(p.Latest.Nodes, true)

	SortReviewers(out)
	return out, err
}

// SortReviewers puts the ones to act on first.
func SortReviewers(rs []Reviewer) {
	slices.SortStableFunc(rs, func(a, b Reviewer) int { return cmp.Compare(a.order(), b.order()) })
}

func (r Reviewer) order() int {
	switch {
	case r.State == ReviewChangesRequested:
		return 0
	case r.Stale:
		return 1
	case r.State == ReviewApproved:
		return 2
	case r.State != "":
		return 3
	case !r.Team:
		return 4
	}
	return 5
}

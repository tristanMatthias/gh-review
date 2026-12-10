package github

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	graphql "github.com/cli/shurcooL-graphql"
)

// Stack is the pull requests GitHub has stacked under one. They merge from
// the bottom: merging one merges every open one below it.
type Stack struct {
	Base  string        // the branch the whole stack goes into; "" when it's in none
	Below []PullRequest // the open ones under it, from the bottom: number and title only
}

func (s Stack) same(t Stack) bool {
	return slices.EqualFunc(s.Below, t.Below, func(a, b PullRequest) bool { return a.Number == b.Number })
}

type stackEntry struct {
	Position    int // from 1, at the bottom
	PullRequest struct {
		Number       int
		Title, State string
	}
}

type stackQuery struct {
	Node struct {
		PullRequest struct {
			StackEntry *struct{ Position int }
			Stack      *struct {
				BaseRefName string
				Entries     struct {
					Nodes []stackEntry
				} `graphql:"entries(first: 100)"`
			}
		} `graphql:"... on PullRequest"`
	} `graphql:"node(id: $id)"`
}

// Stack finds what's under a pull request. Servers without stacks don't
// know the question, so it's asked on its own and an error means none.
func (c *Client) Stack(id string) (Stack, error) {
	var q stackQuery
	if err := c.gql.Query("Stack", &q, map[string]any{"id": graphql.ID(id)}); err != nil {
		return Stack{}, err
	}
	p := q.Node.PullRequest
	if p.Stack == nil || p.StackEntry == nil {
		return Stack{}, nil
	}
	out := Stack{Base: p.Stack.BaseRefName}
	es := p.Stack.Entries.Nodes
	slices.SortFunc(es, func(a, b stackEntry) int { return cmp.Compare(a.Position, b.Position) })
	for _, e := range es {
		if e.Position < p.StackEntry.Position && e.PullRequest.State == string(StateOpen) {
			out.Below = append(out.Below, PullRequest{Number: e.PullRequest.Number, Title: e.PullRequest.Title})
		}
	}
	return out, nil
}

// How often, and how many times, to ask how a merge is going.
var MergePoll = time.Second

const mergePolls = 90

// Merge merges the pull request, or queues it where the branch has a merge
// queue. An empty headline or body uses GitHub's default for the method.
// shown is the stack you were told about: if more would merge now, nothing
// does.
func (c *Client) Merge(pr PullRequest, shown Stack, method MergeMethod, headline, body string) (queued bool, err error) {
	now, err := c.Stack(pr.ID)
	if err != nil && shown.Base != "" {
		return false, err
	}
	if !now.same(shown) {
		return false, errors.New("its stack has changed: refresh, and look at what would merge")
	}
	if now.Base == "" {
		return false, c.mutate(MergePullRequestInput{PullRequestID: pr.ID, MergeMethod: method, CommitHeadline: headline, CommitBody: body})
	}
	return c.mergeStacked(pr, method, headline, body)
}

// mergeStacked uses the only way GitHub has to merge a stacked pull
// request: ask, then wait to hear how it went.
func (c *Client) mergeStacked(pr PullRequest, method MergeMethod, headline, body string) (queued bool, err error) {
	ask := map[string]string{"sha": pr.HeadSHA, "merge_method": strings.ToLower(string(method))}
	if headline != "" {
		ask["commit_title"] = headline
	}
	if body != "" {
		ask["commit_message"] = body
	}
	b, err := json.Marshal(ask)
	if err != nil {
		return false, err
	}
	var got struct {
		Status  string
		Details struct{ Message, UUID string }
	}
	path := fmt.Sprintf("repos/%s/pulls/%d/merge-async", pr.Repo, pr.Number)
	if err := c.rest.Put(path, bytes.NewReader(b), &got); err != nil {
		if he := (*api.HTTPError)(nil); errors.As(err, &he) && he.Message == "" {
			switch he.StatusCode {
			case http.StatusBadRequest:
				return false, errors.New("GitHub says it, or one below it, isn't ready to merge")
			case http.StatusConflict:
				return false, errors.New("it's already being merged")
			}
		}
		return false, err
	}
	id := got.Details.UUID
	for range mergePolls {
		switch got.Status {
		case "merged":
			return false, nil
		case "enqueued":
			return true, nil
		case "failed":
			return false, errors.New("couldn't merge: " + got.Details.Message)
		}
		time.Sleep(MergePoll)
		if err := c.rest.Get(path+"/"+id, &got); err != nil {
			return false, fmt.Errorf("the merge was asked for, but not how it went: %w", err)
		}
	}
	return false, errors.New("GitHub is still merging it: refresh in a minute")
}

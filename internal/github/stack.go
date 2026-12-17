package github

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/auth"
	graphql "github.com/cli/shurcooL-graphql"
)

// Stack is the pull requests GitHub has stacked under one. They merge from
// the bottom: merging one merges every open one below it.
type Stack struct {
	Base    string        // the branch the whole stack goes into; "" when it's in none
	Below   []PullRequest // the open ones under it, from the bottom
	Members []PullRequest // every one in it, itself too, from the bottom, whatever their state
}

func (s Stack) same(t Stack) bool {
	return slices.EqualFunc(s.Below, t.Below, func(a, b PullRequest) bool { return a.Number == b.Number })
}

type stackEntry struct {
	Position    int // from 1, at the bottom
	PullRequest prCore
}

// stackFields is GitHub's stack, on a pull request. Servers without stacks
// don't know them.
type stackFields struct {
	StackEntry *struct{ Position int }
	Stack      *struct {
		BaseRefName string
		Entries     struct {
			Nodes []stackEntry
		} `graphql:"entries(first: 100)"`
	}
}

func (f stackFields) toDomain() Stack {
	if f.Stack == nil || f.StackEntry == nil {
		return Stack{}
	}
	out := Stack{Base: f.Stack.BaseRefName}
	es := f.Stack.Entries.Nodes
	slices.SortFunc(es, func(a, b stackEntry) int { return cmp.Compare(a.Position, b.Position) })
	for _, e := range es {
		pr := e.PullRequest.toDomain()
		out.Members = append(out.Members, pr)
		if e.Position < f.StackEntry.Position && pr.State == StateOpen {
			out.Below = append(out.Below, pr)
		}
	}
	return out
}

type stackQuery struct {
	Node struct {
		PullRequest stackFields `graphql:"... on PullRequest"`
	} `graphql:"node(id: $id)"`
}

// Stack finds what's under a pull request. Servers without stacks don't
// know the question, so it's asked on its own and an error means none.
func (c *Client) Stack(id string) (Stack, error) {
	var q stackQuery
	if err := c.gql.Query("Stack", &q, map[string]any{"id": graphql.ID(id)}); err != nil {
		return Stack{}, err
	}
	return q.Node.PullRequest.toDomain(), nil
}

// Family is what it takes to work out the whole stack a pull request is in
// (see package stack): the stack GitHub has it in, if any, and its
// repository's open pull requests, for the chain of branches.
type Family struct {
	Native Stack
	Open   []PullRequest // the 100 updated last
	Stacks bool          // GitHub has stacks here: a chain could be made one
}

// openFields is a pull request's repository's open pull requests.
type openFields struct {
	Repository struct {
		PullRequests struct {
			Nodes []prCore
		} `graphql:"pullRequests(states: OPEN, first: 100, orderBy: {field: UPDATED_AT, direction: DESC})"`
	}
}

func (f openFields) toDomain() []PullRequest {
	return mapSlice(f.Repository.PullRequests.Nodes, prCore.toDomain)
}

type familyQuery struct {
	Node struct {
		PullRequest struct {
			stackFields
			openFields
		} `graphql:"... on PullRequest"`
	} `graphql:"node(id: $id)"`
}

type chainQuery struct {
	Node struct {
		PullRequest openFields `graphql:"... on PullRequest"`
	} `graphql:"node(id: $id)"`
}

// Family asks for everything about a pull request's stack at once. Where
// that fails, as it does on servers without stacks, it asks again for only
// the open pull requests.
func (c *Client) Family(id string) (Family, error) {
	vars := map[string]any{"id": graphql.ID(id)}
	var q familyQuery
	if err := c.gql.Query("Family", &q, vars); err == nil {
		p := q.Node.PullRequest
		return Family{Native: p.stackFields.toDomain(), Open: p.openFields.toDomain(), Stacks: true}, nil
	}
	var r chainQuery
	if err := c.gql.Query("Chain", &r, vars); err != nil {
		return Family{}, err
	}
	return Family{Open: r.Node.PullRequest.toDomain()}, nil
}

// MakeStack makes the pull requests numbered in repo a GitHub stack, from
// the bottom: each one's base must be the head of the one before. If the
// bottom ones are a stack already, the rest go on top of it.
func (c *Client) MakeStack(repo string, numbers []int) error {
	if len(numbers) < 2 {
		return errors.New("a stack needs two pull requests or more")
	}
	path := "repos/" + repo + "/stacks"
	var have []struct {
		Number       int
		Open         bool
		PullRequests []struct{ Number int } `json:"pull_requests"`
	}
	if err := c.rest.Get(fmt.Sprintf("%s?pull_request=%d", path, numbers[0]), &have); err != nil {
		return err
	}
	add := numbers
	for _, s := range have {
		if n := len(s.PullRequests); s.Open && n > 0 {
			if i := slices.Index(numbers, s.PullRequests[n-1].Number); i >= 0 {
				add, path = numbers[i+1:], fmt.Sprintf("%s/%d/add", path, s.Number)
			}
		}
	}
	if len(add) == 0 {
		return nil // it's a stack already
	}
	b, err := json.Marshal(map[string][]int{"pull_requests": add})
	if err != nil {
		return err
	}
	if err := c.rest.Post(path, bytes.NewReader(b), nil); err != nil {
		return err
	}
	c.wrote.Add(1)
	return nil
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
	defer func() { // once it's merged, not when it's begun
		if err == nil {
			c.wrote.Add(1)
		}
	}()
	ask := map[string]string{"sha": pr.HeadSHA, "merge_method": strings.ToLower(string(method))}
	if headline != "" {
		ask["commit_title"] = headline
	}
	if body != "" {
		ask["commit_message"] = body
	}
	path := fmt.Sprintf("repos/%s/pulls/%d/merge-async", pr.Repo, pr.Number)
	got, err := c.mergeCall(http.MethodPut, path, ask)
	if err != nil {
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
			return false, errors.New(cmp.Or(got.Details.Message, "GitHub couldn't merge it, and didn't say why:\n"+got.raw))
		}
		time.Sleep(MergePoll)
		if got, err = c.mergeCall(http.MethodGet, path+"/"+id, nil); err != nil {
			return false, fmt.Errorf("the merge was asked for, but not how it went:\n%w", err)
		}
	}
	return false, errors.New("GitHub is still merging it: refresh in a minute")
}

type mergeState struct {
	Status  string
	Details struct{ Message, UUID string }
	raw     string
}

// mergeCall asks GitHub about a merge. Why it refuses isn't where its
// errors usually are, so the whole answer is read for it.
func (c *Client) mergeCall(method, path string, ask any) (mergeState, error) {
	var got mergeState
	var body io.Reader
	if ask != nil {
		b, err := json.Marshal(ask)
		if err != nil {
			return got, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return got, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return got, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return got, err
	}
	got.raw = strings.TrimSpace(string(b))
	parsed := json.Unmarshal(b, &got)
	if resp.StatusCode >= 300 {
		return got, refusal(resp.Status, got)
	}
	return got, parsed
}

// refusal is everything GitHub said about why not.
func refusal(status string, got mergeState) error {
	var said struct {
		Message string
		Errors  []json.RawMessage
	}
	_ = json.Unmarshal([]byte(got.raw), &said)
	lines := []string{"GitHub said no (" + status + ")"}
	for _, l := range []string{got.Details.Message, said.Message} {
		if l != "" {
			lines = append(lines, l)
		}
	}
	for _, e := range said.Errors {
		var one struct{ Message string }
		if json.Unmarshal(e, &one) != nil || one.Message == "" {
			one.Message = strings.Trim(string(e), `"`)
		}
		lines = append(lines, "• "+one.Message)
	}
	if len(lines) == 1 && got.raw != "" {
		lines = append(lines, got.raw)
	}
	return errors.New(strings.Join(lines, "\n"))
}

func defaultHost() string { h, _ := auth.DefaultHost(); return h }

// restBase is where host's REST API is, as gh has it.
func restBase(host string) string {
	switch {
	case strings.EqualFold(host, "github.localhost"):
		return "http://api.github.localhost/"
	case auth.IsEnterprise(host):
		return "https://" + host + "/api/v3/"
	}
	return "https://api." + auth.NormalizeHostname(host) + "/"
}

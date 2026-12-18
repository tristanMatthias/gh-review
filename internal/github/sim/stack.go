package sim

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// errNoStacks is what a server without stacks says when asked about them.
var errNoStacks = errors.New("field 'stack' doesn't exist on type 'PullRequest'")

var (
	mergePath  = regexp.MustCompile(`/repos/([^/]+/[^/]+)/pulls/(\d+)/merge-async(?:/(\w+))?$`)
	stacksPath = regexp.MustCompile(`/repos/([^/]+/[^/]+)/stacks(?:/(\d+)/add)?$`)
)

// Stack puts pull requests in a GitHub stack, from the bottom.
func (w *World) Stack(prs ...*PR) {
	var ids []string
	for _, p := range prs {
		ids = append(ids, p.ID)
	}
	w.Stacks = append(w.Stacks, ids)
}

func (w *World) stackOf(id string) []string {
	for _, s := range w.Stacks {
		if slices.Contains(s, id) {
			return s
		}
	}
	return nil
}

func (w *World) stackNode(id string) obj {
	s := w.stackOf(id)
	if s == nil {
		return obj{"stack": nil, "stackEntry": nil}
	}
	var es []obj
	for i, e := range s {
		p := w.pr(e)
		es = append(es, obj{"position": i + 1, "pullRequest": w.core(p)})
	}
	return obj{"stack": obj{"baseRefName": w.pr(s[0]).Base, "entries": obj{"nodes": es}}, "stackEntry": obj{"position": slices.Index(s, id) + 1}}
}

// family answers Family, and Chain: a pull request's stack, if GitHub has
// one, and its repository's open pull requests, the latest first.
func (w *World) family(id string, native bool) (obj, error) {
	p := w.pr(id)
	if p == nil {
		return nil, fmt.Errorf("could not resolve to a node with the global id of '%s'", id)
	}
	if native && w.NoStacks {
		return nil, errNoStacks
	}
	prs := slices.Clone(w.PRs)
	slices.SortStableFunc(prs, func(a, b *PR) int { return b.Updated.Compare(a.Updated) })
	open := []obj{}
	for _, q := range prs {
		if q.Repo == p.Repo && q.State == "OPEN" && len(open) < 100 {
			open = append(open, w.core(q))
		}
	}
	node := obj{"repository": obj{"pullRequests": obj{"nodes": open}}}
	if native {
		maps.Copy(node, w.stackNode(id))
	}
	return obj{"node": node}, nil
}

// mergeAsync takes a merge request, and does it by the time it's asked about.
func (w *World) mergeAsync(r *http.Request, m []string) *http.Response {
	say := func(code int, status string, details obj) *http.Response {
		b, _ := json.Marshal(obj{"status": status, "details": details})
		return reply(r, code, string(b))
	}
	if r.Method == http.MethodPut {
		n, _ := strconv.Atoi(m[2])
		p := w.prByNumber(m[1], n)
		var ask struct{ SHA string }
		_ = json.NewDecoder(r.Body).Decode(&ask)
		if p == nil || p.State != "OPEN" || p.Draft || ask.SHA != p.sha() {
			return say(400, "failed", obj{"message": fmt.Sprintf("#%d isn't open", n)})
		}
		if w.merges == nil {
			w.merges = map[string]*PR{}
		}
		id := fmt.Sprintf("merge%d", len(w.merges))
		w.merges[id] = p
		return say(202, "pending", obj{"uuid": id, "message": "pending"})
	}
	p := w.merges[m[3]]
	if p == nil {
		return reply(r, 404, `{"message":"Not Found"}`)
	}
	down := []string{p.ID}
	if s := w.stackOf(p.ID); s != nil {
		down = s[:slices.Index(s, p.ID)+1]
	}
	for _, id := range down {
		if q := w.pr(id); q.State == "OPEN" && q.Mergeable == "CONFLICTING" {
			return say(200, "failed", obj{"message": fmt.Sprintf("#%d has conflicts", q.Number)})
		}
	}
	for _, id := range down {
		if q := w.pr(id); q.State == "OPEN" {
			q.State, q.Updated = "MERGED", w.Now
		}
	}
	return say(200, "merged", obj{"message": "merged", "sha": p.sha()})
}

// stacks answers GitHub's REST API for stacks: which one a pull request is
// in, making one, and adding to the top of one. A stack's number is where
// it is in Stacks, from 1.
func (w *World) stacks(r *http.Request, m []string) *http.Response {
	repo := m[1]
	if w.NoStacks {
		return reply(r, 404, `{"message":"Not Found"}`)
	}
	say := func(code int, v any) *http.Response {
		b, _ := json.Marshal(v)
		return reply(r, code, string(b))
	}
	no := func(why string) *http.Response {
		return say(422, obj{"message": "Validation Failed", "errors": []obj{{"message": why}}})
	}
	view := func(i int) obj {
		var prs []obj
		for _, id := range w.Stacks[i] {
			p := w.pr(id)
			prs = append(prs, obj{"number": p.Number, "state": strings.ToLower(p.State), "head": obj{"ref": p.Head}})
		}
		return obj{"number": i + 1, "open": true, "base": obj{"ref": w.pr(w.Stacks[i][0]).Base}, "pull_requests": prs}
	}
	if r.Method == http.MethodGet {
		out := []obj{}
		n, _ := strconv.Atoi(r.URL.Query().Get("pull_request"))
		for i, s := range w.Stacks {
			if p := w.pr(s[0]); p.Repo == repo && slices.ContainsFunc(s, func(id string) bool { return w.pr(id).Number == n }) {
				out = append(out, view(i))
			}
		}
		return say(200, out)
	}
	if w.Refuse != "" {
		return say(403, obj{"message": w.Refuse})
	}
	var ask struct {
		PullRequests []int `json:"pull_requests"`
	}
	_ = json.NewDecoder(r.Body).Decode(&ask)
	var onto []string // the stack it goes on top of
	at := -1
	if m[2] != "" {
		at, _ = strconv.Atoi(m[2])
		if at--; at < 0 || at >= len(w.Stacks) {
			return reply(r, 404, `{"message":"Not Found"}`)
		}
		onto = w.Stacks[at]
	} else if len(ask.PullRequests) < 2 {
		return no("a stack needs two pull requests or more")
	}
	ids := slices.Clone(onto)
	for _, n := range ask.PullRequests {
		p := w.prByNumber(repo, n)
		switch {
		case p == nil:
			return no(fmt.Sprintf("#%d doesn't exist", n))
		case p.State != "OPEN":
			return no(fmt.Sprintf("#%d isn't open", n))
		case w.stackOf(p.ID) != nil:
			return no(fmt.Sprintf("#%d is in a stack already", n))
		case len(ids) > 0 && p.Base != w.pr(ids[len(ids)-1]).Head:
			return no(fmt.Sprintf("#%d isn't based on #%d's branch", n, w.pr(ids[len(ids)-1]).Number))
		}
		ids = append(ids, p.ID)
	}
	if at < 0 {
		w.Stacks, at = append(w.Stacks, ids), len(w.Stacks)
		return say(201, view(at))
	}
	w.Stacks[at] = ids
	return say(200, view(at))
}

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
)

// errNoStacks is what a server without stacks says when asked about them.
var errNoStacks = errors.New("field 'stack' doesn't exist on type 'PullRequest'")

var mergePath = regexp.MustCompile(`/repos/([^/]+/[^/]+)/pulls/(\d+)/merge-async(?:/(\w+))?$`)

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

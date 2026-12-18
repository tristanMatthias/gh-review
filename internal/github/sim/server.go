package sim

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// Client returns a gh-review client talking to w.
func (w *World) Client() *gh.Client {
	c, err := gh.NewWithOptions(api.ClientOptions{Host: "github.com", AuthToken: "sim", Transport: w})
	if err != nil {
		panic(err) // only fails on bad options, which are fixed here
	}
	return c
}

type request struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

var (
	opName   = regexp.MustCompile(`^(query|mutation)\s+(\w+)`)
	pullPath = regexp.MustCompile(`/repos/([^/]+/[^/]+)/pulls/(\d+)$`)
	filePath = regexp.MustCompile(`/repos/([^/]+/[^/]+)/contents/(.+)$`)
	ciPath   = regexp.MustCompile(`/repos/([^/]+/[^/]+)/(actions/runs|actions/runs/(\d+)/jobs|actions/runs/(\d+)/rerun-failed-jobs|actions/jobs/(\d+)/logs|commits/(\w+)/check-runs|commits/(\w+)/statuses|actions/runs/(\d+)|actions/jobs/(\d+)|commits/(\w+)/pulls)$`)
)

// RoundTrip makes World an http.RoundTripper standing in for api.github.com.
func (w *World) RoundTrip(r *http.Request) (*http.Response, error) {
	if w.Latency > 0 {
		time.Sleep(w.Latency)
	}
	if w.MergeTime > 0 && r.Body != nil {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		r.Body = io.NopCloser(bytes.NewReader(b))
		if bytes.Contains(b, []byte("mutation MergePullRequest")) {
			time.Sleep(w.MergeTime)
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.Down != "" {
		return nil, errors.New(w.Down)
	}

	if m := pullPath.FindStringSubmatch(r.URL.Path); m != nil {
		n, _ := strconv.Atoi(m[2])
		if p := w.prByNumber(m[1], n); p != nil {
			w.count("Diff")
			return reply(r, 200, p.Diff()), nil
		}
		return reply(r, 404, `{"message":"Not Found"}`), nil
	}
	if m := comparePath.FindStringSubmatch(r.URL.Path); m != nil {
		return w.compare(r, m[1], m[2], m[3]), nil
	}
	if m := filePath.FindStringSubmatch(r.URL.Path); m != nil {
		if s, ok := w.contentsAt(m[1], r.URL.Query().Get("ref"), m[2]); ok {
			return reply(r, 200, s), nil
		}
		return reply(r, 404, `{"message":"Not Found"}`), nil
	}
	if m := mergePath.FindStringSubmatch(r.URL.Path); m != nil {
		return w.mergeAsync(r, m), nil
	}
	if m := stacksPath.FindStringSubmatch(r.URL.Path); m != nil {
		w.count("Stacks " + r.Method)
		return w.stacks(r, m), nil
	}
	if m := ciPath.FindStringSubmatch(r.URL.Path); m != nil {
		return w.actions(r, m[1], m), nil
	}
	if m := issuesPath.FindStringSubmatch(r.URL.Path); m != nil {
		return w.fileIssue(r, m[1]), nil
	}
	if !strings.HasSuffix(r.URL.Path, "/graphql") {
		return reply(r, 404, `{"message":"Not Found"}`), nil
	}

	var req request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return reply(r, 400, `{"message":"bad request"}`), nil
	}
	m := opName.FindStringSubmatch(req.Query)
	if m == nil {
		return reply(r, 400, `{"message":"no operation name"}`), nil
	}
	var (
		data any
		err  error
	)
	if m[1] == "mutation" {
		if w.Refuse != "" {
			err = errors.New(w.Refuse)
		} else {
			err = w.mutate(m[2], req.Variables["input"])
		}
		data = map[string]any{}
	} else {
		data, err = w.query(m[2], req.Variables)
	}
	if err != nil {
		b, _ := json.Marshal(map[string]any{"errors": []map[string]string{{"message": err.Error()}}})
		return reply(r, 200, string(b)), nil
	}
	b, _ := json.Marshal(map[string]any{"data": data})
	return reply(r, 200, string(b)), nil
}

func reply(r *http.Request, code int, body string) *http.Response {
	return &http.Response{
		StatusCode: code,
		Status:     fmt.Sprintf("%d %s", code, http.StatusText(code)),
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(bytes.NewBufferString(body)),
		Request:    r,
	}
}

// ---- queries ----

func (w *World) query(op string, vars map[string]any) (any, error) {
	w.count(op)
	switch op {
	case "Viewer":
		return obj{"viewer": obj{"login": w.Viewer.Login, "name": w.Viewer.Name}}, nil
	case "Reviews":
		return w.search(vars, func(p *PR) obj { return w.summary(p) }), nil
	case "Inbox":
		return w.search(vars, func(p *PR) obj { return w.feed(p) }), nil
	case "History":
		return w.past(vars), nil
	case "Find":
		owner, _ := vars["owner"].(string)
		name, _ := vars["name"].(string)
		n, _ := vars["number"].(float64)
		p := w.prByNumber(owner+"/"+name, int(n))
		if p == nil {
			return nil, fmt.Errorf("could not resolve to a PullRequest with the number of %d", int(n))
		}
		return obj{"repository": obj{"pullRequest": w.summary(p)}}, nil
	case "Stack":
		if w.NoStacks {
			return nil, errNoStacks
		}
		id, _ := vars["id"].(string)
		return obj{"node": w.stackNode(id)}, nil
	case "Family", "Chain":
		id, _ := vars["id"].(string)
		return w.family(id, op == "Family")
	case "Body":
		id, _ := vars["id"].(string)
		if p := w.pr(id); p != nil {
			return obj{"node": obj{"body": p.Body}}, nil
		}
		if _, body := w.written(id); body != nil {
			return obj{"node": obj{"body": *body}}, nil
		}
		return nil, fmt.Errorf("could not resolve to a node with the global id of '%s'", id)
	case "Detail":
		id, _ := vars["id"].(string)
		p := w.pr(id)
		if p == nil {
			return nil, fmt.Errorf("could not resolve to a node with the global id of '%s'", id)
		}
		return obj{"node": w.detail(p)}, nil
	case "Similar":
		return w.similar(vars), nil
	case "Filed":
		return w.filed(vars), nil
	case "Reviewers":
		id, _ := vars["id"].(string)
		p := w.pr(id)
		if p == nil {
			return nil, fmt.Errorf("could not resolve to a node with the global id of '%s'", id)
		}
		return obj{"node": w.reviewers(p)}, nil
	}
	return nil, fmt.Errorf("sim: unsupported query %s", op)
}

func (w *World) count(op string) {
	if w.asked == nil {
		w.asked = map[string]int{}
	}
	w.asked[op]++
}

// Asked is how many times a query has been run, or a "Diff" downloaded.
func (w *World) Asked(op string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.asked[op]
}

type obj = map[string]any

// search answers the reviews searches by the role they ask about, newest first.
func (w *World) search(vars map[string]any, shape func(*PR) obj) obj {
	q, _ := vars["query"].(string)
	me := w.Viewer.Login
	var nodes []obj
	prs := slices.Clone(w.PRs)
	slices.SortFunc(prs, func(a, b *PR) int { return b.Updated.Compare(a.Updated) })
	for _, p := range prs {
		if p.State != "OPEN" && strings.Contains(q, "is:open") {
			continue
		}
		mine := p.Author.Login == me
		var match bool
		switch {
		case strings.Contains(q, "review-requested:@me"):
			match = (p.ReviewRequested || w.SearchLags && p.wasRequested) && !(p.ByTeam && strings.Contains(q, "user-review-requested:@me"))
		case strings.Contains(q, "involves:@me"):
			match = (p.Involved || mine) && !(mine && strings.Contains(q, "-author:@me"))
		case strings.Contains(q, "author:@me"):
			match = mine
		}
		if match {
			nodes = append(nodes, shape(p))
		}
	}
	if nodes == nil {
		nodes = []obj{}
	}
	return obj{"search": obj{"nodes": nodes}}
}

// historyPage is how many pull requests a page of the history has: fewer
// than GitHub's, so the demo has more than one.
const historyPage = 10

var quoted = regexp.MustCompile(`"([^"]+)"`)

// past answers History: everything the viewer had a part in, in any
// state, with the words asked for in its title.
func (w *World) past(vars map[string]any) obj {
	q, _ := vars["query"].(string)
	after, _ := vars["after"].(string)
	from, _ := strconv.Atoi(after)
	me := w.Viewer.Login
	prs := slices.DeleteFunc(slices.Clone(w.PRs), func(p *PR) bool {
		if _, who, ok := strings.Cut(q, "author:"); ok && strings.Fields(who)[0] != p.Author.Login {
			return true
		}
		for _, m := range quoted.FindAllStringSubmatch(q, -1) {
			if !strings.Contains(strings.ToLower(p.Title), strings.ToLower(m[1])) {
				return true
			}
		}
		return p.Author.Login != me && !p.Involved && !slices.ContainsFunc(p.Reviews, func(r Review) bool { return r.Author.Login == me })
	})
	slices.SortFunc(prs, func(a, b *PR) int { return b.Updated.Compare(a.Updated) })
	to := min(from+historyPage, len(prs))
	nodes := []obj{}
	for _, p := range prs[min(from, to):to] {
		nodes = append(nodes, w.summary(p))
	}
	return obj{"search": obj{"issueCount": len(prs), "nodes": nodes, "pageInfo": obj{"hasNextPage": to < len(prs), "endCursor": strconv.Itoa(to)}}}
}

func actor(u User) obj {
	t := "User"
	if u.Bot {
		t = "Bot"
	}
	return obj{"login": u.Login, "__typename": t}
}

func (w *World) core(p *PR) obj {
	var rollup any
	if p.Checks != "" {
		rollup = obj{"state": p.Checks}
	}
	return obj{
		"id": p.ID, "number": p.Number, "title": p.Title, "url": p.url(),
		"state": p.State, "isDraft": p.Draft, "reviewDecision": p.Decision, "mergeable": p.Mergeable,
		"additions": p.additions(), "deletions": p.deletions(), "changedFiles": len(p.Files),
		"createdAt": p.Created, "updatedAt": p.Updated,
		"headRefName": p.Head, "baseRefName": p.Base, "headRefOid": p.sha(), "baseRef": obj{"target": obj{"oid": p.tip()}},
		"author": actor(p.Author), "repository": obj{"nameWithOwner": p.Repo},
		"commits": obj{"nodes": []obj{{"commit": obj{"statusCheckRollup": rollup}}}},
	}
}

func (w *World) summary(p *PR) obj {
	o := w.core(p)
	threads := make([]obj, len(p.Threads))
	for i, t := range p.Threads {
		threads[i] = obj{"isResolved": t.Resolved}
	}
	o["comments"] = obj{"totalCount": len(p.Comments)}
	o["reviewThreads"] = obj{"nodes": threads}
	return o
}

func (w *World) commentNode(p *PR, c Comment) obj {
	return obj{"id": c.ID, "body": c.Body, "url": p.url() + "#issuecomment-" + c.ID, "createdAt": c.At, "author": actor(c.Author), "reactionGroups": w.reactions(c.Reactions),
		"viewerDidAuthor": c.Author.Login == w.Viewer.Login, "viewerCanUpdate": c.Author.Login == w.Viewer.Login}
}

func (w *World) reviewNode(p *PR, r Review) obj {
	var submitted any
	if r.State != "PENDING" {
		submitted = r.At
	}
	return obj{"id": r.ID, "state": r.State, "body": r.Body, "submittedAt": submitted, "createdAt": r.At, "author": actor(r.Author), "url": p.url() + "#pullrequestreview-" + r.ID, "reactionGroups": w.reactions(r.Reactions),
		"viewerDidAuthor": r.Author.Login == w.Viewer.Login, "viewerCanUpdate": r.Author.Login == w.Viewer.Login}
}

func (w *World) threadNode(p *PR, t Thread, last int) obj {
	cs := t.Comments
	if last > 0 && len(cs) > last {
		cs = cs[len(cs)-last:]
	}
	nodes := make([]obj, len(cs))
	for i, c := range cs {
		n := w.commentNode(p, c)
		n["url"], n["diffHunk"] = p.url()+"#discussion_r"+c.ID, t.Hunk
		if t.ReviewID != "" {
			n["pullRequestReview"] = obj{"id": t.ReviewID}
		} else {
			n["pullRequestReview"] = nil
		}
		nodes[i] = n
	}
	var line, start any
	if t.Line > 0 {
		line = t.Line
	}
	if t.StartLine > 0 {
		start = t.StartLine
	}
	return obj{"id": t.ID, "path": t.Path, "line": line, "startLine": start, "diffSide": t.Side,
		"isResolved": t.Resolved, "isOutdated": t.Outdated, "comments": obj{"nodes": nodes}}
}

func lastN[T any](s []T, n int) []T { return s[max(0, len(s)-n):] }

func (w *World) feed(p *PR) obj {
	o := w.core(p)
	var cs, rs, ts []obj
	for _, c := range lastN(p.Comments, 20) {
		cs = append(cs, w.commentNode(p, c))
	}
	for _, r := range lastN(p.Reviews, 20) {
		rs = append(rs, w.reviewNode(p, r))
	}
	for _, t := range lastN(p.Threads, 40) {
		ts = append(ts, w.threadNode(p, t, 15))
	}
	o["comments"] = obj{"nodes": orEmpty(cs)}
	o["reviews"] = obj{"nodes": orEmpty(rs)}
	o["reviewThreads"] = obj{"nodes": orEmpty(ts)}
	return o
}

func (w *World) detail(p *PR) obj {
	o := w.feed(p)
	var ts, fs []obj
	for _, t := range p.Threads {
		ts = append(ts, w.threadNode(p, t, 0))
	}
	for _, f := range p.Files {
		state := "UNVIEWED"
		if f.Viewed {
			state = "VIEWED"
		}
		fs = append(fs, obj{"path": f.Path, "viewerViewedState": state})
	}
	o["body"] = p.Body
	o["viewerCanUpdate"] = true
	o["mergeSettings"] = obj{"mergeCommitAllowed": true, "squashMergeAllowed": true, "rebaseMergeAllowed": false}
	o["mergeStateStatus"] = map[bool]string{true: "DRAFT", false: map[string]string{"CONFLICTING": "DIRTY"}[p.Mergeable]}[p.Draft]
	if o["mergeStateStatus"] == "" {
		o["mergeStateStatus"] = map[string]string{"FAILURE": "UNSTABLE", "PENDING": "BLOCKED"}[p.Checks]
	}
	if o["mergeStateStatus"] == "" {
		o["mergeStateStatus"] = "CLEAN"
	}
	o["reviewThreads"] = obj{"nodes": orEmpty(ts)}
	o["files"] = obj{"nodes": orEmpty(fs)}
	return o
}

func orEmpty(s []obj) []obj {
	if s == nil {
		return []obj{}
	}
	return s
}

// reactions are GitHub's reactionGroups: every kind, and whether you left one.
func (w *World) reactions(rs map[string][]string) []obj {
	out := []obj{}
	for _, k := range []string{"THUMBS_UP", "THUMBS_DOWN", "LAUGH", "HOORAY", "CONFUSED", "HEART", "ROCKET", "EYES"} {
		out = append(out, obj{"content": k, "viewerHasReacted": slices.Contains(rs[k], w.Viewer.Login)})
	}
	return out
}

// reactable finds a comment, review or issue by ID, for reactions.
func (w *World) reactable(id string) *map[string][]string {
	if i := w.issue(id); i != nil {
		return &i.Reactions
	}
	for _, p := range w.PRs {
		for i := range p.Comments {
			if p.Comments[i].ID == id {
				return &p.Comments[i].Reactions
			}
		}
		for i := range p.Reviews {
			if p.Reviews[i].ID == id {
				return &p.Reviews[i].Reactions
			}
		}
		for i := range p.Threads {
			for j := range p.Threads[i].Comments {
				if c := &p.Threads[i].Comments[j]; c.ID == id {
					return &c.Reactions
				}
			}
		}
	}
	return nil
}

// written finds a comment or review by ID: who wrote it, and its text.
func (w *World) written(id string) (User, *string) {
	for _, p := range w.PRs {
		for i := range p.Comments {
			if c := &p.Comments[i]; c.ID == id {
				return c.Author, &c.Body
			}
		}
		for i := range p.Reviews {
			if r := &p.Reviews[i]; r.ID == id {
				return r.Author, &r.Body
			}
		}
		for i := range p.Threads {
			for j := range p.Threads[i].Comments {
				if c := &p.Threads[i].Comments[j]; c.ID == id {
					return c.Author, &c.Body
				}
			}
		}
	}
	return User{}, nil
}

// ---- mutations ----

func (w *World) mutate(op string, input any) error {
	in, _ := input.(map[string]any)
	str := func(k string) string { s, _ := in[k].(string); return s }
	me := w.Viewer
	now := w.Now // the clock stands still: screenshots stay stable

	switch op {
	case "AddComment":
		p := w.pr(str("subjectId"))
		if p == nil {
			return fmt.Errorf("no pull request %s", str("subjectId"))
		}
		p.Comments = append(p.Comments, Comment{ID: w.id("IC"), Author: me, Body: str("body"), At: now})
		p.Updated, p.Involved = now, true
	case "AddPullRequestReviewThreadReply":
		p, t := w.thread(str("pullRequestReviewThreadId"))
		if t == nil {
			return fmt.Errorf("no thread %s", str("pullRequestReviewThreadId"))
		}
		t.Comments = append(t.Comments, Comment{ID: w.id("RC"), Author: me, Body: str("body"), At: now})
		p.Updated, p.Involved = now, true
	case "UpdateIssueComment", "UpdatePullRequestReviewComment", "UpdatePullRequestReview":
		id := str("id") + str("pullRequestReviewCommentId") + str("pullRequestReviewId") // whichever it has
		author, body := w.written(id)
		if body == nil {
			return fmt.Errorf("could not resolve to a node with the global id of '%s'", id)
		}
		if author.Login != me.Login {
			return fmt.Errorf("%s cannot edit that comment", me.Login)
		}
		*body = str("body")
	case "UpdatePullRequest":
		p := w.pr(str("pullRequestId"))
		if p == nil {
			return fmt.Errorf("no pull request %s", str("pullRequestId"))
		}
		if v, ok := in["title"].(string); ok {
			p.Title = v
		}
		if v, ok := in["body"].(string); ok {
			p.Body = v
		}
		p.Updated = now
	case "ResolveReviewThread", "UnresolveReviewThread":
		_, t := w.thread(str("threadId"))
		if t == nil {
			return fmt.Errorf("no thread %s", str("threadId"))
		}
		t.Resolved = op == "ResolveReviewThread"
	case "MarkFileAsViewed", "UnmarkFileAsViewed":
		p := w.pr(str("pullRequestId"))
		if p == nil {
			return fmt.Errorf("no pull request %s", str("pullRequestId"))
		}
		for i := range p.Files {
			if p.Files[i].Path == str("path") {
				p.Files[i].Viewed = op == "MarkFileAsViewed"
			}
		}
	case "AddPullRequestReview":
		p := w.pr(str("pullRequestId"))
		if p == nil {
			return fmt.Errorf("no pull request %s", str("pullRequestId"))
		}
		state := map[string]string{"APPROVE": "APPROVED", "REQUEST_CHANGES": "CHANGES_REQUESTED", "COMMENT": "COMMENTED"}[str("event")]
		r := Review{ID: w.id("PRR"), Author: me, State: state, Body: str("body"), At: now}
		p.Reviews = append(p.Reviews, r)
		threads, _ := in["threads"].([]any)
		for _, x := range threads {
			t, _ := x.(map[string]any)
			line, _ := t["line"].(float64)
			start, _ := t["startLine"].(float64)
			side, _ := t["side"].(string)
			path, _ := t["path"].(string)
			body, _ := t["body"].(string)
			p.Threads = append(p.Threads, Thread{ID: w.id("PRRT"), ReviewID: r.ID, Path: path, Line: int(line), StartLine: int(start),
				Side: side, Hunk: hunkAt(p, path), Comments: []Comment{{ID: w.id("RC"), Author: me, Body: body, At: now}}})
		}
		switch state {
		case "APPROVED", "CHANGES_REQUESTED":
			p.Decision = state
		}
		p.wasRequested = p.ReviewRequested
		p.Updated, p.ReviewRequested, p.Involved = now, false, true
	case "AddReaction", "RemoveReaction":
		rs := w.reactable(str("subjectId"))
		if rs == nil {
			return fmt.Errorf("no reactable %s", str("subjectId"))
		}
		if *rs == nil {
			*rs = map[string][]string{}
		}
		k, who := str("content"), w.Viewer.Login
		(*rs)[k] = slices.DeleteFunc((*rs)[k], func(u string) bool { return u == who })
		if op == "AddReaction" {
			(*rs)[k] = append((*rs)[k], who)
		}
	case "MergePullRequest":
		p := w.pr(str("pullRequestId"))
		switch {
		case p == nil:
			return fmt.Errorf("no pull request %s", str("pullRequestId"))
		case p.State != "OPEN":
			return fmt.Errorf("pull request is not open")
		case p.Draft:
			return fmt.Errorf("pull request is still a draft")
		case p.Mergeable == "CONFLICTING":
			return fmt.Errorf("pull request is not mergeable: it has conflicts")
		case w.stackOf(p.ID) != nil:
			return fmt.Errorf("pull request is part of a stack")
		}
		p.State, p.Updated = "MERGED", now
	case "ConvertPullRequestToDraft", "MarkPullRequestReadyForReview":
		p := w.pr(str("pullRequestId"))
		if p == nil {
			return fmt.Errorf("no pull request %s", str("pullRequestId"))
		}
		p.Draft, p.Updated = op == "ConvertPullRequestToDraft", now
	default:
		return fmt.Errorf("sim: unsupported mutation %s", op)
	}
	return nil
}

// hunkAt is the first hunk of path, as GitHub would attach to a new thread.
func hunkAt(p *PR, path string) string {
	for _, f := range p.Files {
		if f.Path == path {
			return f.Patch
		}
	}
	return ""
}

// ---- actions ----

// actions answers the REST calls for checks: m is ciPath's match.
func (w *World) actions(r *http.Request, repo string, m []string) *http.Response {
	id := func(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }
	bySHA := func(sha string) *PR {
		for _, p := range w.PRs {
			if p.Repo == repo && p.sha() == sha {
				return p
			}
		}
		return nil
	}
	ok := func(v any) *http.Response { b, _ := json.Marshal(v); return reply(r, 200, string(b)) }
	find := func(run int64) (*PR, *Run) {
		for _, p := range w.PRs {
			for _, r := range p.Runs {
				if p.Repo == repo && r.ID == run {
					return p, r
				}
			}
		}
		return nil, nil
	}
	findJob := func(job int64) *Job {
		for _, p := range w.PRs {
			for _, r := range p.Runs {
				for _, j := range r.Jobs {
					if p.Repo == repo && j.ID == job {
						return j
					}
				}
			}
		}
		return nil
	}
	switch {
	case m[2] == "actions/runs":
		branch, sha := r.URL.Query().Get("branch"), r.URL.Query().Get("head_sha")
		out := []obj{}
		for _, p := range w.PRs {
			if p.Repo != repo || (sha == "" && p.Head != branch) {
				continue
			}
			for _, run := range slices.Backward(p.Runs) {
				if sha != "" && run.SHA != sha {
					continue
				}
				st, c := run.status()
				started := w.Now
				if len(run.Jobs) > 0 && !run.Jobs[0].started().IsZero() {
					started = run.Jobs[0].started()
				}
				out = append(out, obj{"id": run.ID, "name": run.Workflow, "event": "pull_request", "status": st, "conclusion": c,
					"run_number": run.Number, "run_attempt": 1, "head_sha": run.SHA, "created_at": run.Created,
					"html_url": fmt.Sprintf("https://github.com/%s/actions/runs/%d", repo, run.ID), "run_started_at": started, "updated_at": w.Now})
			}
		}
		return ok(obj{"workflow_runs": out})
	case m[3] != "":
		if _, run := find(id(m[3])); run != nil {
			jobs := []obj{}
			for _, j := range run.Jobs {
				st, c := j.status()
				steps := []obj{}
				for i, s := range j.Steps {
					o := obj{"number": i + 1, "name": s.Name, "status": s.Status, "conclusion": nilIfEmpty(s.Conclusion)}
					if !s.Started.IsZero() {
						o["started_at"] = s.Started
						if s.Status == "completed" {
							o["completed_at"] = s.Started.Add(s.Took)
						}
					}
					steps = append(steps, o)
				}
				o := obj{"id": j.ID, "run_id": run.ID, "name": j.Name, "status": st, "conclusion": nilIfEmpty(c), "steps": steps,
					"html_url": fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", repo, run.ID, j.ID)}
				if t := j.started(); !t.IsZero() {
					o["started_at"] = t
				}
				if t := j.completed(); !t.IsZero() {
					o["completed_at"] = t
				}
				jobs = append(jobs, o)
			}
			return ok(obj{"jobs": jobs})
		}
	case m[4] != "":
		if p, run := find(id(m[4])); r.Method == http.MethodPost && run != nil && w.rerunFailed(p, run.ID) {
			return reply(r, 201, "{}")
		}
	case m[5] != "":
		if j := findJob(id(m[5])); j != nil {
			resp := reply(r, 200, j.log())
			resp.Header.Set("Content-Type", "text/plain")
			return resp
		}
	case m[6] != "":
		out := []obj{}
		if p := bySHA(m[6]); p != nil {
			for _, run := range p.Runs { // Actions' own check runs, which the client skips
				for _, j := range run.Jobs {
					st, c := j.status()
					out = append(out, obj{"name": j.Name, "status": st, "conclusion": nilIfEmpty(c), "app": obj{"slug": "github-actions"}})
				}
			}
			for _, e := range p.External {
				st := "completed"
				if e.Conclusion == "" {
					st = "in_progress"
				}
				out = append(out, obj{"name": e.Name, "status": st, "conclusion": nilIfEmpty(e.Conclusion), "output": obj{"title": e.Title},
					"details_url": "https://app.codecov.io/gh/" + repo, "app": obj{"slug": "codecov"}})
			}
		}
		return ok(obj{"check_runs": out})
	case m[7] != "":
		return ok([]obj{})
	case m[8] != "":
		if p, run := find(id(m[8])); run != nil {
			return ok(obj{"id": run.ID, "head_sha": run.SHA, "pull_requests": []obj{{"number": p.Number}}})
		}
	case m[9] != "":
		for _, p := range w.PRs {
			for _, run := range p.Runs {
				for _, j := range run.Jobs {
					if p.Repo == repo && j.ID == id(m[9]) {
						return ok(obj{"id": j.ID, "run_id": run.ID, "head_sha": run.SHA})
					}
				}
			}
		}
	case m[10] != "":
		out := []obj{}
		if p := bySHA(m[10]); p != nil {
			out = append(out, obj{"number": p.Number, "state": strings.ToLower(p.State), "head": obj{"sha": p.sha()}})
		}
		return ok(out)
	}
	return reply(r, 404, `{"message":"Not Found"}`)
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

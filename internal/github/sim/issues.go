package sim

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Issue is an issue on a repository: people file them, search for them,
// 👍 them, and answer them.
type Issue struct {
	ID, Repo, Title, Body string
	Number                int
	Author                User
	State                 string // OPEN or CLOSED
	Labels                []string
	Created               time.Time
	Reactions             map[string][]string
	Timeline              []Event // oldest first
}

// Event is something that happened on an issue, by GitHub's name for it:
// IssueComment, LabeledEvent, ClosedEvent, ReopenedEvent.
type Event struct {
	Kind   string
	Actor  User
	Body   string // a comment's
	Label  string // a label's
	Reason string // why it was closed
	ID     string
	At     time.Time
}

func (i *Issue) url() string { return fmt.Sprintf("https://github.com/%s/issues/%d", i.Repo, i.Number) }

func (i *Issue) comments() int {
	n := 0
	for _, e := range i.Timeline {
		if e.Kind == "IssueComment" {
			n++
		}
	}
	return n
}

// issue finds one by node ID.
func (w *World) issue(id string) *Issue {
	for _, i := range w.Issues {
		if i.ID == id {
			return i
		}
	}
	return nil
}

// IssueNumbered is the issue repo#n, or nil.
func (w *World) IssueNumbered(repo string, n int) *Issue {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, i := range w.Issues {
		if i.Repo == repo && i.Number == n {
			return i
		}
	}
	return nil
}

// Happen has who do something on repo#n, as a maintainer would: kind is an
// Event's, and what is the comment, the label or why it was closed.
func (w *World) Happen(repo string, n int, who, kind, what string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, i := range w.Issues {
		if i.Repo != repo || i.Number != n {
			continue
		}
		e := Event{Kind: kind, Actor: User{Login: who}, At: w.Now, ID: w.id("IE")}
		switch kind {
		case "IssueComment":
			e.Body = what
		case "LabeledEvent":
			e.Label = what
			i.Labels = append(i.Labels, what)
		case "ClosedEvent":
			e.Reason = cmp.Or(what, "COMPLETED")
			i.State = "CLOSED"
		case "ReopenedEvent":
			i.State = "OPEN"
		}
		i.Timeline = append(i.Timeline, e)
	}
}

func (w *World) issueNode(i *Issue) obj {
	return obj{"id": i.ID, "number": i.Number, "title": i.Title, "url": i.url(), "state": i.State, "createdAt": i.Created,
		"author": actor(i.Author), "repository": obj{"nameWithOwner": i.Repo}, "comments": obj{"totalCount": i.comments()},
		"reactions": w.reactionCounts(i.Reactions)}
}

// reactionCounts are reactionGroups with how many left each.
func (w *World) reactionCounts(rs map[string][]string) []obj {
	out := w.reactions(rs)
	for _, g := range out {
		g["reactors"] = obj{"totalCount": len(rs[g["content"].(string)])}
	}
	return out
}

var (
	repoQualifier = regexp.MustCompile(`repo:(\S+)`)
	anyOf         = regexp.MustCompile(`\(([^)]*)\)`)
)

// similar answers the search for issues like a title: the open ones on the
// repository with any of its words in their titles, those with the most
// first.
func (w *World) similar(vars map[string]any) obj {
	q, _ := vars["query"].(string)
	repo := ""
	if m := repoQualifier.FindStringSubmatch(q); m != nil {
		repo = m[1]
	}
	var words []string
	if m := anyOf.FindStringSubmatch(q); m != nil {
		words = strings.Split(m[1], " OR ")
	}
	score := func(i *Issue) (n int) {
		for _, w := range words {
			if strings.Contains(strings.ToLower(i.Title), strings.TrimSpace(strings.ToLower(w))) {
				n++
			}
		}
		return n
	}
	var found []*Issue
	for _, i := range w.Issues {
		if strings.EqualFold(i.Repo, repo) && i.State == "OPEN" && score(i) > 0 {
			found = append(found, i)
		}
	}
	slices.SortStableFunc(found, func(a, b *Issue) int { return cmp.Or(score(b)-score(a), b.Number-a.Number) })
	nodes := []obj{}
	for _, i := range found[:min(5, len(found))] {
		nodes = append(nodes, w.issueNode(i))
	}
	return obj{"search": obj{"nodes": nodes}}
}

// filed answers for issues by ID, with their timelines.
func (w *World) filed(vars map[string]any) obj {
	ids, _ := vars["ids"].([]any)
	nodes := []any{}
	for _, x := range ids {
		id, _ := x.(string)
		i := w.issue(id)
		if i == nil {
			nodes = append(nodes, nil)
			continue
		}
		n := w.issueNode(i)
		var items []obj
		for _, e := range lastN(i.Timeline, 30) {
			it := obj{"__typename": e.Kind, "createdAt": e.At}
			switch e.Kind {
			case "IssueComment":
				it["author"], it["body"], it["url"] = actor(e.Actor), e.Body, i.url()+"#issuecomment-"+e.ID
			case "LabeledEvent":
				it["actor"], it["label"] = actor(e.Actor), obj{"name": e.Label}
			case "ClosedEvent":
				it["actor"], it["stateReason"] = actor(e.Actor), e.Reason
			default:
				it["actor"] = actor(e.Actor)
			}
			items = append(items, it)
		}
		n["timelineItems"] = obj{"nodes": orEmpty(items)}
		nodes = append(nodes, n)
	}
	return obj{"nodes": nodes}
}

var issuesPath = regexp.MustCompile(`/repos/([^/]+/[^/]+)/issues$`)

// fileIssue answers POST /repos/{owner}/{repo}/issues. Like GitHub, it
// leaves the labels off, without a word, for whoever can't triage.
func (w *World) fileIssue(r *http.Request, repo string) *http.Response {
	if r.Method != http.MethodPost {
		return reply(r, 404, `{"message":"Not Found"}`)
	}
	if w.Refuse != "" {
		b, _ := json.Marshal(map[string]string{"message": w.Refuse})
		return reply(r, 403, string(b))
	}
	var in struct {
		Title, Body string
		Labels      []string
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.Title) == "" {
		return reply(r, 422, `{"message":"Validation Failed","errors":[{"resource":"Issue","code":"missing_field","field":"title"}]}`)
	}
	n := 1
	for _, i := range w.Issues {
		if i.Repo == repo {
			n = max(n, i.Number+1)
		}
	}
	i := &Issue{ID: w.id("I"), Repo: repo, Number: n, Title: in.Title, Body: in.Body, Author: w.Viewer, State: "OPEN", Created: w.Now}
	if w.Triage {
		i.Labels = in.Labels
	}
	w.Issues = append(w.Issues, i)
	b, _ := json.Marshal(map[string]any{"node_id": i.ID, "number": i.Number, "title": i.Title, "html_url": i.url(), "state": "open",
		"created_at": i.Created, "user": map[string]string{"login": i.Author.Login}, "labels": i.Labels})
	return reply(r, 201, string(b))
}

// Filed is the issues the viewer has filed on repo, newest first.
func (w *World) Filed(repo string) []Issue {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []Issue
	for _, i := range slices.Backward(w.Issues) {
		if i.Repo == repo && i.Author.Login == w.Viewer.Login {
			out = append(out, *i)
		}
	}
	return out
}

// The project gh-review itself is on: people file feedback here.
const home = "tristanMatthias/gh-review"

// seedIssues files a few issues on gh-review, for the search for one like
// yours to find.
func (w *World) seedIssues() {
	add := func(n int, who User, age time.Duration, title string, ups ...string) {
		w.Issues = append(w.Issues, &Issue{ID: "I_" + strconv.Itoa(n), Repo: home, Number: n, Title: title, Author: who, State: "OPEN",
			Created: w.ago(age), Reactions: map[string][]string{"THUMBS_UP": ups}})
	}
	add(31, mira, 9*d, "Diff jumps back to the top after a refresh", "devon", "sam", "priya")
	add(38, devon, 6*d, "Keep my place in the diff when CI finishes", "mira")
	add(42, sam, 3*d, "Light theme: dim text is hard to read")
	add(45, priya, 2*d, "Show the merge queue position on the card", "sam")
	add(47, mira, 20*h, "Search inside a job's log")
	w.Issues[0].Timeline = []Event{{Kind: "IssueComment", Actor: User{Login: "tristanMatthias"}, Body: "Thanks! I can see it too.", ID: w.id("IE"), At: w.ago(8 * d)}}
}

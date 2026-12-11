package github

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	graphql "github.com/cli/shurcooL-graphql"
)

// Issue is an issue: one a search found, or one you filed.
type Issue struct {
	ID, Repo, Title, URL string
	Number               int
	State                string // OPEN or CLOSED
	Author               string
	Comments             int
	ThumbsUp             int       // how many 👍 it has
	Mine                 Reactions // yours on it
	CreatedAt            time.Time
	Events               []IssueEvent // what's happened on it since, oldest first
}

// Ref is how it's written: "owner/repo#12".
func (i Issue) Ref() string { return fmt.Sprintf("%s#%d", i.Repo, i.Number) }

// IssueEvent is something that happened on an issue: a comment, a label,
// closing it or opening it again.
type IssueEvent struct {
	Kind   EventKind
	Actor  string
	IsBot  bool   // the actor is an app, like a stale-issue bot
	Body   string // a comment's
	Label  string // a label's name
	Reason string // why it was closed: COMPLETED, NOT_PLANNED, DUPLICATE
	URL    string // a comment's
	At     time.Time
}

// EventKind is what kind of thing happened, by GitHub's name for it.
type EventKind string

const (
	EventCommented EventKind = "IssueComment"
	EventLabeled   EventKind = "LabeledEvent"
	EventClosed    EventKind = "ClosedEvent"
	EventReopened  EventKind = "ReopenedEvent"
)

// issueCore is what's shown of an issue anywhere.
type issueCore struct {
	ID         string
	Number     int
	Title      string
	URL        string `graphql:"url"`
	State      string
	CreatedAt  time.Time
	Author     *actor
	Repository struct{ NameWithOwner string }
	Comments   struct{ TotalCount int }
	Reactions  []struct {
		Content          Reaction
		ViewerHasReacted bool
		Reactors         struct{ TotalCount int }
	} `graphql:"reactions: reactionGroups"`
}

// timelineItem is one of the events an issue's timeline is asked for. Each
// kind's fields are in a fragment of their own; Typename says which is
// filled in.
type timelineItem struct {
	Typename string `graphql:"__typename"`
	Comment  struct {
		Author    *actor
		Body      string
		URL       string `graphql:"url"`
		CreatedAt time.Time
	} `graphql:"... on IssueComment"`
	Labeled struct {
		Actor     *actor
		Label     struct{ Name string }
		CreatedAt time.Time
	} `graphql:"... on LabeledEvent"`
	Closed struct {
		Actor       *actor
		StateReason string
		CreatedAt   time.Time
	} `graphql:"... on ClosedEvent"`
	Reopened struct {
		Actor     *actor
		CreatedAt time.Time
	} `graphql:"... on ReopenedEvent"`
}

// events reads each kind of timeline item. Add a row, and its GraphQL type
// to filedIssue's itemTypes, for another.
var events = map[EventKind]func(timelineItem) IssueEvent{
	EventCommented: func(t timelineItem) IssueEvent {
		return IssueEvent{Actor: t.Comment.Author.login(), IsBot: t.Comment.Author.bot(), Body: t.Comment.Body, URL: t.Comment.URL, At: t.Comment.CreatedAt}
	},
	EventLabeled: func(t timelineItem) IssueEvent {
		return IssueEvent{Actor: t.Labeled.Actor.login(), IsBot: t.Labeled.Actor.bot(), Label: t.Labeled.Label.Name, At: t.Labeled.CreatedAt}
	},
	EventClosed: func(t timelineItem) IssueEvent {
		return IssueEvent{Actor: t.Closed.Actor.login(), IsBot: t.Closed.Actor.bot(), Reason: t.Closed.StateReason, At: t.Closed.CreatedAt}
	},
	EventReopened: func(t timelineItem) IssueEvent {
		return IssueEvent{Actor: t.Reopened.Actor.login(), IsBot: t.Reopened.Actor.bot(), At: t.Reopened.CreatedAt}
	},
}

type filedIssue struct {
	issueCore
	Timeline struct {
		Nodes []timelineItem
	} `graphql:"timelineItems(last: 30, itemTypes: [ISSUE_COMMENT, LABELED_EVENT, CLOSED_EVENT, REOPENED_EVENT])"`
}

type similarQuery struct {
	Search struct {
		Nodes []struct {
			Issue issueCore `graphql:"... on Issue"`
		}
	} `graphql:"search(query: $query, type: ISSUE_ADVANCED, first: 5)"`
}

type filedQuery struct {
	Nodes []struct {
		Issue filedIssue `graphql:"... on Issue"`
	} `graphql:"nodes(ids: $ids)"`
}

func (i issueCore) toDomain() Issue {
	out := Issue{ID: i.ID, Repo: i.Repository.NameWithOwner, Number: i.Number, Title: i.Title, URL: i.URL, State: i.State,
		Author: i.Author.login(), Comments: i.Comments.TotalCount, CreatedAt: i.CreatedAt}
	for _, r := range i.Reactions {
		if r.Content == ReactThumbsUp {
			out.ThumbsUp = r.Reactors.TotalCount
		}
		if r.ViewerHasReacted {
			out.Mine = append(out.Mine, r.Content)
		}
	}
	return out
}

// Similar finds open issues on repo whose titles share words with title,
// best match first: what might already be what you're about to file.
func (c *Client) Similar(repo, title string) ([]Issue, error) {
	q := similarSearch(repo, title)
	if q == "" {
		return nil, nil
	}
	var r similarQuery
	if err := c.gql.Query("Similar", &r, map[string]any{"query": graphql.String(q)}); err != nil {
		return nil, err
	}
	var out []Issue
	for _, n := range r.Search.Nodes {
		if n.Issue.ID != "" {
			out = append(out, n.Issue.toDomain())
		}
	}
	return out, nil
}

// SearchWords are the words of a title worth searching for: no little
// ones, no repeats, and not too many.
func SearchWords(title string) []string {
	var out []string
	for _, w := range strings.Fields(strings.ToLower(notWord.ReplaceAllString(title, " "))) {
		w = strings.Trim(w, "@.-")
		if len([]rune(w)) < 3 || common[w] || slices.Contains(out, w) {
			continue
		}
		if out = append(out, w); len(out) == 6 {
			break
		}
	}
	return out
}

// common are words too common to tell one issue from another.
var common = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`the and for but not with when then than this that there these those what which
		who why how can can't cannot could would should does doesn't don't didn't isn't it's its was were are has have had
		from into onto out off you your yours our ours they them their his her she him all any some
		get got just like more most very too also only even still yet again one two now`) {
		common[w] = true
	}
}

// similarSearch is the search for issues like title: open ones on repo
// with any of its words in their titles.
func similarSearch(repo, title string) string {
	words := SearchWords(title)
	if len(words) == 0 {
		return ""
	}
	return fmt.Sprintf("repo:%s is:issue is:open in:title (%s)", repo, strings.Join(words, " OR "))
}

// Filed is the issues with these IDs as they are now, with what's
// happened on them.
func (c *Client) Filed(ids []string) ([]Issue, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	gids := make([]graphql.ID, len(ids))
	for i, id := range ids {
		gids[i] = graphql.ID(id)
	}
	var q filedQuery
	if err := c.gql.Query("Filed", &q, map[string]any{"ids": gids}); err != nil {
		return nil, err
	}
	var out []Issue
	for _, n := range q.Nodes {
		if n.Issue.ID == "" { // deleted, or not an issue
			continue
		}
		is := n.Issue.toDomain()
		for _, t := range n.Issue.Timeline.Nodes {
			if read, ok := events[EventKind(t.Typename)]; ok {
				e := read(t)
				e.Kind = EventKind(t.Typename)
				is.Events = append(is.Events, e)
			}
		}
		out = append(out, is)
	}
	return out, nil
}

// NewIssue is an issue to file.
type NewIssue struct {
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	Labels []string `json:"labels,omitempty"` // GitHub leaves them off, without a word, for whoever can't triage
}

// FileIssue files an issue on repo.
func (c *Client) FileIssue(repo string, in NewIssue) (Issue, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return Issue{}, err
	}
	var got struct {
		NodeID    string    `json:"node_id"`
		Number    int       `json:"number"`
		Title     string    `json:"title"`
		URL       string    `json:"html_url"`
		State     string    `json:"state"`
		CreatedAt time.Time `json:"created_at"`
		User      struct{ Login string }
	}
	if err := c.rest.Post("repos/"+repo+"/issues", bytes.NewReader(b), &got); err != nil {
		return Issue{}, err
	}
	return Issue{ID: got.NodeID, Repo: repo, Number: got.Number, Title: got.Title, URL: got.URL,
		State: strings.ToUpper(got.State), Author: got.User.Login, CreatedAt: got.CreatedAt}, nil
}

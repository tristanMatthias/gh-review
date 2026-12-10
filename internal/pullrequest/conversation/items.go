package conversation

import (
	"cmp"
	"fmt"
	"image/color"
	"path"
	"slices"
	"strings"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

type kind int

const (
	kindDescription kind = iota
	kindComment
	kindReview
	kindThread
)

// kinds is how each kind of timeline entry is labelled.
var kinds = map[kind]ui.Badge{
	kindDescription: {Glyph: "≡", Label: "description", Color: ui.Blue, Emoji: "📄"},
	kindComment:     {Glyph: "❝", Label: "comment", Color: ui.FgDim, Emoji: "💬"},
	kindReview:      {Glyph: "★", Label: "review", Color: ui.Magenta, Emoji: "🔍"},
	kindThread:      {Glyph: "⌗", Label: "thread", Color: ui.Cyan, Emoji: "🧵"},
}

// item is one entry of the conversation: the description, a comment, a
// review, or a review thread.
type item struct {
	key    string
	kind   kind
	at     time.Time
	author string
	body   string
	url    string
	review gh.ReviewState
	thread *gh.Thread
	parent string       // key of the review a thread was started in ("" = top level)
	kids   []*gh.Thread // threads started in this review
	// subject is what 👀 and 👍 go on: the comment or review, or a thread's
	// latest comment. mine is your reactions on it.
	subject string
	mine    gh.Reactions
}

func (it item) text() string {
	if it.thread != nil && len(it.thread.Comments) > 0 {
		return it.thread.Comments[0].Body
	}
	return it.body
}

// active is when the entry last saw activity: a thread's latest reply, or the
// latest reply in any thread of a review.
func (it item) active() time.Time {
	last := it.at
	for _, t := range append(it.kids, it.thread) {
		if t != nil && len(t.Comments) > 0 && t.Comments[len(t.Comments)-1].CreatedAt.After(last) {
			last = t.Comments[len(t.Comments)-1].CreatedAt
		}
	}
	return last
}

func (it item) replies() int {
	if it.thread == nil {
		return 0
	}
	return len(it.thread.Comments) - 1
}

// status is the badge in the STATUS column; ok=false means "nothing to say".
func (it item) status() (ui.Badge, bool) {
	switch {
	case it.thread != nil:
		return threadBadge(*it.thread), true
	case it.kind == kindReview:
		return ui.Lookup(ui.ReviewBadges, it.review), true
	}
	return ui.Badge{}, false
}

// accent is the item's signature colour: its status when it has one (so it
// matches the status emoji), otherwise its kind.
func (it item) accent() color.Color {
	if b, ok := it.status(); ok {
		return b.Color
	}
	return kinds[it.kind].Color
}

func (it item) where() ui.Line {
	if it.thread == nil {
		return ui.L(ui.S("—", ui.Dim))
	}
	t := it.thread
	dir, file := path.Split(t.Path)
	loc := fmt.Sprintf(":%d", t.Line)
	if t.StartLine > 0 && t.StartLine != t.Line {
		loc = fmt.Sprintf(":%d-%d", t.StartLine, t.Line)
	}
	if t.Line == 0 {
		loc = ""
	}
	// file first: when space runs out it's the directory that gets cut
	return ui.L(ui.S(file, ui.FgS(ui.Cyan)), ui.S(loc, ui.FgS(ui.Teal)), ui.S("  "+strings.TrimSuffix(dir, "/"), ui.Dim))
}

// settled entries need no more attention, so they start collapsed: resolved
// threads, and approved or dismissed reviews. Anything still open (an
// unresolved thread, requested changes) or plain discussion stays expanded.
func (it item) settled() bool {
	switch {
	case it.thread != nil:
		return it.thread.IsResolved
	case it.kind == kindReview:
		for _, t := range it.kids {
			if !t.IsResolved {
				return false // an open thread inside keeps its review open
			}
		}
		return settledReviews[it.review] || (it.review == gh.ReviewCommented && len(it.kids) > 0)
	}
	return false
}

// settledReviews are verdicts that need nothing more. A plain "commented"
// review counts as settled once all the threads it started are resolved.
var settledReviews = map[gh.ReviewState]bool{gh.ReviewApproved: true, gh.ReviewDismissed: true}

func (it item) canJump() bool { return it.thread != nil && it.thread.Line > 0 }

func threadBadge(t gh.Thread) ui.Badge {
	switch {
	case t.IsResolved:
		return ui.ResolvedBadge
	case t.IsOutdated:
		return ui.OutdatedBadge
	}
	return ui.OpenThread
}

// filters are the chips above the list. Counts, chips and `f` cycling are
// all derived from this table.
var filters = []struct {
	Title string
	Match func(item) bool
	Shot  string // screenshot of the filter (see ui.Shot)
	Doc   string // what the filter is for, in the docs
	Icon  string // its emoji in the docs
}{
	{"All", func(item) bool { return true }, "", "", ""}, // the PR screen's own shot
	{"Unresolved", func(it item) bool { return it.thread != nil && !it.thread.IsResolved }, "pr-unresolved",
		"Only threads that still need resolving: the to-do list before a pull request can merge. `x` resolves the selected one.", "🟡"},
	{"Threads", func(it item) bool { return it.thread != nil }, "pr-threads",
		"Every review thread, resolved or not, sorted by file and line.", "🧵"},
	{"Comments", func(it item) bool { return it.kind == kindComment || it.kind == kindDescription }, "pr-comments",
		"The description and top-level comments, without review threads.", "💬"},
	{"Reviews", func(it item) bool { return it.kind == kindReview }, "pr-reviews",
		"Submitted reviews, each with its verdict and summary, and the threads it started nested underneath.", "🔍"},
}

func collect(d *gh.Detail) []item {
	if d == nil {
		return nil
	}
	items := []item{{key: "pr", kind: kindDescription, at: d.CreatedAt, author: d.Author, body: d.Body, url: d.URL}}
	for _, c := range d.IssueComments {
		items = append(items, item{key: c.ID, kind: kindComment, at: c.CreatedAt, author: c.Author, body: c.Body, url: c.URL, subject: c.ID, mine: c.Mine})
	}
	// A review is the container for the threads started in it.
	kids := map[string][]*gh.Thread{}
	for i := range d.Threads {
		if t := &d.Threads[i]; t.ReviewID != "" && len(t.Comments) > 0 {
			kids[t.ReviewID] = append(kids[t.ReviewID], t)
		}
	}
	shown := map[string]bool{}
	for _, r := range d.Reviews {
		if r.State == gh.ReviewCommented && strings.TrimSpace(r.Body) == "" && len(kids[r.ID]) == 0 {
			continue // e.g. a reply submitted as a review: it shows inside its thread
		}
		ts := kids[r.ID]
		slices.SortFunc(ts, func(a, b *gh.Thread) int { return cmp.Or(strings.Compare(a.Path, b.Path), a.Line-b.Line) })
		shown[r.ID] = true
		items = append(items, item{key: "review:" + r.ID, kind: kindReview, at: r.CreatedAt, author: r.Author, body: r.Body, review: r.State, kids: ts, url: r.URL, subject: r.ID, mine: r.Mine})
	}
	for i := range d.Threads {
		t := &d.Threads[i]
		if len(t.Comments) == 0 {
			continue
		}
		last := t.Comments[len(t.Comments)-1]
		it := item{key: t.ID, kind: kindThread, at: t.At(), author: t.Comments[0].Author, url: t.Comments[0].URL, thread: t, subject: last.ID, mine: last.Mine}
		if t.ReviewID != "" && shown[t.ReviewID] {
			it.parent = "review:" + t.ReviewID
		}
		items = append(items, it)
	}
	// newest activity first; the description stays pinned on top
	slices.SortStableFunc(items[1:], func(a, b item) int { return b.active().Compare(a.active()) })
	return items
}

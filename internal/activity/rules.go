package activity

import (
	"image/color"
	"regexp"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// context is what the rules need to know beyond the activity itself.
type context struct {
	me       string
	mention  *regexp.Regexp       // matches "@me" as a whole handle
	lastMine map[string]time.Time // scope (thread or PR) → your latest comment there
}

// scope is where a reply to this activity would land: its thread, or the PR's
// top-level conversation.
func scope(a gh.Activity) string {
	if a.Thread != nil {
		return a.Thread.ID
	}
	return a.PR.ID
}

// reason explains why an activity is in front of you. Rules are checked in
// order; the first match wins. Attention marks the ones that want a response.
type reason struct {
	Key, Emoji, Label string
	Color             color.Color
	Attention         bool // wants a response from you
	Match             func(c context, a gh.Activity) bool
}

var reasons = []reason{
	{Key: "mine", Emoji: "🙋", Label: "you wrote", Color: ui.Muted,
		Match: func(c context, a gh.Activity) bool { return a.Author == c.me }},
	{Key: "mention", Emoji: "🔔", Label: "mentioned you", Color: ui.Yellow, Attention: true,
		Match: func(c context, a gh.Activity) bool { return c.mention != nil && c.mention.MatchString(a.Body) }},
	{Key: "reply", Emoji: "📨", Label: "replied to you", Color: ui.Cyan, Attention: true,
		Match: func(c context, a gh.Activity) bool {
			if a.Thread == nil {
				return false
			}
			for _, prev := range a.Thread.Comments[:a.Index] {
				if prev.Author == c.me {
					return true // you're in this thread and someone answered
				}
			}
			return false
		}},
	{Key: "changes", Emoji: "❌", Label: "requested changes", Color: ui.Red, Attention: true,
		Match: func(c context, a gh.Activity) bool {
			return a.Kind == gh.ActReview && a.Review == gh.ReviewChangesRequested && a.PR.Author == c.me
		}},
	{Key: "approved", Emoji: "✅", Label: "approved your PR", Color: ui.Green,
		Match: func(c context, a gh.Activity) bool {
			return a.Kind == gh.ActReview && a.Review == gh.ReviewApproved && a.PR.Author == c.me
		}},
	{Key: "yourpr", Emoji: "📥", Label: "on your PR", Color: ui.Blue, Attention: true,
		Match: func(c context, a gh.Activity) bool { return a.PR.Author == c.me }},
	{Key: "other", Emoji: "  ", Color: ui.FgDim,
		Match: func(context, gh.Activity) bool { return true }},
}

// entry is an activity with everything the feed derives about it.
type entry struct {
	gh.Activity
	why    *reason
	needs  bool // wants a response from you and hasn't had one
	yours  bool // someone else's activity on a PR you wrote
	unread bool
}

func classify(c context, acts []gh.Activity, seen time.Time) []entry {
	out := make([]entry, 0, len(acts))
	for _, a := range acts {
		e := entry{Activity: a, unread: a.At.After(seen), yours: a.PR.Author == c.me && a.Author != c.me}
		for i := range reasons {
			if reasons[i].Match(c, a) {
				e.why = &reasons[i]
				break
			}
		}
		answered := c.lastMine[scope(a)].After(a.At)
		resolved := a.Thread != nil && a.Thread.IsResolved
		e.needs = e.why.Attention && !a.IsBot && !answered && !resolved // bots never wait on you
		out = append(out, e)
	}
	return out
}

func newContext(me string, acts []gh.Activity) context {
	c := context{me: me, lastMine: map[string]time.Time{}}
	if me != "" {
		c.mention = regexp.MustCompile(`(?i)(^|[^\w])@` + regexp.QuoteMeta(me) + `\b`)
	}
	for _, a := range acts {
		if a.Author == me && a.At.After(c.lastMine[scope(a)]) {
			c.lastMine[scope(a)] = a.At
		}
	}
	return c
}

// filters are the chips above the feed; counts and `f` cycling derive from them.
var filters = []struct {
	Title string
	Match func(entry) bool
	Shot  string // screenshot of the filter (see ui.Shot)
	Doc   string // what the filter is for, in the docs
	Icon  string // its emoji in the docs
	// Featured is a one-line pitch for the home page (see ui.Binding).
	Featured string
}{
	{"Needs you", func(e entry) bool { return e.needs }, "activity",
		"What's waiting on a response from you: mentions, replies in threads you're part of, requested changes and new comments on your PRs. Something leaves this list once you reply after it, or its thread is resolved. Bots never wait on you.", "🫵", "One feed of every comment on your PRs, narrowed to what's waiting on a reply from you."},
	{"Mentions", func(e entry) bool { return e.why.Key == "mention" }, "activity-mentions",
		"Comments that mention `@you`.", "🔔", ""},
	{"Your PRs", func(e entry) bool { return e.yours }, "activity-your-prs",
		"Everything other people said on pull requests you opened.", "📥", ""},
	{"Your threads", func(e entry) bool { return e.why.Key == "reply" }, "activity-your-threads",
		"Replies in review threads you've commented in.", "🧵", ""},
	{"By you", func(e entry) bool { return e.why.Key == "mine" }, "activity-by-you",
		"Your own comments and reviews, newest first: handy for finding what you said where.", "🙋", ""},
	{"All", func(entry) bool { return true }, "activity-all",
		"Every comment, review and thread comment across your pull requests.", "📋", ""},
}

// kindEmoji is what the activity is.
func kindEmoji(e entry) string {
	switch e.Kind {
	case gh.ActReview:
		return ui.Lookup(ui.ReviewBadges, e.Review).Emoji
	case gh.ActThread:
		return "🧵"
	}
	return "💬"
}

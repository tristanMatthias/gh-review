package inbox

import (
	"image/color"
	"regexp"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// context is what the rules need to know beyond the inbox itself.
type context struct {
	me       string
	mention  *regexp.Regexp       // matches "@me" as a whole handle
	lastMine map[string]time.Time // scope (thread or PR) → your latest comment there
}

// scope is where a reply to this inbox would land: its thread, or the PR's
// top-level conversation.
func scope(a gh.Inbox) string {
	if a.Thread != nil {
		return a.Thread.ID
	}
	return a.PR.ID
}

// reason explains why an inbox is in front of you. Rules are checked in
// order; the first match wins. Attention marks the ones that want a response.
type reason struct {
	Key, Emoji, Label string
	Color             color.Color
	Attention         bool // wants a response from you
	Match             func(c context, a gh.Inbox) bool
}

var reasons = []reason{
	{Key: "mine", Emoji: "🙋", Label: "you wrote", Color: ui.Muted,
		Match: func(c context, a gh.Inbox) bool { return a.Author == c.me }},
	{Key: "mention", Emoji: "🔔", Label: "mentioned you", Color: ui.Yellow, Attention: true,
		Match: func(c context, a gh.Inbox) bool { return c.mention != nil && c.mention.MatchString(a.Body) }},
	{Key: "reply", Emoji: "📨", Label: "replied to you", Color: ui.Cyan, Attention: true,
		Match: func(c context, a gh.Inbox) bool {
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
		Match: func(c context, a gh.Inbox) bool {
			return a.Kind == gh.ActReview && a.Review == gh.ReviewChangesRequested && a.PR.Author == c.me
		}},
	{Key: "approved", Emoji: "✅", Label: "approved your PR", Color: ui.Green,
		Match: func(c context, a gh.Inbox) bool {
			return a.Kind == gh.ActReview && a.Review == gh.ReviewApproved && a.PR.Author == c.me
		}},
	{Key: "yourpr", Emoji: "📥", Label: "on your PR", Color: ui.Blue, Attention: true,
		Match: func(c context, a gh.Inbox) bool { return a.PR.Author == c.me }},
	{Key: "other", Emoji: "  ", Color: ui.FgDim,
		Match: func(context, gh.Inbox) bool { return true }},
}

func newContext(me string, acts []gh.Inbox) context {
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

// kindEmoji is what the inbox is.
func kindEmoji(a gh.Inbox) string {
	switch a.Kind {
	case gh.ActReview:
		return ui.Lookup(ui.ReviewBadges, a.Review).Emoji
	case gh.ActThread:
		return "🧵"
	}
	return "💬"
}

// why is the first reason that matches.
func why(c context, a gh.Inbox) *reason {
	for i := range reasons {
		if reasons[i].Match(c, a) {
			return &reasons[i]
		}
	}
	return &reasons[len(reasons)-1]
}

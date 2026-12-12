// Package feedback is the box that `!` opens from anywhere: it files a bug,
// an idea or a question as an issue on gh-review itself.
//
// What it's made of is data:
//
//   - Kinds are what you can send, each with its own questions.
//   - Facts are what's sent along with it, and whether each goes always,
//     unless you say not, or only if you say so (see Share). The issue is
//     public, and the pull requests you have open are often not: anything
//     that could name one is left out unless you tick it, and the box shows
//     exactly what will be posted before it's sent.
//   - A Draft is what you've written, kept when you close the box and from
//     one run to the next.
//
// Before you've finished the title it looks for issues like yours, to 👍 one
// instead. If GitHub won't take it, it opens in the browser, filled in. What
// happens on the issues you've filed shows in Updates.
package feedback

import "slices"

// Repo is where feedback goes.
const Repo = "tristanMatthias/gh-review"

// Kind is something you can send.
type Kind struct {
	ID      string // remembered in drafts: never change it
	Icon    string
	Name    string
	For     string // what it's for, in a line, on its card
	Heading string // the box's title while you write one
	Label   string // GitHub's label for it, which only those who triage may set
	Title   string // what to put in the title
	Prompts []Prompt
}

// Prompt is a question a kind asks: a field in the box, and a heading in
// the issue.
type Prompt struct {
	ID       string // what the answer is kept by: never change it
	Ask      string
	Hint     string
	Optional bool
}

// Kinds is everything you can send, in the order they're shown. Add a row
// for another.
var Kinds = []Kind{
	{ID: "bug", Icon: "🐛", Name: "Bug", For: "Something's broken, or not doing what it should", Heading: "Submit a bug", Label: "bug", Title: "What went wrong, in a line",
		Prompts: []Prompt{
			{ID: "happened", Ask: "What happened?", Hint: "What you did, and what it did."},
			{ID: "expected", Ask: "What did you expect?", Hint: "What it should have done instead."},
		}},
	{ID: "idea", Icon: "💡", Name: "Idea", For: "Something gh-review could do, or do better", Heading: "Submit an idea", Label: "enhancement", Title: "Your idea, in a line",
		Prompts: []Prompt{
			{ID: "lets", Ask: "What would it let you do?", Hint: "What you're trying to do, and what's in the way now."},
			{ID: "how", Ask: "How might it work?", Hint: "A key, a screen, a sketch: anything helps.", Optional: true},
		}},
	{ID: "question", Icon: "❓", Name: "Question", For: "How to do something, or why it works as it does", Heading: "Ask a question", Label: "question", Title: "Your question, in a line",
		Prompts: []Prompt{
			{ID: "ask", Ask: "What would you like to know?", Hint: "What you tried, and where you got stuck."},
		}},
	{ID: "other", Icon: "💬", Name: "Other", For: "Anything else you'd like to tell us", Heading: "Send feedback", Title: "What's on your mind, in a line",
		Prompts: []Prompt{
			{ID: "say", Ask: "Tell us more", Hint: "Anything at all."},
		}},
}

// Bug is the kind an error or a crash is reported as.
const Bug = "bug"

// KindOf is the kind with this ID, or the first.
func KindOf(id string) Kind {
	if i := slices.IndexFunc(Kinds, func(k Kind) bool { return k.ID == id }); i >= 0 {
		return Kinds[i]
	}
	return Kinds[0]
}

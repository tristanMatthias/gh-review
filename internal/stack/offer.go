package stack

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// AskMsg asks the app to offer to make a chain of branches a GitHub stack.
// With no stack, it's the one the pull request on screen, or selected, is
// in.
type AskMsg struct {
	From  gh.PullRequest
	Stack Stack
}

// MakeMsg asks the app to make a chain a GitHub stack; MadeMsg is how it
// went.
type (
	MakeMsg struct{ Stack Stack }
	MadeMsg struct {
		Key string // the stack's
		Err error
	}
)

// Offer asks to make a chain of branches a GitHub stack. gh-review sees the
// chain, but GitHub doesn't: on github.com, people see its pull requests
// one by one, and merge them one at a time. ctrl+s makes it one; esc
// doesn't, this time, and n doesn't ever, for these pull requests.
type Offer struct {
	From   gh.PullRequest // the one it came up on
	stack  Stack
	making bool
	err    error
	done   bool
	w, h   int
}

// NewOffer offers to make s a GitHub stack, on from.
func NewOffer(from gh.PullRequest, s Stack) *Offer { return &Offer{From: from, stack: s} }

// Key is the stack's.
func (o *Offer) Key() string { return o.stack.Key }

// Stack is what it offers to make a GitHub stack.
func (o *Offer) Stack() Stack { return o.stack }

func (o *Offer) SetSize(w, h int) { o.w, o.h = w, h }

var offerKeys = ui.Keymap[*Offer]{
	{Key: ui.K.Stack.Make, Help: "make it a GitHub stack", When: func(o *Offer) bool { return !o.making }, Do: func(o *Offer) tea.Cmd {
		o.making, o.err = true, nil
		return ui.Emit(MakeMsg{o.stack})
	}},
	{Key: ui.K.Stack.Later, Help: "not now", When: func(o *Offer) bool { return !o.making }, Do: func(o *Offer) tea.Cmd { o.done = true; return nil }},
	{Key: ui.K.Stack.Never, Help: "don't ask about these again", When: func(o *Offer) bool { return !o.making }, Do: func(o *Offer) tea.Cmd {
		Never(o.stack)
		o.done = true
		return ui.Toast(fmt.Sprintf("you won't be asked about these again: %s in their stack (%s) makes it one", ui.K.Stack.Make.Label(), ui.K.Stack.Show.Label()))
	}},
}

// Update takes a key: done is whether the offer closes.
func (o *Offer) Update(msg tea.KeyPressMsg) (cmd tea.Cmd, done bool) {
	cmd, _ = offerKeys.Handle(o, msg)
	return cmd, o.done
}

// Made is how making it went: done once it has.
func (o *Offer) Made(err error) (done bool) {
	o.making, o.err = false, err
	return err == nil
}

func (o *Offer) View() string {
	box := ui.Modal{Title: ui.L(ui.S("Make it a GitHub stack?", ui.Title)), Right: ui.L(ui.S(o.stack.Name, ui.FgS(ui.Blue).Bold(true))), Edge: ui.Yellow, Width: 110}
	inner := box.Inner(o.w)
	say := func(text string, st lipgloss.Style) {
		for _, l := range ui.Clamp(text, inner, 6) {
			box.Body = append(box.Body, ui.L(ui.S(l, st)).Render(inner, nil))
		}
	}
	say(fmt.Sprintf("%s are a chain of branches, but GitHub doesn't know they're a stack: people see them one by one.", List(o.stack.Members)), ui.Soft)
	box.Body = append(box.Body, "")
	ws := table.Widths(inner - 2)
	for i := len(o.stack.Members) - 1; i >= 0; i-- {
		p := o.stack.Members[i]
		var bg color.Color
		if p.ID == o.From.ID {
			bg = ui.BgRaised
		}
		box.Body = append(box.Body, ui.L(ui.Gap(2)).Render(2, bg)+table.Row(ws, member{pr: p, place: i + 1, here: p.ID == o.From.ID}, bg))
	}
	box.Body = append(box.Body, ui.L(ui.Gap(4), ui.S("└ ", ui.FgS(ui.Border)), ui.S(o.stack.Base, ui.FgS(ui.Teal))).Render(inner, nil), "")
	switch {
	case o.making:
		box.Body = append(box.Body, ui.Busy("making it a stack").Render(inner, nil))
	case o.err != nil:
		ui.ShowsError(o.err.Error())
		say("✗ "+o.err.Error(), ui.FgS(ui.Red))
		box.Keys = []ui.Hint{{Key: ui.K.Stack.Make.Label(), Label: "try again"}, {Key: ui.K.Stack.Later.Label(), Label: "not now"}, {Key: ui.K.App.Feedback.Label(), Label: "report this"}}
	default:
		say("As one, each shows the whole stack, and merging one merges those below it.", ui.Dim)
		box.Keys = []ui.Hint{{Key: ui.K.Stack.Make.Label(), Label: "make it a stack"}, {Key: ui.K.Stack.Later.Label(), Label: "not now"}, {Key: ui.K.Stack.Never.Label(), Label: "don't ask about these again"}}
	}
	return box.Render(o.w)
}

// List is pull requests' numbers, as words: "#418, #419 and #420".
func List(prs []gh.PullRequest) string {
	ns := make([]string, len(prs))
	for i, p := range prs {
		ns[i] = fmt.Sprintf("#%d", p.Number)
	}
	if len(ns) < 2 {
		return strings.Join(ns, "")
	}
	return strings.Join(ns[:len(ns)-1], ", ") + " and " + ns[len(ns)-1]
}

// declined is the chains you've said never to: each its pull requests, as
// "acme/api#418,419,420". One that grows is asked about again.
var declined = state.Setting[[]string]{Key: "declined", File: "stacks.json"}

func said(s Stack) string {
	ns := make([]string, len(s.Members))
	for i, p := range s.Members {
		ns[i] = fmt.Sprint(p.Number)
	}
	return s.Repo + "#" + strings.Join(ns, ",")
}

// Never is that you don't want to be asked about s again.
func Never(s Stack) {
	if !Declined(s) {
		declined.Set(append(declined.Get(nil), said(s)))
	}
}

// Declined is whether you've said not to ask about s.
func Declined(s Stack) bool { return slices.Contains(declined.Get(nil), said(s)) }

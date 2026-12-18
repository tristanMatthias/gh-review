package ui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Key is a key, or the several that do the same thing ("j" and "down").
// A key can be a sequence, its keys separated by spaces ("] c").
type Key []string

func key(ks ...string) Key { return ks }

// Matches is whether msg is one of the keys.
func (k Key) Matches(msg tea.KeyPressMsg) bool { return k.Is(msg.String()) }

// Is is whether s, a key as tea names it, is one of the keys.
func (k Key) Is(s string) bool { return slices.Contains(k, s) }

// Press is the keys to press for it, for screenshots and tests.
func (k Key) Press() []string { return strings.Fields(k[0]) }

// Label is how it's shown: "⏎", "^d", "] c".
func (k Key) Label() string { return PrettyKey(k[0]) }

// Digit is which of 1-9 msg is, from 0, for Tabs.Jump; -1 if none.
func Digit(msg tea.KeyPressMsg) int {
	if s := msg.String(); len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
		return int(s[0] - '1')
	}
	return -1
}

// Global is the keys the app takes on every screen, before the screen
// sees them (unless it's typing).
func Global() []Key {
	return []Key{K.App.Help, K.App.CopyLink, K.App.CopyBranch, K.App.Open, K.App.Describe, K.Stack.Show, K.App.GoTo, K.App.Feedback, K.App.Tour, K.App.Reviews, K.App.Inbox, K.App.Updates, K.App.ForceQuit}
}

// K is every key gh-review uses, by what it does. Bindings refer to keys
// here, never to strings, so a key means the same thing on every page and
// changes in one place.
//
//	{Key: ui.K.PR.Merge, Help: "merge", Do: …}
//	if ui.K.Dialog.Yes.Matches(msg) { … }
var K = struct {
	// App works everywhere.
	App struct{ Help, Quit, ForceQuit, CopyLink, CopyBranch, Open, Describe, GoTo, Feedback, Tour, Back, Reviews, Inbox, Updates Key }
	// Nav moves around lists and panes.
	Nav struct {
		Down, Up, HalfDown, HalfUp, Top, Bottom Key
		Open, Enter, Into, Left, Right, Cancel  Key
		NextGroup, PrevGroup                    Key
	}
	// Tabs switches a page's tabs: next, previous, or 1-9 straight to one.
	Tabs struct{ Next, Prev, Jump Key }
	// Find steps through a search's matches; Pager pages through text.
	Find  struct{ Next, Prev Key }
	Pager struct{ HalfDown Key }
	// Filter cycles filter chips.
	Filter struct{ Next, Prev Key }
	// List acts on a list.
	List struct{ Search, Fold, FoldAll, Refresh Key }
	// Mark is your todo marks: 👀 viewed and done.
	Mark struct{ Viewed, Done, AllDone, ShowDone, PickDown, PickUp Key }
	// Write is comments and replies, and editing anything you can.
	Write struct{ Reply, Comment, Edit, Send, PostNow, Discard Key }
	// PR acts on a pull request.
	PR struct{ Title, Merge, Draft, Submit, Zen, Squash, MergeCommit, Rebase, Approve, RequestChanges, SeeConflicts Key }
	// Stack is a pull request's stack: Show opens it in front of anything,
	// from a pull request or one selected in a list; Up and Down open the
	// one above or below the pull request on screen. Make makes a chain of
	// branches a GitHub stack; asked to, Later and Never say no.
	Stack struct{ Show, Close, Up, Down, Make, Later, Never Key }
	// Reviews is the dashboard's own.
	Reviews struct{ FoldStack Key }
	// Inbox is the list of comments' own.
	Inbox struct{ ByTime Key }
	// Conversation is a pull request's discussion.
	Conversation struct{ Read, ShowInDiff, Close, NextItem, PrevItem Key }
	// Diff is the files changed: panes, files, and vim motions.
	Diff struct {
		Range, FileViewed, HideViewed                  Key
		NextUnviewed, PrevUnviewed, NextFile, PrevFile Key
		Split, Layout, Tree, FoldThread, Command       Key
		WholeFile, Conflicts, ConflictBase             Key
		SearchBack, NextMatch, PrevMatch               Key
		LineStart, LineEnd, BlockUp, BlockDown         Key
		NextHunk, PrevHunk, NextChange, PrevChange     Key
		Center, ScrollTop, ScrollBottom                Key
		LineDown, LineUp, PageDown, PageUp             Key
	}
	// Field is typing into a one-line field: Accept keeps what's typed,
	// Leave goes back to the list keeping it, Erase is backspace.
	Field struct{ Accept, Cancel, Leave, Erase Key }
	// Checks is a pull request's CI.
	Checks struct{ Rerun, CloseLog, Runs Key }
	// Panes moves between a screen's side-by-side panes: Switch flips,
	// Left and Right go to one.
	Panes struct{ Switch, Left, Right Key }
	// Updates is the home screen's cards.
	Updates struct{ Left, Right, Undo, Backdrop, Releases Key }
	// Dialog answers a question; Update the update prompt.
	Dialog struct{ Yes, No Key }
	Update struct{ Upgrade, Skip, Later Key }
	// Feedback is the box ! opens: Next and Prev move between its parts.
	Feedback struct{ Next, Prev, Upvote, Tick, Browser, Discard Key }
	// Showcase turns the pages of what's new.
	Showcase struct{ Next, Prev, Close Key }
	// Help closes the ? overlay.
	Help struct{ Close Key }
}{
	App: struct{ Help, Quit, ForceQuit, CopyLink, CopyBranch, Open, Describe, GoTo, Feedback, Tour, Back, Reviews, Inbox, Updates Key }{
		Help: key("?"), Quit: key("q"), ForceQuit: key("ctrl+c"), CopyLink: key("y"), CopyBranch: key("B"), Open: key("o"), Describe: key("i"), GoTo: key("O"), Feedback: key("!"), Tour: key("ctrl+t"), Back: key("esc", "q"),
		Reviews: key("P"), Inbox: key("I"), Updates: key("U"),
	},
	Nav: struct {
		Down, Up, HalfDown, HalfUp, Top, Bottom Key
		Open, Enter, Into, Left, Right, Cancel  Key
		NextGroup, PrevGroup                    Key
	}{
		Down: key("j", "down"), Up: key("k", "up"), HalfDown: key("ctrl+d", "pgdown"), HalfUp: key("ctrl+u", "pgup"),
		Top: key("g", "home"), Bottom: key("G", "end"),
		Open: key("enter", "l"), Enter: key("enter"), Into: key("enter", "l", "right"),
		Left: key("h", "left"), Right: key("l", "right"), Cancel: key("esc"),
		NextGroup: key("]"), PrevGroup: key("["),
	},
	Tabs:   struct{ Next, Prev, Jump Key }{Next: key("tab"), Prev: key("shift+tab"), Jump: key("1", "2", "3", "4", "5", "6", "7", "8", "9")},
	Find:   struct{ Next, Prev Key }{Next: key("n"), Prev: key("N")},
	Pager:  struct{ HalfDown Key }{HalfDown: key("space", "ctrl+d", "pgdown")},
	Filter: struct{ Next, Prev Key }{Next: key("f"), Prev: key("F")},
	List: struct{ Search, Fold, FoldAll, Refresh Key }{
		Search: key("/"), Fold: key("space"), FoldAll: key("z"), Refresh: key("R"),
	},
	Mark: struct{ Viewed, Done, AllDone, ShowDone, PickDown, PickUp Key }{
		Viewed: key("v"), Done: key("x"), AllDone: key("X"), ShowDone: key("H"), PickDown: key("J", "shift+down"), PickUp: key("K", "shift+up"),
	},
	Write: struct{ Reply, Comment, Edit, Send, PostNow, Discard Key }{Reply: key("r"), Comment: key("c"), Edit: key("e"), Send: key("ctrl+s"), PostNow: key("ctrl+p"), Discard: key("d")},
	PR: struct{ Title, Merge, Draft, Submit, Zen, Squash, MergeCommit, Rebase, Approve, RequestChanges, SeeConflicts Key }{
		Title: key("E"), Merge: key("M"), Draft: key("D"), Submit: key("S"), Zen: key("Z"), Squash: key("ctrl+s"), MergeCommit: key("ctrl+g"), Rebase: key("ctrl+r"),
		Approve: key("ctrl+y"), RequestChanges: key("ctrl+x"), SeeConflicts: key("ctrl+o"),
	},
	Stack: struct{ Show, Close, Up, Down, Make, Later, Never Key }{Show: key("a"), Close: key("esc", "q", "a"), Up: key("ctrl+k"), Down: key("ctrl+j"),
		Make: key("ctrl+s"), Later: key("esc"), Never: key("n")},
	Reviews: struct{ FoldStack Key }{FoldStack: key("space", "l")},
	Inbox:   struct{ ByTime Key }{ByTime: key("T")},
	Conversation: struct{ Read, ShowInDiff, Close, NextItem, PrevItem Key }{
		Read: key("enter"), ShowInDiff: key("d"), Close: key("esc", "h", "left", "q"),
		NextItem: key("n", "J"), PrevItem: key("p", "K"),
	},
	Diff: struct {
		Range, FileViewed, HideViewed                  Key
		NextUnviewed, PrevUnviewed, NextFile, PrevFile Key
		Split, Layout, Tree, FoldThread, Command       Key
		WholeFile, Conflicts, ConflictBase             Key
		SearchBack, NextMatch, PrevMatch               Key
		LineStart, LineEnd, BlockUp, BlockDown         Key
		NextHunk, PrevHunk, NextChange, PrevChange     Key
		Center, ScrollTop, ScrollBottom                Key
		LineDown, LineUp, PageDown, PageUp             Key
	}{
		Range:      key("v", "V"),
		FileViewed: key("m"), HideViewed: key("H"),
		NextUnviewed: key("n"), PrevUnviewed: key("p"), NextFile: key("J"), PrevFile: key("K"),
		Split: key("s"), Layout: key("`"), Tree: key("t"), FoldThread: key("space"), Command: key(":"), WholeFile: key("f"),
		Conflicts: key("C"), ConflictBase: key("b"),

		LineStart: key("0"), LineEnd: key("$"), BlockUp: key("{"), BlockDown: key("}"),
		NextHunk: key("] ]"), PrevHunk: key("[ ["), NextChange: key("] c"), PrevChange: key("[ c"),
		Center: key("z z"), ScrollTop: key("z t"), ScrollBottom: key("z b"),
		LineDown: key("ctrl+e"), LineUp: key("ctrl+y"), PageDown: key("ctrl+f"), PageUp: key("ctrl+b"),
	},
	Field:   struct{ Accept, Cancel, Leave, Erase Key }{Accept: key("enter"), Cancel: key("esc"), Leave: key("enter", "down", "up"), Erase: key("backspace")},
	Checks:  struct{ Rerun, CloseLog, Runs Key }{Rerun: key("ctrl+r"), CloseLog: key("h", "left", "esc", "q"), Runs: key("r")},
	Panes:   struct{ Switch, Left, Right Key }{Switch: key("ctrl+w"), Left: key("ctrl+h"), Right: key("ctrl+l")},
	Updates: struct{ Left, Right, Undo, Backdrop, Releases Key }{Left: key("h", "left"), Right: key("l", "right"), Undo: key("u"), Backdrop: key("w"), Releases: key("v")},
	Dialog:  struct{ Yes, No Key }{Yes: key("y", "enter"), No: key("n", "esc")},
	Update:  struct{ Upgrade, Skip, Later Key }{Upgrade: key("u", "enter"), Skip: key("s"), Later: key("esc", "q", "l")},
	Feedback: struct{ Next, Prev, Upvote, Tick, Browser, Discard Key }{
		Next: key("tab"), Prev: key("shift+tab"), Upvote: key("+"), Tick: key("space"), Browser: key("b"), Discard: key("ctrl+x"),
	},
	Showcase: struct{ Next, Prev, Close Key }{Next: key("enter", "right", "l", "tab", "space"), Prev: key("left", "h", "shift+tab"), Close: key("esc", "q")},
	Help:     struct{ Close Key }{Close: key("?", "esc", "q")},
}

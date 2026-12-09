package ui

import (
	"reflect"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Shot is a state of the app worth a screenshot. Shots are declared next to
// what they show (a key binding's Shot field, a tab's, a filter's), and the
// screenshot tool (internal/tools/docs) walks them all: it opens the
// screen, moves the cursor until Ready, presses Keys, types Type, and
// captures the frame. Before is pressed first, e.g. to reach a pane. Opening a new screen is followed, so its own shots are
// found too.
type Shot struct {
	Name     string      // file name, e.g. "inbox-filter"; unique across the app
	Title    string      // short name of the feature, e.g. "filter"
	Doc      string      // the feature's documentation (markdown)
	KeyLabel string      // the key as shown in help, e.g. "/" or "1-5"
	Pkg      string      // the package declaring it, e.g. "pullrequest/diff": where its docs go
	Before   []string    // pressed first, from the screen's resting state
	Ready    func() bool // nil, or the state Keys need; the cursor moves down until it holds
	Keys     []string    // then pressed
	Type     string      // then typed (a filter, a comment)
	Msg      tea.Msg     // sent instead of keys, for states no key reaches
}

// PkgOf is the package that declares v's type, relative to internal/, e.g.
// "pullrequest/diff". Docs are filed by it, so they mirror the code.
func PkgOf(v any) string {
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	_, rel, _ := strings.Cut(t.PkgPath(), "/internal/")
	return rel
}

// Shooter is a screen (or pane) that declares shots.
type Shooter interface{ Shots() []Shot }

// Prefixed returns shots with keys prepended, for a pane reached through
// its parent (e.g. a tab key).
func Prefixed(shots []Shot, keys ...string) []Shot {
	out := make([]Shot, len(shots))
	for i, s := range shots {
		s.Before = append(append([]string(nil), keys...), s.Before...)
		out[i] = s
	}
	return out
}

// Repeat is key pressed n times.
func Repeat(key string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = key
	}
	return out
}

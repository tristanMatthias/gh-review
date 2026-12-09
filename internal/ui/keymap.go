package ui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Binding declares a key → action. The same table drives dispatch,
// enablement, the footer bar and the ? help overlay: there is no second
// source of truth.
//
//   - Help is the description; bindings without one are aliases (e.g. the
//     "k" half of a "j/k" pair) and stay out of the help.
//   - Label overrides how the keys are shown ("j/k", "1-5").
//   - Hidden keeps it out of the footer bar; it's still in the ? overlay.
//   - A binding with no Do only documents keys handled elsewhere.
//   - Shot names the screenshot of the state this key leads to (see Shot);
//     ShotType is typed after pressing it, e.g. a comment in the composer.
//   - Doc explains the feature for the documentation, which is generated
//     from these tags (see Shot); Help stays the short label.
type Binding[T any] struct {
	Keys     []string
	Help     string
	Label    string
	Hidden   bool
	When     func(T) bool
	Do       func(T) tea.Cmd
	Shot     string
	ShotType string
	Doc      string
}

type Keymap[T any] []Binding[T]

func (k Keymap[T]) Handle(t T, msg tea.KeyPressMsg) (tea.Cmd, bool) {
	key := msg.String()
	for _, b := range k {
		if b.Do != nil && slices.Contains(b.Keys, key) && b.enabled(t) {
			return b.Do(t), true
		}
	}
	return nil, false
}

// Section registers the keymap's documented bindings as one help section.
func (k Keymap[T]) Section(t T, title string) HelpSection {
	s := HelpSection{Title: title}
	for _, b := range k {
		if b.Help == "" {
			continue
		}
		label := b.Label
		if label == "" {
			label = PrettyKey(b.Keys[0])
		}
		s.Items = append(s.Items, HelpItem{Key: label, Desc: b.Help, Bar: !b.Hidden, Off: !b.enabled(t)})
	}
	return s
}

// Shots lists the bindings tagged with a Shot, bound to t.
func (k Keymap[T]) Shots(t T) []Shot {
	var out []Shot
	for _, b := range k {
		if b.Shot == "" {
			continue
		}
		label := b.Label
		if label == "" {
			label = PrettyKey(b.Keys[0])
		}
		s := Shot{Name: b.Shot, Title: b.Help, Doc: b.Doc, KeyLabel: label, Pkg: PkgOf(t),
			Keys: []string{b.Keys[0]}, Type: b.ShotType}
		if b.When != nil {
			s.Ready = func() bool { return b.When(t) }
		}
		out = append(out, s)
	}
	return out
}

func (b Binding[T]) enabled(t T) bool { return b.When == nil || b.When(t) }

var keyGlyphs = map[string]string{
	"up": "↑", "down": "↓", "left": "←", "right": "→", "enter": "⏎",
	"esc": "esc", "tab": "⇥", "shift+tab": "⇤", "space": "space", "pgup": "⇞", "pgdown": "⇟",
}

func PrettyKey(k string) string {
	if g, ok := keyGlyphs[k]; ok {
		return g
	}
	return strings.ReplaceAll(k, "ctrl+", "^")
}

// HelpLine renders as many help items as fit in width.
func HelpLine(items []HelpItem, width int) Line {
	var l Line
	used := 0
	for i, it := range items {
		w := len([]rune(it.Key)) + len([]rune(it.Desc)) + 3
		if used+w > width {
			break
		}
		if i > 0 {
			l = append(l, S(" · ", FgS(Border)))
		}
		l = append(l, S(it.Key, FgS(Blue).Bold(true)), S(" "+it.Desc, Dim))
		used += w
	}
	return l
}

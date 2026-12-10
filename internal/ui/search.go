package ui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// Search is a field that narrows a list as you type: / opens it, enter
// keeps what's typed, esc clears it. Pages bind "/" to Open, send keys to
// Update while it's Typing, and filter with Match.
//
//	if m.search.Typing() { if cmd, changed := m.search.Update(msg); changed { m.apply() } }
type Search struct {
	in    textinput.Model
	label string
}

func NewSearch(label, placeholder string) Search {
	in := TextInput()
	in.Prompt = ""
	in.Placeholder = placeholder
	return Search{in: in, label: label}
}

func (s *Search) Open() tea.Cmd     { s.in.CursorEnd(); return s.in.Focus() }
func (s *Search) Typing() bool      { return s.in.Focused() }
func (s *Search) Query() string     { return s.in.Value() }
func (s *Search) Shown() bool       { return s.Typing() || s.Query() != "" }
func (s *Search) Clear()            { s.in.SetValue(""); s.in.Blur() }
func (s *Search) SetWidth(w int)    { s.in.SetWidth(max(1, w-4)) }
func (s *Search) Set(q string)      { s.in.SetValue(q) }
func (s *Search) Height() int       { return 1 + TextBoxH }
func (s *Search) View(w int) string { return TextBox(s.in.View(), w, s.Typing(), s.label) }

// Update takes a key while typing; changed is whether the query did.
func (s *Search) Update(msg tea.Msg) (cmd tea.Cmd, changed bool) {
	before := s.Query()
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case K.Field.Cancel.Matches(k):
			s.Clear()
			return nil, before != ""
		case K.Field.Leave.Matches(k):
			s.in.Blur()
			return nil, false
		}
	}
	s.in, cmd = s.in.Update(msg)
	return cmd, s.Query() != before
}

// Match is whether any of the fields contains the query, ignoring case.
func (s *Search) Match(fields ...string) bool {
	q := strings.ToLower(s.Query())
	return q == "" || strings.Contains(strings.ToLower(strings.Join(fields, "\x00")), q)
}

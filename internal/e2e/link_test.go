package e2e

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A link pasted on any screen opens its pull request.
func TestPasteLink(t *testing.T) {
	paste := func(s *Session, text string) { s.Send(tea.PasteMsg{Content: text}) }
	for _, keys := range [][]string{nil, {"P"}, {"I"}, {"P", "enter"}, {"P", "enter", "2"}, {"O"}} {
		s := Start(t, t.TempDir())
		s.Press(keys...)
		paste(s, "can someone look at https://github.com/acme/infra/pull/84/files please?")
		s.Contains("acme/infra#84", "Build multi-arch images", "merged")
	}

	s := Start(t, t.TempDir())
	paste(s, "just some text")
	s.Lacks("opening", "couldn't")
	paste(s, "https://github.com/acme/api/pull/99999")
	s.Contains("couldn't open acme/api#99999")
	s.Press("P", "/")
	paste(s, "https://github.com/acme/infra/pull/84") // into the field, not over it
	s.Lacks("Build multi-arch images")
}

func TestOpenLink(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("O")
	s.Type("nonsense")
	s.Press("enter")
	s.Contains("Open a pull request", "that isn't a link to a pull request")
	s.Press("ctrl+u")
	s.Type("acme/api#412")
	s.Press("enter")
	s.Contains("Add rate limiting to public endpoints", "Conversation")
	s.Press("O")
	s.Type("acme/api#412")
	s.Press("enter")
	s.Contains("that's this one")
	s.Press("esc")
	s.Contains("things need you") // it was only opened once
}

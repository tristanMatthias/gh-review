package e2e

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/github/sim"
	"github.com/tristanmatthias/gh-review/internal/ui"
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
	s.Contains("Open a link", "that isn't a link to a pull request")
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

// copies is every link y copies on the way down from where keys lead.
func copies(t *testing.T, down string, n int, keys ...string) []string {
	s := Start(t, t.TempDir())
	var out []string
	ui.Clipboard = func(text string) error {
		if !slices.Contains(out, text) {
			out = append(out, text)
		}
		return nil
	}
	s.Press(keys...)
	for range n {
		s.Press("y", down)
	}
	if len(out) < 2 {
		t.Fatalf("%v copied only %q", keys, out)
	}
	return out
}

// Whatever y copies, pasting it comes back to: y there copies it again.
func TestPasteWhatYouCopied(t *testing.T) {
	for name, links := range map[string][]string{
		"conversation":   copies(t, "j", 14, "P", "enter"),
		"diff":           copies(t, "j", 30, "P", "enter", "2", "J", "J"),
		"whole file":     copies(t, "j", 12, "P", "enter", "2", "J", "J", "f", "g"),
		"checks":         copies(t, "j", 25, "P", "enter", "3", "g"),
		"log":            copies(t, "j", 14, "P", "enter", "3", "enter", "g"),
		"errors":         copies(t, "]", 4, "P", "enter", "3", "enter"),
		"earlier commit": copies(t, "j", 8, "P", "enter", "3", "r", "j", "enter", "g"),
		"inbox":          copies(t, "j", 14, "I"),
	} {
		t.Run(name, func(t *testing.T) {
			for _, link := range links {
				if strings.Contains(link, "codecov.io") { // not ours
					continue
				}
				s := Start(t, t.TempDir())
				var got string
				ui.Clipboard = func(text string) error { got = text; return nil }
				s.Send(tea.PasteMsg{Content: "see " + link + "."})
				s.Press("y")
				if got != link {
					t.Errorf("pasted %s, came to %q", link, got)
				}
			}
		})
	}
}

// On the pull request you're on already, a link only moves you.
func TestPasteOnTheSame(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "enter")
	s.Send(tea.PasteMsg{Content: "https://github.com/acme/api/pull/412/files"})
	s.Contains("file 1/3")
	s.Send(tea.PasteMsg{Content: "https://github.com/acme/api/pull/412#discussion_r99999"})
	s.Contains("that comment isn't here")
	s.Send(tea.PasteMsg{Content: "https://github.com/acme/api/actions/runs/1/job/2?pr=412"})
	s.Contains("that run isn't one of this pull request's latest")
	s.Send(tea.PasteMsg{Content: "https://github.com/acme/api/blob/" + sim.SHA("acme/api", 412) + "/internal/server/routes.go#L2"})
	s.Contains("whole file")
	s.Press("esc")
	s.Contains("Review requested") // it was one screen all along
}

package e2e

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// i reads the description over any screen that's on a pull request.
func TestDescription(t *testing.T) {
	for _, keys := range [][]string{{"P"}, {"P", "enter"}, {"P", "enter", "2"}, {"P", "enter", "3"}, {"P", "enter", "Z"}} {
		s := Start(t, t.TempDir())
		s.Press(keys...)
		was := s.View()
		s.Press("i")
		s.Contains("acme/api#412 · @alex", "Adds a token-bucket limiter", "☑ 100 req/min", "close")
		s.Press("i")
		s.Lacks("acme/api#412 · @alex")
		if len(keys) < 5 && s.View() != was {
			t.Errorf("%v: not back where it was", keys)
		}
	}
	s := Start(t, t.TempDir())
	s.Press("i") // a card
	s.Contains("Removes ~400 lines")
	s.Press("esc", "I", "j", "i") // a comment
	s.Contains("acme/web#240", "Removes ~400 lines")
	s.Press("esc", "P", "j", "i") // a stack's row
	s.Lacks("· @")
}

// Its tasks tick, on the pull request's own screen too.
func TestDescriptionTasks(t *testing.T) {
	s := Start(t, t.TempDir())
	p := s.World.PRs[0]
	want := strings.Replace(p.Body, "[ ] limits", "[x] limits", 1)
	s.Press("P", "enter", "enter") // reading it in the conversation
	s.Contains("2 of 4 done")
	s.Press("i", "]", "]", "]", "space")
	s.Contains("☑ limits per plan", "3 of 4 done")
	if p.Body != want {
		t.Errorf("body = %q", p.Body)
	}
	s.Press("esc") // lets go of the task
	s.Press("esc")
	s.Contains("3 of 4 done")

	s.Press("i", "]")
	p.Body = "Rewritten."
	s.Press("space") // it's gone: put back, though the box has closed
	s.Contains("changed on GitHub")
	s.Press("esc", "esc")
	s.Contains("3 of 4 done")
}

func TestDescriptionMouse(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "i")
	s.Contains("Adds a token-bucket limiter")
	s.Send(tea.MouseClickMsg{X: 0, Y: 1, Button: tea.MouseLeft})
	s.Lacks("Adds a token-bucket limiter")
}

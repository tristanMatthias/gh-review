package e2e

import (
	"testing"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// What you do to a pull request shows everywhere when you go back, without
// a refresh, though GitHub's search still says what it did before.
func TestReviewingUpdatesTheLists(t *testing.T) {
	s := Start(t, t.TempDir())
	s.World.SearchLags = true
	s.Contains("Migrate checkout forms", "9 things need you", "2 to review")
	s.Press("enter") // the first card: acme/web#240, for review
	s.Press(ui.K.PR.Submit.Press()...)
	s.Press(ui.K.PR.Approve.Press()...)
	s.Press("U")
	for s.App.Depth() > 1 {
		s.Press("esc")
	}
	s.Contains("1 to review")
	s.Lacks("@sam asked you")
	s.Press("P", "2")
	s.Lacks("Migrate checkout forms")
	s.Contains("Paginate /v2/orders") // the others are still there
}

func TestMergingUpdatesTheLists(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P")
	s.Contains("Dark mode")
	s.Press(ui.K.App.GoTo.Press()...)
	s.Type("acme/web#233")
	s.Press("enter", "M", "ctrl+s")
	for s.App.Depth() > 1 {
		s.Press("esc")
	}
	s.Lacks("Dark mode")
}

// A reply in a pull request is in the inbox as soon as you look.
func TestCommentingUpdatesTheInbox(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("I", "T")
	s.Press(ui.K.App.GoTo.Press()...)
	s.Type("acme/api#415")
	s.Press("enter", "c")
	s.Type("Checked the SQL")
	s.Press("ctrl+s")
	for s.App.Depth() > 1 {
		s.Press("esc")
	}
	s.Press("H")
	s.Contains("Checked the SQL")
}

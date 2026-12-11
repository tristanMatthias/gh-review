package e2e

import (
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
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

// Pages that show the same things share one download of them.
func TestStartingDownloadsOnce(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Contains("9 things need you")
	if n := s.World.Asked("Reviews"); n != len(gh.Reviews) {
		t.Errorf("the pull requests were asked for %d times, want each of the %d searches once", n, len(gh.Reviews))
	}
	if n := s.World.Asked("Inbox"); n != len(gh.Reviews)-1 {
		t.Errorf("the comments were asked for %d times, want each of the %d searches once", n, len(gh.Reviews)-1)
	}
}

// What's marked in the inbox leaves Updates too, at once. The mention left
// is on a pull request you've no part in, so it isn't in the inbox.
func TestMarkingInTheInboxUpdatesTheCards(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Contains("2 mentions")
	s.Press("I", ui.K.Mark.AllDone.Press()[0], "y", "U")
	s.Contains("1 mentions")
}

// A pull request you've had open is there at once when you come back, even
// with GitHub out of reach, and so are the comments you hadn't sent.
func TestReopeningIsInstant(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P")
	openPR(s, "Paginate")
	s.Press("2")
	s.Press("c")
	if !s.App.Typing() {
		s.Press("j", "c")
	}
	s.Type("Not sent yet")
	s.Press("ctrl+s")
	s.Contains("1 pending")
	s.Press("esc")
	s.World.Down = "no network"
	s.Press("enter")
	s.Contains("1 pending", "Conversation", "@priya")
	s.Press("2")
	s.Contains("Not sent yet")
	if n := s.World.Asked("Diff"); n != 1 {
		t.Errorf("the diff was downloaded %d times", n)
	}
}

// What GitHub won't take goes back to how it was, everywhere, and says why.
func TestRefusedReviewIsUndone(t *testing.T) {
	s := Start(t, t.TempDir())
	s.World.Refuse = "Review cannot be submitted"
	s.Contains("2 to review")
	s.Press("enter")
	s.Press(ui.K.PR.Submit.Press()...)
	s.Press(ui.K.PR.Approve.Press()...)
	s.Contains("Review cannot be submitted")
	for s.App.Depth() > 1 {
		s.Press("esc")
	}
	s.Contains("2 to review")
}

package e2e

import (
	"slices"
	"testing"
)

// All has merged and closed pull requests; the other tabs don't.
func TestReviewsAll(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P")
	s.Lacks("Return 404, not 500")
	s.Press("5")
	s.Contains("Return 404, not 500", "Try Bun for the test suite")
	s.Contains("Rotate the signing keys monthly") // the last page, 71 days back
	s.Contains("All 23")
	s.Press("1")
	s.Lacks("Return 404, not 500")
	openPR(s, "try bun")
	s.Contains("closed", "Try Bun for the test suite", "Conversation")
}

// Filtering asks GitHub, so it finds what isn't loaded yet.
func TestReviewsAllFilter(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "1", "/")
	s.Type("signing")
	s.Press("enter", "5") // typed on another tab
	s.Contains("Rotate the signing keys monthly")
	s.Press("esc")
	s.Contains("Return 404", "Rotate the signing keys monthly")
}

// One that's merged here moves to the history on the next refresh, and
// shows once.
func TestReviewsAllMerged(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "5")
	p := s.World.PRs[slices.IndexFunc(s.World.PRs, func(p *simPR) bool { return p.Number == 233 })]
	p.State = "MERGED"
	s.Press("R")
	s.Contains("◆   acme/web                   233", "Dark mode for the settings page", "All 23")
}

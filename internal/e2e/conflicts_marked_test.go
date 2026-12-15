package e2e

import "testing"

// Conflicting pull requests are marked on the dashboard: in Reviews, and on
// your own on the cards.
func TestConflictsMarked(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P")
	s.Contains("⚠ Bump Postgres to 17")
	s.Lacks("⚠ Dark mode")
	s.Press("U")
	for _, p := range s.World.PRs { // the newest, so its card is first
		if p.Repo == "acme/infra" && p.Number == 88 {
			p.Updated = s.World.Now
		}
	}
	s.Press("R")
	s.Contains("acme/infra#88  pg17  ⚠ conflicts")
	s.Lacks("acme/api#412  rate-limit  ⚠")
}

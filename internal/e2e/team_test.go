package e2e

import (
	"slices"
	"strings"
	"testing"

	"github.com/tristanmatthias/gh-review/internal/github/sim"
)

type simPR = sim.PR

// What your team was asked to review comes after what you were, however
// new it is.
func TestTeamRequestsLast(t *testing.T) {
	s := Start(t, t.TempDir())
	p := s.World.PRs[slices.IndexFunc(s.World.PRs, func(p *simPR) bool { return p.Number == 241 })]
	p.Updated = s.World.Now     // the newest of all
	s.Press("R", "x", "x", "x") // nine cards at most: make room
	v := s.View()
	team, you := strings.Index(v, "asked your team"), strings.LastIndex(v, "asked you ")
	if team < 0 || you < 0 || team < you {
		t.Errorf("the team's is at %d, yours at %d:\n%s", team, you, v)
	}
	s.Contains("TEAM REVIEW REQUESTED", "1 for your team")

	p.ByTeam = false // now by name
	s.Press("R", "g")
	s.Lacks("asked your team")
	if v := s.View(); strings.Index(v, "#241") > strings.Index(v, "CI FAILED") {
		t.Errorf("asked by name, it should come first:\n%s", v)
	}
}

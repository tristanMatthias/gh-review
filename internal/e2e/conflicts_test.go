package e2e

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// goTo opens a pull request by its name: "acme/infra#88".
func goTo(s *Session, ref string) {
	s.Press("O")
	s.Type(ref)
	s.Press("enter")
}

// C shows only the files that conflict with the base branch, each conflict
// with the base branch on the left and the pull request on the right.
func TestConflictsView(t *testing.T) {
	s := Start(t, t.TempDir())
	goTo(s, "acme/infra#88")
	s.Contains("⚠ 3 files conflict")
	s.Press("2")
	s.Contains("README.md", "B db-diagram.png", "⚠ conflicts · C to see")
	s.Press("C")
	s.Contains("⚠ modules/db/main.tf", "2 conflicts", "− main │ + pg17", "file 2/3",
		"⚠ conflict 1 of 2  · main, line 4", "pg17, line 4", `engine_version = "16.6"`, `engine_version = "17.2"`)
	s.Lacks("README.md", "backup_retention_period") // merges cleanly
	s.Press("]", "]")
	s.Contains("⚠ conflict 2 of 2", `name   = "acme-${var.env}-v2"`, `family = "postgres17"`)
	s.Press("c")
	s.Lacks("Comment on") // these lines aren't the diff's

	s.Press("b")
	s.Contains("− base │ + main", "base, line 4", `engine_version = "16.4"`)
	s.Lacks(`engine_version = "17.2"`)
	s.Press("b")
	s.Contains("− base │ + pg17", `engine_version = "17.2"`)
	s.Press("b")
	s.Contains("− main │ + pg17")

	s.Press("J")
	s.Contains("⚠ modules/db/variables.tf", "1 conflict", `default = "db.r6g.xlarge"`, `default = "db.r7g.large"`)
	s.Press("K", "K")
	s.Contains("⚠ docs/db-diagram.png", "changed on main and on pg17: a binary file, which can't be shown")

	s.Press("esc")
	s.Lacks("conflict 1 of 2", "− main │ + pg17")
	s.Contains("README.md", "Files changed")
	s.Press("C")
	s.Contains("⚠ modules/db/main.tf")
	s.Press("C")
	s.Contains("README.md")

	s.Press("1", "C") // from another tab
	s.Contains("⚠ conflict 1 of 2")
}

// Narrow, a conflict is one side above the other, still named.
func TestConflictsNarrow(t *testing.T) {
	s := Start(t, t.TempDir())
	s.W, s.H = 80, 24
	s.Send(tea.WindowSizeMsg{Width: 80, Height: 24})
	goTo(s, "acme/infra#88")
	s.Press("2", "C")
	s.Contains("⚠ conflict 1 of 2   main, line 4 │ pg17, line 4", `-   engine_version = "16.6"`, `+   engine_version = "17.2"`)
}

// Pull requests without conflicts don't have the key, nor look for any.
func TestNoConflicts(t *testing.T) {
	s := Start(t, t.TempDir())
	goTo(s, "acme/api#412")
	s.Press("2", "C")
	s.Lacks("⚠", "conflict 1")
	if n := s.World.Asked("Compare"); n != 0 {
		t.Errorf("compared %d times", n)
	}
}

// M lists the files that conflict, and ctrl+o shows them.
func TestConflictsMerge(t *testing.T) {
	s := Start(t, t.TempDir())
	goTo(s, "acme/infra#88")
	s.Press("M")
	s.Contains("Merge #88 into main", "⚠ 3 files conflict with main:", "modules/db/main.tf  2 conflicts",
		"modules/db/variables.tf  1 conflict", "docs/db-diagram.png  changed on main and on pg17", "^o see the conflicts")
	s.Lacks("there are merge conflicts to resolve first") // it says which
	s.Press("ctrl+o")
	s.Lacks("Merge #88")
	s.Contains("⚠ conflict 1 of 2", "Files changed")
}

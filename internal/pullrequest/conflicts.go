package pullrequest

import (
	"fmt"

	"github.com/tristanmatthias/gh-review/internal/conflicts"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/session"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// mergeListed is how many conflicting files the merge box names.
const mergeListed = 5

// conflictCount is the header's word on the conflicts: how many files,
// once that's known.
func conflictCount(s *session.Session) ui.Seg {
	r := s.Conflicts
	if r == nil || len(r.Files) == 0 && r.More == 0 {
		return ui.ConflictBadge.Long()
	}
	text := "⚠ " + filesConflict(len(r.Files))
	if r.More > 0 {
		text += fmt.Sprintf(", %d more unchecked", r.More)
	}
	return ui.S(text, ui.FgS(ui.ConflictBadge.Color))
}

// conflictLines are what the merge box says of the conflicts: which files,
// and how.
func conflictLines(s *session.Session, w int) []string {
	r, into := s.Conflicts, s.PR.BaseRef
	say := func(l ui.Line) string { return l.Render(w, nil) }
	warn := ui.FgS(ui.ConflictBadge.Color)
	switch {
	case s.ConflictsErr != nil:
		return []string{say(ui.L(ui.S("⚠ it conflicts with "+into+", and the conflicts couldn't be found: "+s.ConflictsErr.Error(), warn)))}
	case r == nil:
		return []string{say(append(ui.L(ui.S("⚠ it conflicts with "+into+"  ", warn)), ui.Busy("finding where")...))}
	case len(r.Files) == 0:
		return []string{say(ui.L(ui.S("⚠ GitHub says it conflicts with "+into+", but no lines do", warn)))}
	}
	out := []string{say(ui.L(ui.S(fmt.Sprintf("⚠ %s with %s:", filesConflict(len(r.Files)), into), warn)))}
	for _, f := range r.Files[:min(len(r.Files), mergeListed)] {
		how := ui.Plural(len(f.Hunks), "conflict")
		if f.Kind != conflicts.Lines {
			how = f.Kind.Why(r.Ours, r.Theirs)
		}
		out = append(out, say(ui.L(ui.S("  "+f.Path, ui.FgS(ui.Cyan)), ui.S("  "+how, ui.Dim))))
	}
	if more := len(r.Files) - mergeListed + r.More; more > 0 {
		out = append(out, say(ui.L(ui.S(fmt.Sprintf("  …and %d more", more), ui.Dim))))
	}
	return out
}

// filesConflict is "1 file conflicts", "3 files conflict".
func filesConflict(n int) string {
	return ui.Plural(n, "file") + map[bool]string{true: " conflicts", false: " conflict"}[n == 1]
}

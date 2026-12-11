package whatsnew

import (
	"time"

	"github.com/tristanmatthias/gh-review/internal/github/sim"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Features is everything there is to tell people about, newest first. To
// announce one, add it here: that's all.
var Features = []Feature{
	{
		ID: "reviewers", At: "pullrequest", Icon: "👀",
		Title: "See who has reviewed",
		Text:  "Everyone's answer is at the top of the pull request: `✗` wants changes, `✓` approved, `↻` approved before your last push, `◌` still to come.",
		Clip: Clip{On: "acme/api#412", Show: "pr-header", Steps: []Step{
			{Hold: 1600 * time.Millisecond},
			{Say: "Priya approves", World: func(w *sim.World) { w.Review("acme/api#412", "priya", "APPROVED") }},
			{Say: "Devon has a comment", World: func(w *sim.World) { w.Review("acme/api#412", "devon", "COMMENTED") }},
			{Say: "Mira's happy now", World: func(w *sim.World) { w.Review("acme/api#412", "mira", "APPROVED") }, Hold: 2600 * time.Millisecond},
		}},
	},
	{
		ID: "merge-box", At: "pullrequest", Icon: "🌊",
		Title: "Watch it merge",
		Text:  "`M` merges without leaving the box. If GitHub says no, you get everything it said, and can try again.",
		Clip: Clip{On: "acme/api#418", Show: "composer", Trim: Trim{Top: 5, Right: 2, Bottom: 3, Left: 2},
			Before: []Step{{Key: ui.K.PR.Merge}},
			Steps:  []Step{{Key: ui.K.Write.Send, Say: "merge", Busy: 4 * time.Second, Hold: 1800 * time.Millisecond}}},
	},
	{
		ID: "space-folds", At: "pullrequest", Icon: "☑️",
		Title: "Space ticks and folds",
		Text:  "`space` ticks a task and opens or closes a section, everywhere. `enter` only ever opens things.",
		Clip: Clip{On: "acme/api#412", Show: "description", Height: 24, Trim: Trim{Top: 5, Right: 2, Bottom: 4, Left: 2},
			Before: []Step{{Key: ui.K.App.Describe}, {Key: ui.K.Nav.NextGroup}, {Key: ui.K.Nav.NextGroup}},
			Steps: []Step{
				{Key: ui.K.Nav.NextGroup, Say: "the next task"},
				{Key: ui.K.List.Fold, Say: "tick it"},
				{Key: ui.K.Nav.NextGroup, Say: "the next section"},
				{Key: ui.K.List.Fold, Say: "open it", Hold: 2200 * time.Millisecond},
			}},
	},
}

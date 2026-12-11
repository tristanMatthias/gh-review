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
		ID: "reviewers", In: "v0.13.2", PR: 48, At: "pullrequest", Icon: "👀",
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
		ID: "merge-box", In: "v0.13.2", PR: 46, At: "pullrequest", Icon: "🌊",
		Title: "Watch it merge",
		Text:  "`M` merges without leaving the box. If GitHub says no, you get everything it said, and can try again.",
		Clip: Clip{On: "acme/api#418", Show: "composer", Trim: Trim{Top: 5, Right: 2, Bottom: 3, Left: 2},
			Before: []Step{{Key: ui.K.PR.Merge}},
			Steps:  []Step{{Key: ui.K.Write.Send, Say: "merge", Busy: 4 * time.Second, Hold: 1800 * time.Millisecond}}},
	},
	{
		ID: "space-folds", In: "v0.13.2", PR: 47, At: "pullrequest", Icon: "☑️",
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
	{
		ID: "backdrops", In: "v0.13.2", PR: 42, At: "updates", Icon: "🏞️",
		Title: "Pick your view",
		Text:  "`w` changes what moves behind your updates: rain, the aurora, a coral reef, a campfire and more. Auto follows the time of day.",
		Clip: Clip{Show: "backdrop", Height: 17, Every: 120 * time.Millisecond,
			Before: []Step{{Key: ui.K.Updates.Backdrop}, {Key: ui.K.Nav.Down}},
			Steps: []Step{
				{Key: ui.K.Nav.Down, Say: "rain", Hold: 1800 * time.Millisecond},
				{Key: ui.K.Nav.Down, Say: "the aurora", Hold: 1800 * time.Millisecond},
				{Key: ui.K.Nav.Down, Say: "a coral reef", Hold: 1800 * time.Millisecond},
			}},
	},
}

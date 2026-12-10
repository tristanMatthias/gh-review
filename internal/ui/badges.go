package ui

import (
	"image/color"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// Badge is the visual vocabulary for a status value.
type Badge struct {
	Glyph, Label string
	Color        color.Color
	Emoji        string // optional, for emoji-first layouts
}

func (b Badge) Seg() Seg  { return S(b.Glyph, FgS(b.Color)) }
func (b Badge) Long() Seg { return S(b.Glyph+" "+b.Label, FgS(b.Color)) }
func (b Badge) Pill() Seg {
	return S(" "+b.Glyph+" "+b.Label+" ", FgS(Bg).Background(b.Color).Bold(true))
}
func (b Badge) String() string { return b.Long().Style.Render(b.Long().Text) }

// Status tables: every enum the UI shows is described here, once.
var (
	CheckBadges = map[gh.CheckState]Badge{
		gh.ChecksSuccess:  {"✓", "passing", Green, "✅"},
		gh.ChecksFailure:  {"✗", "failing", Red, "❌"},
		gh.ChecksError:    {"✗", "error", Red, "❌"},
		gh.ChecksPending:  {"●", "running", Yellow, "⏳"},
		gh.ChecksExpected: {"◌", "expected", Yellow, "⏳"},
		gh.ChecksNone:     {"·", "no checks", Muted, "⚪"},
	}
	// OutcomeBadges is a check, job or step's result. Running is drawn
	// as a Spinner instead of its glyph (see OutcomeSeg).
	OutcomeBadges = map[gh.Outcome]Badge{
		gh.OutcomeSuccess:   {"✓", "passed", Green, "✅"},
		gh.OutcomeFailure:   {"✗", "failed", Red, "❌"},
		gh.OutcomeRunning:   {"●", "running", Yellow, "⏳"},
		gh.OutcomeQueued:    {"○", "queued", Muted, "🕒"},
		gh.OutcomeCancelled: {"⊘", "cancelled", Muted, "🚫"},
		gh.OutcomeSkipped:   {"–", "skipped", Muted, "⏭️"},
	}
	DecisionBadges = map[gh.ReviewDecision]Badge{
		gh.DecisionApproved:         {"✓", "approved", Green, "✅"},
		gh.DecisionChangesRequested: {"✗", "changes", Red, "❌"},
		gh.DecisionReviewRequired:   {"◌", "review", Yellow, "👀"},
		gh.DecisionNone:             {"·", "—", Muted, "⚪"},
	}
	ReviewBadges = map[gh.ReviewState]Badge{
		gh.ReviewApproved:         {"✓", "approved", Green, "✅"},
		gh.ReviewChangesRequested: {"✗", "requested changes", Red, "❌"},
		gh.ReviewCommented:        {"●", "reviewed", Blue, "💭"},
		gh.ReviewDismissed:        {"⊘", "dismissed", Muted, "🚫"},
	}
	StateBadges = map[gh.PRState]Badge{
		gh.StateOpen:   {"●", "open", Green, "🟢"},
		gh.StateMerged: {"◆", "merged", Magenta, "🟣"},
		gh.StateClosed: {"✕", "closed", Red, "🔴"},
	}
	DraftBadge    = Badge{"◇", "draft", Muted, "📝"}
	ConflictBadge = Badge{"⚠", "conflicts", Orange, "💥"}
	ResolvedBadge = Badge{"✓", "resolved", Green, "✅"}
	OpenThread    = Badge{"●", "unresolved", Yellow, "🟡"}
	OutdatedBadge = Badge{"↺", "outdated", Muted, "💤"}
	PendingBadge  = Badge{"✎", "pending", Yellow, "📌"}
	FallbackBadge = Badge{"?", "unknown", Muted, "❔"}
)

// Lookup reads a status table with a safe fallback.
func Lookup[K comparable](table map[K]Badge, k K) Badge {
	if b, ok := table[k]; ok {
		return b
	}
	return FallbackBadge
}

// OutcomeSeg is an outcome's glyph, turning while it's running.
func OutcomeSeg(o gh.Outcome) Seg {
	if o == gh.OutcomeRunning {
		return Spinner(Yellow)
	}
	return Lookup(OutcomeBadges, o).Seg()
}

// PRBadge folds draft into the lifecycle state.
func PRBadge(pr gh.PullRequest) Badge {
	if pr.IsDraft && pr.State == gh.StateOpen {
		return DraftBadge
	}
	return Lookup(StateBadges, pr.State)
}

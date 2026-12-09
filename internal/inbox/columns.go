package inbox

import (
	"fmt"
	"image/color"

	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Column declares one dashboard column: how it shows a pull request, and how
// it summarises a stack of them on the stack's header row. Width 0 means
// "flex": it takes the space left over by the fixed columns. Tree marks the
// column that carries the nesting glyphs. Layout, the header row and every
// cell are derived from this table.
type Column struct {
	Title string
	Width int
	Align lipgloss.Position
	Tree  bool
	Cell  func(gh.PullRequest) ui.Line
	Stack func(*Stack) ui.Line
}

var columns = []Column{
	{Title: "", Width: 2,
		Cell: func(p gh.PullRequest) ui.Line { return ui.L(ui.PRBadge(p).Seg()) },
		Stack: func(s *Stack) ui.Line {
			return ui.L(ui.S(map[bool]string{true: "▸", false: "▾"}[s.Folded], ui.FgS(ui.Blue).Bold(true)))
		}},
	{Title: "REPO", Width: 22,
		Cell:  func(p gh.PullRequest) ui.Line { return ui.L(ui.S(p.Repo, ui.Dim)) },
		Stack: func(s *Stack) ui.Line { return ui.L(ui.S(s.Repo, ui.Dim)) }},
	{Title: "#", Width: 6, Align: lipgloss.Right,
		Cell: func(p gh.PullRequest) ui.Line { return ui.L(ui.S(fmt.Sprintf("%d", p.Number), ui.FgS(ui.Cyan))) }},
	{Title: "TITLE", Tree: true,
		Cell: func(p gh.PullRequest) ui.Line {
			st := ui.Plain
			if p.IsDraft {
				st = ui.Soft.Italic(true)
			}
			return ui.L(ui.S(p.Title, st))
		},
		Stack: func(s *Stack) ui.Line {
			return ui.L(ui.S("≡ ", ui.FgS(ui.Blue)), ui.S(s.Name, ui.FgS(ui.Blue).Bold(true)),
				ui.S(fmt.Sprintf("  %d PRs onto ", len(s.Members)), ui.Dim), ui.S(s.Base, ui.FgS(ui.Teal)))
		}},
	{Title: "AUTHOR", Width: 14,
		Cell: func(p gh.PullRequest) ui.Line { return ui.L(ui.S("@"+p.Author, ui.FgS(ui.Magenta))) },
		Stack: func(s *Stack) ui.Line {
			if n := count(s.Members, func(p gh.PullRequest) bool { return p.Author != s.Members[0].Author }); n > 0 {
				return ui.L(ui.S("several", ui.FgS(ui.Magenta)))
			}
			return ui.L(ui.S("@"+s.Members[0].Author, ui.FgS(ui.Magenta)))
		}},
	{Title: "CI", Width: 11,
		Cell:  func(p gh.PullRequest) ui.Line { return ui.L(ui.Lookup(ui.CheckBadges, p.Checks).Long()) },
		Stack: func(s *Stack) ui.Line { return ui.L(ui.Lookup(ui.CheckBadges, worstChecks(s.Members)).Long()) }},
	{Title: "REVIEW", Width: 11,
		Cell: func(p gh.PullRequest) ui.Line { return ui.L(ui.Lookup(ui.DecisionBadges, p.Decision).Long()) },
		Stack: func(s *Stack) ui.Line {
			is := func(d gh.ReviewDecision) func(gh.PullRequest) bool {
				return func(p gh.PullRequest) bool { return p.Decision == d }
			}
			approved, changes := count(s.Members, is(gh.DecisionApproved)), count(s.Members, is(gh.DecisionChangesRequested))
			l := ui.L(ui.S(fmt.Sprintf("✓ %d/%d", approved, len(s.Members)), ui.FgS(map[bool]color.Color{true: ui.Green, false: ui.Muted}[approved == len(s.Members)])))
			if changes > 0 {
				l = append(l, ui.S(fmt.Sprintf(" ✗%d", changes), ui.FgS(ui.Red)))
			}
			return l
		}},
	{Title: "THREADS", Width: 8, Cell: threadsCell,
		Stack: func(s *Stack) ui.Line {
			return threadsCell(gh.PullRequest{
				ThreadCount: sum(s.Members, func(p gh.PullRequest) int { return p.ThreadCount }),
				Unresolved:  sum(s.Members, func(p gh.PullRequest) int { return p.Unresolved }),
			})
		}},
	{Title: "CHANGES", Width: 13,
		Cell: func(p gh.PullRequest) ui.Line { return changesCell(p.Additions, p.Deletions) },
		Stack: func(s *Stack) ui.Line {
			return changesCell(sum(s.Members, func(p gh.PullRequest) int { return p.Additions }), sum(s.Members, func(p gh.PullRequest) int { return p.Deletions }))
		}},
	{Title: "AGE", Width: 4, Align: lipgloss.Right,
		Cell:  func(p gh.PullRequest) ui.Line { return ui.L(ui.S(ui.Ago(p.UpdatedAt), ui.Dim)) },
		Stack: func(s *Stack) ui.Line { return ui.L(ui.S(ui.Ago(s.Updated()), ui.Dim)) }},
}

func changesCell(add, del int) ui.Line {
	return ui.L(ui.S(fmt.Sprintf("+%d", add), ui.FgS(ui.Green)), ui.S(" ", ui.Dim), ui.S(fmt.Sprintf("-%d", del), ui.FgS(ui.Red)))
}

// treeGlyph prefixes nested rows so a stack reads bottom → top.
func treeGlyph(e entry) ui.Seg {
	if e.last {
		return ui.S("└─ ", ui.FgS(ui.Border))
	}
	return ui.S("├─ ", ui.FgS(ui.Border))
}

func threadsCell(p gh.PullRequest) ui.Line {
	switch {
	case p.ThreadCount == 0:
		return ui.L(ui.S("·", ui.Dim))
	case p.Unresolved == 0:
		return ui.L(ui.S(fmt.Sprintf("✓ %d", p.ThreadCount), ui.FgS(ui.Green)))
	default:
		return ui.L(ui.S(fmt.Sprintf("● %d", p.Unresolved), ui.FgS(ui.Yellow)), ui.S(fmt.Sprintf("/%d", p.ThreadCount), ui.Dim))
	}
}

// widths resolves fixed + flex widths for the available space, dropping
// low-priority columns (from the right of the fixed set) when it's tight.
func widths(total int) []int {
	const gap = 2
	out := make([]int, len(columns))
	used := 0
	for i, c := range columns {
		out[i] = c.Width
		used += c.Width + gap
	}
	// Shed low-value columns when narrow; keep a usable title.
	for _, drop := range []string{"AUTHOR", "CHANGES", "REPO", "AGE"} {
		if total-used >= 36 {
			break
		}
		for i, c := range columns {
			if c.Title == drop && out[i] > 0 {
				used -= out[i] + gap
				out[i] = -1
			}
		}
	}
	for i, c := range columns {
		if c.Width == 0 {
			out[i] = max(8, total-used)
		}
	}
	return out
}

// Tab is a dashboard filter. Counts and the tab bar derive from this table.
type Tab struct {
	Title string
	Match func(gh.PullRequest) bool
	Shot  string // screenshot of the tab (see ui.Shot)
	Doc   string // what the tab is for, in the docs
	Icon  string // its emoji in the docs
}

var tabs = []Tab{
	{"Mine", func(p gh.PullRequest) bool { return p.Roles.Has(gh.RoleAuthor) }, "inbox",
		"Pull requests you opened, including drafts. Start here to see what's blocked on you: failing CI, requested changes, unresolved threads.", "🙋"},
	{"Review requested", func(p gh.PullRequest) bool { return p.Roles.Has(gh.RoleReviewer) }, "inbox-review-requested",
		"Pull requests waiting on your review. Once you submit a review, the PR leaves this tab on the next refresh.", "👀"},
	{"Involved", func(p gh.PullRequest) bool { return p.Roles.Has(gh.RoleInvolved) }, "inbox-involved",
		"Other people's pull requests you've commented on, were mentioned in, or are assigned to.", "🤝"},
	{"Needs attention", func(p gh.PullRequest) bool {
		return p.Roles.Has(gh.RoleAuthor) && (p.Unresolved > 0 || p.Checks == gh.ChecksFailure || p.Decision == gh.DecisionChangesRequested)
	}, "inbox-needs-attention",
		"Your pull requests that need you to act: CI is failing, a reviewer requested changes, or threads are still unresolved.", "🚨"},
	{"All", func(gh.PullRequest) bool { return true }, "inbox-all",
		"Everything from the other tabs in one list.", "📋"},
}

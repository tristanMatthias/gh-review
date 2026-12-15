package reviews

import (
	"fmt"
	"image/color"

	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/stack"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// column declares one dashboard column: how it shows a pull request, and
// how it summarises a stack of them on the stack's header row. Width 0 is
// flex; tree marks the column that carries the nesting glyphs. Columns
// shed from narrow screens in shed order.
type column struct {
	Title string
	Width int
	Align lipgloss.Position
	Shed  int
	Tree  bool
	Cell  func(gh.PullRequest) ui.Line
	Stack func(*Stack) ui.Line
}

// table is the reviews's columns as a ui.Table of rows.
var table = func() ui.Table[entry] {
	var t ui.Table[entry]
	for _, c := range columns {
		t.Columns = append(t.Columns, ui.Column[entry]{Title: c.Title, Width: c.Width, Align: c.Align, Shed: c.Shed, Cell: func(e entry) ui.Line {
			switch {
			case e.header() && c.Stack == nil:
				return nil
			case e.header():
				return c.Stack(e.stack)
			case e.nested() && c.Tree:
				return append(ui.TreeGuide(1, nil, e.last, true), c.Cell(*e.pr)...)
			}
			return c.Cell(*e.pr)
		}})
	}
	return t
}()

var columns = []column{
	{Title: "", Width: 2,
		Cell: func(p gh.PullRequest) ui.Line { return ui.L(ui.PRBadge(p).Seg()) },
		Stack: func(s *Stack) ui.Line {
			return ui.L(ui.S(map[bool]string{true: "▸", false: "▾"}[s.Folded], ui.FgS(ui.Blue).Bold(true)))
		}},
	{Title: "REPO", Width: 22, Shed: 3,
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
			if p.Mergeable == gh.MergeableConflict && p.State == gh.StateOpen {
				return ui.L(ui.ConflictBadge.Seg(), ui.S(" "+p.Title, st))
			}
			return ui.L(ui.S(p.Title, st))
		},
		Stack: func(s *Stack) ui.Line {
			return ui.L(ui.S("≡ ", ui.FgS(ui.Blue)), ui.S(s.Name, ui.FgS(ui.Blue).Bold(true)),
				ui.S(fmt.Sprintf("  %d PRs onto ", len(s.Members)), ui.Dim), ui.S(s.Base, ui.FgS(ui.Teal)))
		}},
	{Title: "AUTHOR", Width: 14, Shed: 1,
		Cell: func(p gh.PullRequest) ui.Line { return ui.L(ui.User(p.Author)) },
		Stack: func(s *Stack) ui.Line {
			if n := count(s.Members, func(p gh.PullRequest) bool { return p.Author != s.Members[0].Author }); n > 0 {
				return ui.L(ui.S("several", ui.FgS(ui.Magenta)))
			}
			return ui.L(ui.User(s.Members[0].Author))
		}},
	{Title: "CI", Width: 11,
		Cell:  func(p gh.PullRequest) ui.Line { return ui.L(ui.Lookup(ui.CheckBadges, p.Checks).Long()) },
		Stack: func(s *Stack) ui.Line { return ui.L(ui.Lookup(ui.CheckBadges, stack.WorstChecks(s.Members)).Long()) }},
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
	{Title: "CHANGES", Width: 13, Shed: 2,
		Cell: func(p gh.PullRequest) ui.Line { return changesCell(p.Additions, p.Deletions) },
		Stack: func(s *Stack) ui.Line {
			return changesCell(sum(s.Members, func(p gh.PullRequest) int { return p.Additions }), sum(s.Members, func(p gh.PullRequest) int { return p.Deletions }))
		}},
	{Title: "AGE", Width: 4, Align: lipgloss.Right, Shed: 4,
		Cell:  func(p gh.PullRequest) ui.Line { return ui.Age(p.UpdatedAt) },
		Stack: func(s *Stack) ui.Line { return ui.Age(s.Updated()) }},
}

func changesCell(add, del int) ui.Line {
	return ui.Diffstat(add, del)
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

// Tab is a dashboard filter. Counts and the tab bar derive from this table.
type Tab struct {
	Title string
	Match func(gh.PullRequest) bool
	Shot  string // screenshot of the tab (see ui.Shot)
	Doc   string // what the tab is for, in the docs
	Icon  string // its emoji in the docs
}

var tabs = []Tab{
	{"Mine", func(p gh.PullRequest) bool { return p.Roles.Has(gh.RoleAuthor) }, "reviews",
		"Pull requests you opened, including drafts. Start here to see what's blocked on you: failing CI, requested changes, unresolved threads.", "🙋"},
	{"Review requested", func(p gh.PullRequest) bool { return p.Roles.Has(gh.RoleReviewer) }, "reviews-review-requested",
		"Pull requests waiting on your review. Once you submit a review, the PR leaves this tab on the next refresh.", "👀"},
	{"Involved", func(p gh.PullRequest) bool { return p.Roles.Has(gh.RoleInvolved) }, "reviews-involved",
		"Other people's pull requests you've commented on, were mentioned in, or are assigned to.", "🤝"},
	{"Needs attention", func(p gh.PullRequest) bool {
		return p.Roles.Has(gh.RoleAuthor) && (p.Unresolved > 0 || p.Checks == gh.ChecksFailure || p.Decision == gh.DecisionChangesRequested)
	}, "reviews-needs-attention",
		"Your pull requests that need you to act: CI is failing, a reviewer requested changes, or threads are still unresolved.", "🚨"},
	{"All", func(gh.PullRequest) bool { return true }, "reviews-all",
		"Every pull request you wrote, reviewed, commented on or were mentioned in, whatever its state: merged (`◆`) and closed (`✕`) ones too, the latest first. Older ones load as you go down the list, and filtering looks through all of them on GitHub, by words in the title or `@author`.", "📋"},
}

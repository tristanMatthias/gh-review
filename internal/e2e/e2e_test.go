package e2e

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/github/sim"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// TestEveryShot performs every state the app declares (see ui.Shot): each
// must be reachable from launch, change what's on screen, and have a unique
// name. A renamed key, a broken screen or a stale tag fails here.
func TestEveryShot(t *testing.T) {
	// a screen's resting shot shows what was already there
	resting := map[string]bool{"updates": true, "reviews": true, "inbox": true}
	var names []string
	Crawl(t, func(v Visit) {
		names = append(names, v.Name)
		if last := v.Frames[len(v.Frames)-1].View; last != v.Session.App.Model.View().Content {
			t.Errorf("shot %s: its screenshot (the last frame) isn't the state it ends in", v.Name)
		}
		if !resting[v.Name] && !v.Auto && v.Session.View() == v.Before {
			t.Errorf("shot %s: pressing %v changed nothing on screen", v.Name, v.Keys)
		}
	})
	if len(names) < 30 {
		t.Errorf("only %d shots found: %v", len(names), names)
	}
	sorted := slices.Sorted(slices.Values(names))
	if len(slices.Compact(slices.Clone(sorted))) != len(sorted) {
		t.Errorf("duplicate shot names: %v", sorted)
	}
	for _, want := range []string{"updates", "reviews", "inbox", "pr", "pr-files", "pr-submit-review", "help", "update-available"} {
		if !slices.Contains(names, want) {
			t.Errorf("shot %s missing", want)
		}
	}
}

// openPR filters the reviews's All tab to one PR and opens it.
func openPR(s *Session, title string) {
	s.Press("5", "/")
	s.Type(title)
	s.Press("enter", "enter")
}

// Approving a review request takes the PR out of "Review requested".
func TestApproveReviewRequest(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P") // Reviews
	s.Contains("Review requested 3")
	openPR(s, "Paginate")
	s.Contains("Paginate /v2/orders with cursors", "Conversation")
	s.Press("S")
	s.Type("Nice, the cursor format is solid.")
	s.Press("ctrl+y") // approve
	s.Press("esc", "R")
	s.Contains("Review requested 2")

	p := s.World.PRs[slices.IndexFunc(s.World.PRs, func(p *sim.PR) bool { return p.Number == 415 })]
	if p.Decision != "APPROVED" || p.Reviews[len(p.Reviews)-1].Body != "Nice, the cursor format is solid." {
		t.Errorf("world not updated: decision %s", p.Decision)
	}
}

// Resolving a thread updates the unresolved count on the PR and the reviews.
func TestResolveThread(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P") // Reviews
	s.Contains("● 2/3")
	s.Press("enter") // the rate limiting PR is the first row
	s.Contains("2/3 unresolved")
	s.Press("f") // Unresolved filter: the cursor lands on a thread
	s.Press("x")
	s.Contains("1/3 unresolved")
	s.Press("esc", "R")
	s.Contains("● 1/3")
}

// The inbox list's marks are GitHub's: they survive a reload.
func TestActivityTodo(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P") // Reviews
	s.Press("I")
	s.Contains("12 to do", "@sam replied to you")
	s.Press("j", "j", "v") // @sam's reply: 👀
	s.Contains("11 to do", "1 viewed")
	s.Press("x") // done: its thread is resolved
	s.Lacks("@sam replied to you")
	s.Press("R")
	s.Contains("11 to do", "0 viewed")
	s.Lacks("@sam replied to you")
	s.Press("H", "G") // done PRs sort last
	s.Contains("@sam  Good point", "H hide done")
}

// A line comment queued in the diff goes out with the review, not before.
func TestLineCommentInReview(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P")                         // Reviews
	s.Press("enter", "2", "j", "j", "c") // first file, a code line
	s.Type("Should this come from the plan config?")
	s.Press("ctrl+s")
	s.Contains("1 pending")
	p := s.World.PRs[0]
	threads := len(p.Threads)

	s.Press("S", "ctrl+s") // a comment review: with drafts the body may be empty
	s.Lacks("1 pending")
	if len(p.Threads) != threads+1 {
		t.Fatalf("threads %d → %d", threads, len(p.Threads))
	}
	last := p.Threads[len(p.Threads)-1]
	if last.Comments[0].Body != "Should this come from the plan config?" || last.Path != "config/plans.yaml" {
		t.Errorf("thread = %+v", last)
	}
}

// Marking a file viewed is saved, and survives reopening the PR.
func TestViewedPersists(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P") // Reviews
	s.Press("enter", "2")
	s.Lacks("/3 viewed") // no counter until something is viewed
	s.Press("m")
	s.Contains("1/3 viewed")
	s.Press("esc", "enter", "2")
	s.Contains("1/3 viewed")
}

// Switching to the inbox feed and back leaves the PR you had open.
func TestPagesKeepTheirState(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P") // Reviews
	s.Press("enter", "2")
	s.Contains("Files changed", "viewed")
	s.Press("I")
	s.Contains("to do")
	s.Press("P")
	s.Contains("Add rate limiting to public endpoints", "plans.yaml") // still on its diff
	s.Press("P")
	s.Contains("Review requested") // the page key again goes back to the list
}

// Preferences survive a restart: the reviews tab, showing done inbox and
// the diff's tree view.
func TestSettingsPersist(t *testing.T) {
	dir := t.TempDir()
	s := Start(t, dir)
	s.Press("P")
	s.Press("2")      // Review requested
	s.Press("I", "H") // show done
	s.Press("P", "1", "enter", "2", "`", "t", "esc", "enter", "2")
	body := func() string { v := s.View(); return v[:strings.LastIndex(v, "\n")] } // without the footer's toasts
	before := body()

	s = Start(t, dir)
	s.Press("P")
	s.Press("enter", "2")
	if body() != before {
		t.Errorf("diff layout not restored:\n%s\nwant\n%s", body(), before)
	}
	s.Press("I")
	s.Contains("H hide done")
}

// "Hide viewed" drops files you've ticked off from the list, once you move on.
func TestHideViewed(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P") // Reviews
	s.Press("enter", "2")
	s.Contains("plans.yaml", "limiter.go", "routes.go")
	s.Press("m", "H") // view plans.yaml, which moves on to the next file, then hide viewed
	s.Lacks("plans.yaml")
	s.Contains("limiter.go", "routes.go")
	s.Press("H")
	s.Contains("plans.yaml")
}

// Mark all done asks first, then clears the list.
func TestAllDone(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P") // Reviews
	s.Press("I", "X")
	s.Contains("Mark all 12 done?")
	s.Press("y")
	s.Contains("all done", "nothing on your list")
	s.Press("R")
	s.Contains("nothing on your list")
}

// 👀 and done work from a pull request's conversation too.
func TestMarksInConversation(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P") // Reviews
	s.Press("enter", "j", "v")
	s.Contains("viewed")
}

// The Checks tab opens on the failing step, its log beside it at the
// error; a re-run sets the workflow going again.
func TestChecks(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P")          // Reviews
	s.Press("enter", "3") // the rate limiting PR: its tests fail
	s.Contains("2 failed", "test (ubuntu-latest) › Run tests", "6 errors", "--- FAIL: TestLimiterEvictsIdleBuckets")
	s.Press("enter", "j", "y") // into the log, a line down: its link
	s.Contains("copied link to log line")
	s.Press("ctrl+w", "r") // back to the tree; ci's runs
	s.Contains("Commits on rate-limit", "1 push back")
	s.Press("j", "enter") // the run before
	s.Contains("#113", "golangci-lint")
	s.Press("r", "enter", "ctrl+r") // the latest again
	s.Contains("Re-run failed jobs?")
	s.Press("y")
	s.Contains("re-running ci")
	if p := s.World.PRs[0]; p.Checks != "PENDING" {
		t.Errorf("checks after a re-run: %s", p.Checks)
	}
}

// On a short terminal, what doesn't fit scrolls with a scrollbar: the
// reviews, and a log.
func TestScrollbars(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P") // Reviews
	s.Send(tea.WindowSizeMsg{Width: 150, Height: 10})
	s.Contains("┃")
	s.Send(tea.WindowSizeMsg{Width: 150, Height: 24})
	s.Press("enter", "3") // the failing PR's checks: its tree and log
	s.Contains("┃")
}

// Updates opens first, with a card for each thing that needs you; enter
// opens it where you'd act, and x dismisses it until something new happens.
func TestUpdates(t *testing.T) {
	s := Start(t, t.TempDir())
	t.Log("\n" + s.View())
}

// The description shows in the conversation with its markdown rendered,
// as much as leaves room for the discussion.
func TestDescriptionRendered(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "enter")
	s.Contains("☑ 100 req/min per API key", "2 of 4 done", "r.Use(s.rateLimit)", "ℹ Note")
	s.Lacks("```", "[!NOTE]", "What does this change", "logging only")
	s.Press("enter")
	s.Contains("▸ Rollout", "in #401")
	s.Lacks("logging only")
}

// Tasks tick and sections open where you read them. Only the box changes:
// what others have written since is kept.
func TestTickTask(t *testing.T) {
	s := Start(t, t.TempDir())
	p := s.World.PRs[0]
	p.Body = "Edited since.\r\n" + p.Body
	want := strings.Replace(p.Body, "[ ] limits", "[x] limits", 1)
	s.Press("P", "enter") // the list is loaded from here on
	p.Body = "And again.\r\n" + p.Body
	s.Press("enter", "]", "]", "]", "space")
	s.Contains("☑ limits per plan", "3 of 4 done")
	if p.Body != "And again.\r\n"+want {
		t.Errorf("body = %q", p.Body)
	}
	s.Press("]", "space") // the section
	s.Contains("▾ Rollout", "logging only", "☐ dashboards")
	s.Press("]", "space")
	s.Contains("4 of 4 done")
	s.Press("space", "esc")
	s.Contains("3 of 4 done", "1 of 6") // esc lets go of the task, not the page
	s.Press("esc")
	s.Contains("All 6")
}

// If the task's gone there's nothing to tick: it says so, and puts it back.
func TestTickTaskThatWent(t *testing.T) {
	s := Start(t, t.TempDir())
	p := s.World.PRs[0]
	s.Press("P", "enter", "enter", "]")
	p.Body = "Rewritten."
	s.Press("space")
	s.Contains("changed on GitHub", "☑ 100 req/min")
	if p.Body != "Rewritten." {
		t.Errorf("body = %q", p.Body)
	}
}

func TestSuggestedChange(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "enter", "j", "j", "j", "enter")
	s.Contains("Suggested change", "-         l.buckets[key] = b", "+         l.evictFull()")
}

// e edits the description where you read it: nothing but what you typed
// changes, though it has Windows line endings.
func TestEditDescription(t *testing.T) {
	s := Start(t, t.TempDir())
	p := s.World.PRs[0]
	was := strings.ReplaceAll(p.Body, "\r\n", "\n")
	s.Press("P", "enter", "e")
	s.Contains("Edit the description of #412", "save")
	s.Press("ctrl+s") // untouched: nothing to send
	s.Contains("nothing changed")
	if !strings.Contains(p.Body, "\r\n") {
		t.Error("saved without a change")
	}
	s.Press("e")
	s.Type(" Also #400.")
	s.Press("ctrl+s")
	s.Contains("description saved")
	s.Press("enter")
	s.Contains("Also #400.")
	if p.Body != was+" Also #400." {
		t.Errorf("body = %q", p.Body)
	}
}

func TestEditTitle(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "enter", "E")
	s.Type(" (v2)")
	s.Press("ctrl+s")
	s.Contains("title saved", "Add rate limiting to public endpoints (v2)")
	if got := s.World.PRs[0].Title; got != "Add rate limiting to public endpoints (v2)" {
		t.Errorf("title = %q", got)
	}
}

// Your comments can be edited, other people's can't, from the conversation.
func TestEditComment(t *testing.T) {
	s := Start(t, t.TempDir())
	p := s.World.PRs[0]
	s.Press("P", "enter", "c")
	s.Type("Frist!")
	s.Press("ctrl+s")
	s.Press("f", "f", "f", "g", "j") // Comments: the one just posted
	s.Press("e")
	s.Contains("Edit your comment")
	s.Press("ctrl+u")
	s.Type("First!")
	s.Press("ctrl+s")
	s.Contains("comment saved", "First!")
	if got := p.Comments[len(p.Comments)-1].Body; got != "First!" {
		t.Errorf("body = %q", got)
	}
	s.Press("G", "e") // codecov's
	s.Lacks("Edit @codecov")
}

// A pending comment is edited here; a thread's is yours, not the last one.
func TestEditInDiff(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "enter", "2", "j", "j", "c")
	s.Type("Frist")
	s.Press("ctrl+s", "j")
	s.Contains("1 pending")
	s.Press("e")
	s.Contains("Edit your pending comment")
	s.Type(" draft")
	s.Press("ctrl+s")
	s.Contains("pending comment saved", "Frist draft")
}

func TestEditInInbox(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("I", "j", "e") // your own comment, shown over the reply to it
	s.Contains("Edit your comment on acme/web#240")
	s.Type(" Thanks!")
	s.Press("ctrl+s")
	s.Contains("comment saved", "Thanks!")
}

// B copies the branch of the pull request in focus, wherever that is.
func TestCopyBranch(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
		want string
	}{
		{"updates card", nil, "rhf-checkout"},
		{"reviews", []string{"P"}, "rate-limit"},
		{"conversation", []string{"P", "enter"}, "rate-limit"},
		{"files", []string{"P", "enter", "2"}, "rate-limit"},
		{"checks", []string{"P", "enter", "3"}, "rate-limit"},
		{"inbox pull request", []string{"I"}, "rhf-checkout"},
		{"inbox comment", []string{"I", "j"}, "rhf-checkout"},
		{"typed, not pressed", []string{"P", "/"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Start(t, t.TempDir())
			var got string
			ui.Clipboard = func(text string) error { got = text; return nil }
			s.Press(append(tc.keys, "B")...)
			if got != tc.want {
				t.Errorf("copied %q, want %q", got, tc.want)
			}
			if tc.want != "" {
				s.Contains("copied branch " + tc.want)
			}
		})
	}
}

// The run that failed shows beside the one that passed since, opening on
// the failure.
func TestChecksEarlierFailure(t *testing.T) {
	s := Start(t, t.TempDir())
	s.World.RunAgain(s.World.PRs[0], "ci")
	s.Press("P", "enter", "3")
	s.Contains("earlier run", "FAIL: TestLimiterEvictsIdleBuckets")
	s.Press("g", "space") // its own fold, not the other's
	s.Contains("✓ test (ubuntu-latest)")
}

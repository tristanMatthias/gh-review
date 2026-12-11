package store

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/github/sim"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// world is a store of the simulated GitHub, with everything loaded and acme/api#412
// open.
func world(t *testing.T) (*Store, *sim.World, *PR) {
	t.Helper()
	w := sim.New()
	now := ui.Now
	ui.Now = func() time.Time { return w.Now }
	t.Cleanup(func() { ui.Now = now })
	s := New(w.Client())
	s.PRs.every, s.Inbox.every = 0, 0 // no timers to wait for
	settle(s, tea.Batch(s.Me.Use(), s.PRs.Use(), s.Inbox.Use()))
	i := slices.IndexFunc(s.PRs.Data, func(p gh.PullRequest) bool { return p.Repo == "acme/api" && p.Number == 412 })
	p := s.PR(s.PRs.Data[i])
	settle(s, p.Open())
	if !p.Detail.Has || len(p.Detail.Data.Threads) == 0 {
		t.Fatalf("not loaded: %v", p.Detail.Err)
	}
	return s, w, p
}

// settle runs a command and all that follows, and is the toasts there were.
func settle(s *Store, cmd tea.Cmd) (toasts []string) {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, c := range b {
			toasts = append(toasts, settle(s, c)...)
		}
		return toasts
	}
	switch m := msg.(type) {
	case ui.ToastMsg:
		toasts = append(toasts, m.Text)
	case doMsg:
		next, _ := s.Update(m)
		toasts = append(toasts, settle(s, next)...)
	}
	return append(toasts, settle(s, s.Sync())...)
}

// look is everything that shows of the pull request, but for what only
// GitHub can make up: IDs, links and times.
func look(s *Store, p *PR) string {
	var b strings.Builder
	d := p.Detail.Data
	say := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	say("%s draft=%v %s", d.Title, d.IsDraft, d.State)
	say("body %s", d.Body)
	say("%d comments, %d threads, %d unresolved, viewed %v", d.Comments, d.ThreadCount, d.Unresolved, d.Viewed)
	for _, c := range d.IssueComments {
		say("comment @%s %q %v yours=%v", c.Author, c.Body, c.Mine, c.Yours)
	}
	for _, r := range d.Reviews {
		say("review @%s %s %q %v", r.Author, r.State, r.Body, r.Mine)
	}
	for _, r := range d.Reviewers {
		say("reviewer %+v", r)
	}
	for _, t := range d.Threads {
		say("thread %s:%d %s resolved=%v in a review=%v", t.Path, t.Line, t.Side, t.IsResolved, t.ReviewID != "")
		for _, c := range t.Comments {
			say("  @%s %q %v", c.Author, c.Body, c.Mine)
		}
	}
	for _, x := range s.PRs.Data {
		if x.ID == d.ID {
			say("in the list: %s draft=%v %d unresolved, asked=%v", x.Title, x.IsDraft, x.Unresolved, x.Roles.Has(gh.RoleReviewer))
		}
	}
	var in []string
	for _, it := range s.Inbox.Data {
		if it.PR.ID == d.ID {
			in = append(in, fmt.Sprintf("in the inbox: %d %q @%s %v resolved=%v %s", it.Kind, it.Body, it.Author, it.Mine, it.Thread != nil && it.Thread.IsResolved, it.PR.Title))
		}
	}
	slices.SortFunc(in, func(a, b string) int { return cmp.Compare(a, b) })
	return b.String() + strings.Join(in, "\n")
}

// Whatever you do shows at once, as it will once GitHub has answered; and if
// it says no, it's as if nothing had happened.
func TestActionsShowAtOnce(t *testing.T) {
	type action struct {
		name string
		do   func(*Store, *PR) tea.Cmd
	}
	thread := func(p *PR, resolved bool) gh.Thread {
		i := slices.IndexFunc(p.Detail.Data.Threads, func(t gh.Thread) bool { return t.IsResolved == resolved })
		return p.Detail.Data.Threads[i]
	}
	for _, a := range []action{
		{"comment", func(s *Store, p *PR) tea.Cmd { return s.Comment(p.Now(), "Hello", "said") }},
		{"reply", func(s *Store, p *PR) tea.Cmd { return s.Reply(p.Now(), thread(p, false).ID, "Fair", "said") }},
		{"resolve", func(s *Store, p *PR) tea.Cmd { return s.SetResolved(p.Now().ID, thread(p, false).ID, true, "said") }},
		{"reopen", func(s *Store, p *PR) tea.Cmd { return s.SetResolved(p.Now().ID, thread(p, true).ID, false, "said") }},
		{"react", func(s *Store, p *PR) tea.Cmd {
			return s.React(p.Now().ID, p.Detail.Data.Threads[0].Comments[0].ID, gh.ReactEyes, true, "said")
		}},
		{"viewed", func(s *Store, p *PR) tea.Cmd { return s.SetViewed(p.Now().ID, p.Diff.Data[0].NewName, true) }},
		{"draft", func(s *Store, p *PR) tea.Cmd { return s.SetDraft(p.Now(), true, "said") }},
		{"review", func(s *Store, p *PR) tea.Cmd {
			p.SetDrafts([]gh.DraftThread{{Path: p.Diff.Data[0].NewName, Line: 3, Side: gh.SideRight, Body: "Why?"}})
			return s.SubmitReview(p.Now(), gh.EventComment, "One thing", "said")
		}},
		{"line comment", func(s *Store, p *PR) tea.Cmd {
			return s.Review(p.Now(), gh.EventComment, "", []gh.DraftThread{{Path: p.Diff.Data[0].NewName, Line: 3, Side: gh.SideRight, Body: "Why?"}}, "said")
		}},
		{"task", func(s *Store, p *PR) tea.Cmd {
			v := &ui.MarkdownView{Text: p.Detail.Data.Body, Tick: func(ui.MarkdownPart, bool) tea.Cmd { return nil }}
			v.Lines(80)
			i := slices.IndexFunc(v.Parts(), func(p ui.MarkdownPart) bool { return p.Task && !p.On })
			return s.SetTask(p.Now().ID, p.Now().ID, v.Parts()[i], true, s.GH.EditDescription)
		}},
	} {
		t.Run(a.name, func(t *testing.T) {
			s, _, p := world(t)
			before := look(s, p)
			cmd := a.do(s, p)
			atOnce := look(s, p)
			if atOnce == before {
				t.Fatal("nothing shows until GitHub answers")
			}
			settle(s, cmd)
			settle(s, tea.Batch(p.Refresh(), s.PRs.Refresh(), s.Inbox.Refresh()))
			if n := len(p.Detail.edits) + len(s.PRs.edits) + len(s.Inbox.edits); n > 0 {
				t.Errorf("%d edits still on top of what GitHub has", n)
			}
			if after := look(s, p); after != atOnce {
				t.Errorf("it showed:\n%s", diff(atOnce, after))
			}
		})
		t.Run(a.name+" refused", func(t *testing.T) {
			s, w, p := world(t)
			before := look(s, p)
			w.Refuse = "not allowed"
			toasts := settle(s, a.do(s, p))
			if after := look(s, p); after != before {
				t.Errorf("not undone:\n%s", diff(after, before))
			}
			if len(toasts) != 1 || !strings.Contains(toasts[0], "not allowed") {
				t.Errorf("toasts %q, want only why", toasts)
			}
			if a.name == "review" && len(p.Drafts()) != 1 {
				t.Errorf("lost the line comments: %v", p.Drafts())
			}
		})
	}
}

// diff is the lines only a has, and only b.
func diff(a, b string) string {
	var out []string
	as, bs := strings.Split(a, "\n"), strings.Split(b, "\n")
	for _, l := range as {
		if !slices.Contains(bs, l) {
			out = append(out, "at once: "+l)
		}
	}
	for _, l := range bs {
		if !slices.Contains(as, l) {
			out = append(out, "GitHub:  "+l)
		}
	}
	return strings.Join(out, "\n")
}

// What's still being sent has no ID to answer yet.
func TestAnsweringWhatIsBeingSent(t *testing.T) {
	s, _, p := world(t)
	n := len(p.Detail.Data.IssueComments)
	posting := s.Comment(p.Now(), "Hello", "said")
	c := p.Detail.Data.IssueComments[n]
	if got := settle(s, s.React(p.Now().ID, c.ID, gh.ReactEyes, true, "")); len(got) != 1 || !strings.Contains(got[0], "still being sent") {
		t.Errorf("toasts %q", got)
	}
	settle(s, posting)
	settle(s, p.Detail.Invalidate()) // as a screen showing it does
	if cs := p.Detail.Data.IssueComments; len(cs) != n+1 || strings.HasPrefix(cs[n].ID, sending) {
		t.Errorf("not GitHub's own now: %+v", cs[n:])
	}
}

func TestMergedLeavesTheLists(t *testing.T) {
	s, _, p := world(t)
	settle(s, s.Merged(p.Now(), nil))
	for _, x := range s.PRs.Data {
		if x.ID == p.Now().ID {
			t.Error("still listed")
		}
	}
	if p.Now().State != gh.StateMerged {
		t.Errorf("it says it's %s", p.Now().State)
	}
}

// A pull request's diff is only downloaded again once there's been a push.
func TestDiffOnlyAfterAPush(t *testing.T) {
	s, w, p := world(t)
	settle(s, p.Open())
	settle(s, s.Comment(p.Now(), "Hello", ""))
	if n := w.Asked("Diff"); n != 1 {
		t.Errorf("%d diffs downloaded with nothing pushed, want 1", n)
	}

	pushed := p.Now() // a list hears of it first
	pushed.HeadSHA, pushed.UpdatedAt = "0ther", pushed.UpdatedAt.Add(time.Hour)
	s.PR(pushed)
	if p.Diff.Loading() || p.Checks.Loading() {
		t.Fatal("says it's loading, when nobody's been told to")
	}
	settle(s, p.Open())
	if n := w.Asked("Diff"); n < 2 {
		t.Error("it's on another commit: the diff is out of date")
	}
	if p.Diff.Loading() || p.Checks.Loading() {
		t.Error("never finished")
	}
}

func TestCacheDropsWhatWasUsedLongestAgo(t *testing.T) {
	c := cache[string]{most: 2, keep: func(s string) bool { return s == "kept" }}
	made := 0
	get := func(k string) { c.get(k, func() string { made++; return k }) }
	for _, k := range []string{"kept", "a", "b", "kept", "b"} { // a goes for b; kept never does
		get(k)
	}
	if made != 3 {
		t.Errorf("made %d, want 3", made)
	}
	if get("a"); made != 4 || len(c.items) != 2 {
		t.Errorf("made %d, holding %d", made, len(c.items))
	}
}

// What's said to have been saved or merged is said from a command, off
// Update, while Update goes on using the store: it mustn't be touched until
// the message gets there. Run with -race.
func TestSavedFromACommand(t *testing.T) {
	s, _, p := world(t)
	id := p.Detail.Data.ID
	var cmds []tea.Cmd
	done := make(chan struct{})
	go func() {
		cmds = append(cmds, s.SavedBody(id, id, "new words"), s.SavedTitle(id, "new title"), s.Merged(p.Now(), nil))
		close(done)
	}()
	for i := range keepPRs - 2 { // opening others, meanwhile
		s.PR(gh.PullRequest{ID: fmt.Sprint("other", i)})
	}
	<-done
	for _, c := range cmds {
		settle(s, c)
	}
	if d := p.Detail.Data; d.Body != "new words" || d.Title != "new title" || d.State != gh.StateMerged {
		t.Errorf("not made: %q %q %s", d.Body, d.Title, d.State)
	}
}

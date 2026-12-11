package inbox

import (
	"strings"
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/github/githubtest"
	"github.com/tristanmatthias/gh-review/internal/store"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/ui/uitest"
)

// The fixture: PR 1 by alice, with bob's comment C1 (which you've 👀'd), a
// bot's comment C2, bob's review R1 requesting changes, and his thread T1
// on main.go:10 (TC1) with alice's reply TC2. You're "tristan".
func open(t *testing.T) (*uitest.Driver, *githubtest.Server) {
	t.Helper()
	c, f := githubtest.New(t)
	return uitest.New(t, hosted(c), 140, 30), f
}

func mutations(t *testing.T, f *githubtest.Server) []string {
	t.Helper()
	var out []string
	for _, m := range f.Mutations() {
		op, _, _ := strings.Cut(strings.Fields(m.Query)[1], "(")
		in, _ := m.Variables["input"].(map[string]any)
		id := in["subjectId"]
		if id == nil {
			id = in["threadId"]
		}
		if id == nil {
			id = in["pullRequestReviewThreadId"]
		}
		if id == nil {
			id = in["subjectId"]
		}
		s := op + " " + id.(string)
		if c, ok := in["content"]; ok {
			s += " " + c.(string)
		}
		out = append(out, s)
	}
	return out
}

func TestGroupedByPR(t *testing.T) {
	d, _ := open(t)
	d.Contains("4 to do", "1 viewed", "r#1 PR 1", "@alice", "1 viewed", "👀", "@ci-bot", "fix it", "main.go:10 nit", "└", "done")
	v := d.View()
	order := []string{"r#1", "nit", "└", "fix it", "bot says", "@bob  hi"} // newest conversation first
	for i := 1; i < len(order); i++ {
		if strings.Index(v, order[i-1]) > strings.Index(v, order[i]) {
			t.Errorf("%q should come before %q:\n%s", order[i-1], order[i], v)
		}
	}
}

func TestViewed(t *testing.T) {
	d, f := open(t)
	d.Press("j", "j", "j", "j", "v") // the bot's comment
	if got := mutations(t, f); len(got) != 1 || got[0] != "AddReaction C2 EYES" {
		t.Fatalf("mutations %v", got)
	}
	d.Contains("3 to do", "2 viewed")
	d.Press("v")
	if got := mutations(t, f); got[len(got)-1] != "RemoveReaction C2 EYES" {
		t.Fatalf("mutations %v", got)
	}
}

func TestDoneResolvesThreads(t *testing.T) {
	d, f := open(t)
	d.Press("j", "x") // TC1: the thread's first comment
	if got := mutations(t, f); len(got) != 1 || got[0] != "ResolveReviewThread T1" {
		t.Fatalf("mutations %v", got)
	}
	d.Lacks("main.go:10 nit")
	d.Contains("2 to do")
	d.Press("H")
	d.Contains("main.go:10 nit", "H hide done")
}

func TestDoneReactsWhereItCantResolve(t *testing.T) {
	d, f := open(t)
	d.Press("j", "j", "j", "j", "x") // the bot's comment
	if got := mutations(t, f); len(got) != 1 || got[0] != "AddReaction C2 THUMBS_UP" {
		t.Fatalf("mutations %v", got)
	}
	d.Lacks("bot says")
}

func TestDoneOnAPullRequest(t *testing.T) {
	d, f := open(t)
	d.Press("x") // on PR 1's line: everything under it
	got := strings.Join(mutations(t, f), "\n")
	for _, want := range []string{"AddReaction C1 THUMBS_UP", "AddReaction C2 THUMBS_UP", "AddReaction R1 THUMBS_UP", "ResolveReviewThread T1"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	if strings.Count(got, "ResolveReviewThread") != 1 {
		t.Error("the thread should be resolved once")
	}
	d.Contains("all done", "0 to do")
}

func TestFoldAndOpen(t *testing.T) {
	d, _ := open(t)
	d.Press("space")
	d.Lacks("bot says")
	d.Press("space")
	d.Contains("bot says")
	d.Press("enter")
	if s := d.Pushed(); s == nil || !strings.Contains(s.Crumb(), "1") {
		t.Fatalf("enter should open PR 1, pushed %v", s)
	}
}

func TestReplies(t *testing.T) {
	d, f := open(t)
	d.Press("j", "r")
	d.Compose("reply", "thanks")
	d.Press("G", "r")
	d.Compose("comment", "+1")
	got := mutations(t, f)
	if len(got) != 2 || got[0] != "AddPullRequestReviewThreadReply T1" || got[1] != "AddComment PR1" {
		t.Errorf("mutations %v", got)
	}
}

func TestPickAndMark(t *testing.T) {
	d, f := open(t)
	d.Press("j", "J", "J") // the thread's two comments, then the review
	d.Contains("3 comments picked")
	d.Press("v")
	got := strings.Join(mutations(t, f), "\n")
	for _, want := range []string{"AddReaction TC1 EYES", "AddReaction TC2 EYES", "AddReaction R1 EYES"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	d.Contains("1 to do", "4 viewed")
}

func TestFoldAConversation(t *testing.T) {
	d, _ := open(t)
	d.Press("j", "j", "space") // on the reply: folds its thread
	d.Lacks("└")
	d.Contains("▸ 1 reply")
}

func TestSearch(t *testing.T) {
	d, _ := open(t)
	d.Press("/")
	d.Type("bot")
	d.Contains("bot says")
	d.Lacks("fix it")
	d.Press("esc")
	d.Contains("fix it")
}

func TestAllDoneAsks(t *testing.T) {
	d, f := open(t)
	d.Press("X")
	if len(f.Mutations()) != 0 {
		t.Fatal("marked before asking")
	}
}

func hosted(c *gh.Client) ui.Screen {
	st := store.New(c)
	return store.Host{Screen: New(st), Store: st}
}

package activity

import (
	"strings"
	"testing"

	"github.com/tristanmatthias/gh-review/internal/github/githubtest"
	"github.com/tristanmatthias/gh-review/internal/ui/uitest"
)

// isolate points the config dir (where read state is kept) at a temp dir.
func isolate(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("AppData", dir)
}

// openAll shows the feed on its All filter.
func openAll(t *testing.T) (*uitest.Driver, *githubtest.Server) {
	t.Helper()
	isolate(t)
	c, f := githubtest.New(t)
	d := uitest.New(t, New(c), 140, 30)
	d.Press("F") // filters wrap: back from the first is All
	return d, f
}

func lastMutation(t *testing.T, f *githubtest.Server) (string, map[string]any) {
	t.Helper()
	ms := f.Mutations()
	if len(ms) == 0 {
		t.Fatal("no mutation sent")
	}
	m := ms[len(ms)-1]
	op, _, _ := strings.Cut(strings.Fields(m.Query)[1], "(")
	in, _ := m.Variables["input"].(map[string]any)
	return op, in
}

func TestActivityEmptyNeedsYou(t *testing.T) {
	isolate(t)
	c, _ := githubtest.New(t)
	d := uitest.New(t, New(c), 140, 30)
	d.Contains("Needs you 0", "All 5", "nothing needs you right now")
}

func TestActivityAll(t *testing.T) {
	d, _ := openAll(t)
	d.Contains("@alice", "main.go:10 done", "❌", "fix it", "@ci-bot", "bot says", "hi")
	v := d.View()
	if strings.Index(v, "done") > strings.Index(v, "hi") {
		t.Error("feed should be newest first")
	}
}

func TestActivityHideBots(t *testing.T) {
	d, _ := openAll(t)
	d.Press("b")
	d.Contains("All 4", "bots hidden")
	d.Lacks("@ci-bot")
	d.Press("b")
	d.Contains("@ci-bot")
}

func TestActivityOpen(t *testing.T) {
	d, _ := openAll(t)
	d.Press("enter")
	if s := d.Pushed(); s == nil || !strings.Contains(s.Crumb(), "1") {
		t.Fatalf("enter should open PR 1, pushed %v", s)
	}
}

func TestActivityReplyToThread(t *testing.T) {
	d, f := openAll(t)
	d.Press("r") // top item is a thread comment
	d.Compose("reply", "thanks")
	op, in := lastMutation(t, f)
	if op != "AddPullRequestReviewThreadReply" || in["pullRequestReviewThreadId"] != "T1" || in["body"] != "thanks" {
		t.Errorf("%s %v", op, in)
	}
}

func TestActivityResolve(t *testing.T) {
	d, f := openAll(t)
	d.Press("x")
	op, in := lastMutation(t, f)
	if op != "ResolveReviewThread" || in["threadId"] != "T1" {
		t.Errorf("%s %v", op, in)
	}
}

func TestActivityCommentOnPR(t *testing.T) {
	d, f := openAll(t)
	d.Press("G", "r") // bottom item is a top-level comment: reply comments on the PR
	d.Compose("comment", "+1")
	op, in := lastMutation(t, f)
	if op != "AddComment" || in["subjectId"] != "PR1" || in["body"] != "+1" {
		t.Errorf("%s %v", op, in)
	}
}

func TestActivityMarkReadPersists(t *testing.T) {
	d, _ := openAll(t)
	d.Press("m")
	if loadSeen().IsZero() {
		t.Fatal("mark read should persist")
	}
	before := loadSeen()
	d.Press("m")
	if loadSeen().Before(before) {
		t.Error("seen time went backwards")
	}
}

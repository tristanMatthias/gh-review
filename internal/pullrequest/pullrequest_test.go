package pullrequest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tristanmatthias/gh-review/internal/github/githubtest"
	"github.com/tristanmatthias/gh-review/internal/store"
	"github.com/tristanmatthias/gh-review/internal/ui/uitest"
)

func open(t *testing.T) (*uitest.Driver, *githubtest.Server) {
	t.Helper()
	c, f := githubtest.New(t)
	prs, err := c.PullRequests()
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(c)
	return uitest.New(t, store.Host{Screen: New(st, prs[0]), Store: st}, 140, 40), f
}

// lastMutation returns the last mutation's operation and input.
func lastMutation(t *testing.T, f *githubtest.Server) (string, map[string]any) {
	t.Helper()
	ms := f.Mutations()
	if len(ms) == 0 {
		t.Fatal("no mutation sent")
	}
	m := ms[len(ms)-1]
	op := strings.Fields(m.Query)[1]
	op, _, _ = strings.Cut(op, "(")
	in, _ := m.Variables["input"].(map[string]any)
	return op, in
}

func TestPRConversation(t *testing.T) {
	d, _ := open(t)
	d.Contains("PR 1", "Conversation", "Files changed", "hi", "nit")
}

func TestPRFilesTab(t *testing.T) {
	d, _ := open(t)
	d.Press("2")
	// opens on the first unviewed file; main.go is already viewed
	d.Contains("main.go", "go.mod", "1/2 viewed", "- go 1.26", "+ go 1.27")
	d.Press("J")
	d.Contains(`fmt.Println("sum:", sum)`, "file 2/2")
}

func TestPRSubmitApprove(t *testing.T) {
	d, f := open(t)
	d.Press("S")
	if d.ComposeTitle() != "Submit review" {
		t.Fatalf("compose title = %q", d.ComposeTitle())
	}
	d.Compose("approve", "")
	op, in := lastMutation(t, f)
	if op != "AddPullRequestReview" || in["event"] != "APPROVE" || in["pullRequestId"] != "PR1" {
		t.Errorf("%s %v", op, in)
	}
	if ts := d.Toasts(); len(ts) == 0 || !strings.HasPrefix(ts[len(ts)-1], "✓") {
		t.Errorf("toasts = %v", ts)
	}
}

func TestPRDraftLineCommentThenSubmit(t *testing.T) {
	d, f := open(t)
	d.Press("2")
	d.Press("G") // last row of go.mod: the added "go 1.27" line
	d.Press("c")
	if d.ComposeTitle() == "" {
		t.Fatalf("c on a code line should open the composer:\n%s", d.View())
	}
	d.Compose("add to review", "looks off")
	if len(f.Mutations()) != 0 {
		t.Fatal("a draft must not be sent until the review is submitted")
	}
	d.Contains("1 pending")

	d.Press("S")
	if !strings.Contains(d.ComposeTitle(), "1 pending comment") {
		t.Errorf("title = %q", d.ComposeTitle())
	}
	d.Compose("comment", "")
	op, in := lastMutation(t, f)
	threads, _ := in["threads"].([]any)
	if op != "AddPullRequestReview" || in["event"] != "COMMENT" || len(threads) != 1 {
		b, _ := json.Marshal(in)
		t.Fatalf("%s %s", op, b)
	}
	th := threads[0].(map[string]any)
	if th["path"] != "go.mod" || th["body"] != "looks off" || th["side"] != "RIGHT" || th["line"] != float64(3) {
		t.Errorf("thread = %v", th)
	}
	d.Lacks("1 pending")
}

func TestPRMarkViewed(t *testing.T) {
	d, f := open(t)
	d.Press("2", "m")
	op, in := lastMutation(t, f)
	if op != "MarkFileAsViewed" || in["path"] != "go.mod" {
		t.Errorf("%s %v", op, in)
	}
	d.Contains("2/2 viewed") // optimistic, before the refresh lands

	d.Press("J", "m") // main.go was viewed: m un-marks it
	if op, in := lastMutation(t, f); op != "UnmarkFileAsViewed" || in["path"] != "main.go" {
		t.Errorf("%s %v", op, in)
	}
}

func TestPRResolveFromConversation(t *testing.T) {
	d, f := open(t)
	for range 10 {
		if hasHelp(d, "resolve") {
			break
		}
		d.Press("j")
	}
	d.Press("x")
	op, in := lastMutation(t, f)
	if op != "ResolveReviewThread" || in["threadId"] != "T1" {
		t.Errorf("%s %v", op, in)
	}
}

func TestPRComment(t *testing.T) {
	d, f := open(t)
	d.Press("c")
	d.Compose("comment", "LGTM")
	op, in := lastMutation(t, f)
	if op != "AddComment" || in["body"] != "LGTM" || in["subjectId"] != "PR1" {
		t.Errorf("%s %v", op, in)
	}
}

func TestPRBack(t *testing.T) {
	d, _ := open(t)
	d.Press("esc")
	if len(d.Emitted) == 0 {
		t.Fatal("esc should pop")
	}
}

func hasHelp(d *uitest.Driver, desc string) bool {
	for _, s := range d.Screen.Help() {
		for _, it := range s.Items {
			if it.Desc == desc && !it.Off {
				return true
			}
		}
	}
	return false
}

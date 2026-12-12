package github

import (
	"os"
	"testing"
)

func TestLive(t *testing.T) {
	if os.Getenv("GH_LIVE") == "" {
		t.Skip("set GH_LIVE=1")
	}
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	who, err := c.Viewer()
	t.Log("viewer", who, err)
	prs, err := c.PullRequests()
	if err != nil {
		t.Fatal(err)
	}
	t.Log("prs", len(prs))
	for _, p := range prs[:min(5, len(prs))] {
		t.Logf("%s#%d %q draft=%v ci=%s dec=%s thr=%d/%d roles=%b", p.Repo, p.Number, p.Title, p.IsDraft, p.Checks, p.Decision, p.Unresolved, p.ThreadCount, p.Roles)
	}
	if len(prs) == 0 {
		return
	}
	d, err := c.Detail(prs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("detail comments=%d reviews=%d threads=%d files=%d viewed=%v", len(d.IssueComments), len(d.Reviews), len(d.Threads), len(d.Viewed), d.Viewed)
	diff, err := c.Diff(prs[0].Repo, prs[0].Number)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("diff bytes=%d", len(diff))
}

// TestLiveIssues only reads: it searches gh-review's issues, and asks for
// what's happened on what it finds, as if they were yours.
func TestLiveIssues(t *testing.T) {
	if os.Getenv("GH_LIVE") == "" {
		t.Skip("set GH_LIVE=1")
	}
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	found, err := c.Similar("cli/cli", "pull request checkout branch")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, is := range found {
		t.Logf("%s %q 👍%d 💬%d", is.Ref(), is.Title, is.ThumbsUp, is.Comments)
		ids = append(ids, is.ID)
	}
	filed, err := c.Filed(ids)
	if err != nil {
		t.Fatal(err)
	}
	for _, is := range filed {
		t.Logf("%s %s: %d events", is.Ref(), is.State, len(is.Events))
		for _, e := range is.Events[max(0, len(is.Events)-3):] {
			t.Logf("  %s by %s %q %s %s", e.Kind, e.Actor, e.Label, e.Reason, e.At)
		}
	}
}

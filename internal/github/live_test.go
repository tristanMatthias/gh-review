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

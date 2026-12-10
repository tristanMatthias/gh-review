package github_test

import (
	"encoding/json"
	"strings"
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/github/githubtest"
)

func TestViewer(t *testing.T) {
	c, f := githubtest.New(t)
	for range 3 {
		if got, err := c.Viewer(); err != nil || got != "tristan" {
			t.Fatalf("Viewer() = %q, %v", got, err)
		}
	}
	if len(f.Requests()) != 1 {
		t.Errorf("viewer fetched %d times, want once", len(f.Requests()))
	}
}

func TestPullRequests(t *testing.T) {
	c, _ := githubtest.New(t)
	prs, err := c.PullRequests()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range prs {
		ids = append(ids, p.ID)
	}
	if got := strings.Join(ids, ","); got != "PR1,PR3,PR2" {
		t.Fatalf("order = %s, want newest first PR1,PR3,PR2 with PR2 once", got)
	}
	pr1, pr3, pr2 := prs[0], prs[1], prs[2]

	if pr2.Roles != gh.RoleAuthor|gh.RoleInvolved {
		t.Errorf("PR2 roles = %b, want author|involved merged across searches", pr2.Roles)
	}
	if pr3.Roles != gh.RoleReviewer || !pr3.IsDraft {
		t.Errorf("PR3 = %+v", pr3)
	}
	if pr3.Author != "ghost" {
		t.Errorf("deleted author = %q, want ghost", pr3.Author)
	}
	if pr1.Checks != gh.ChecksSuccess || pr1.Repo != "o/r" || pr1.HeadRef != "feat-1" || pr1.Decision != gh.DecisionReviewRequired {
		t.Errorf("PR1 core fields wrong: %+v", pr1)
	}
	if pr1.Comments != 4 || pr1.ThreadCount != 2 || pr1.Unresolved != 1 {
		t.Errorf("PR1 counts = comments %d threads %d unresolved %d", pr1.Comments, pr1.ThreadCount, pr1.Unresolved)
	}
	if pr2.Checks != gh.ChecksNone {
		t.Errorf("no status rollup should mean no checks, got %q", pr2.Checks)
	}
}

func TestPullRequestsPartialFailure(t *testing.T) {
	c, f := githubtest.New(t)
	f.Fail["review-requested"] = 502
	prs, err := c.PullRequests()
	if err != nil || len(prs) != 2 {
		t.Fatalf("one failed search should still return the rest: %d PRs, %v", len(prs), err)
	}
}

func TestPullRequestsAllFail(t *testing.T) {
	c, f := githubtest.New(t)
	for _, r := range []string{"author", "review-requested", "involves"} {
		f.Fail[r] = 500
	}
	if _, err := c.PullRequests(); err == nil {
		t.Fatal("want an error when every search fails")
	}
}

func TestDetail(t *testing.T) {
	c, f := githubtest.New(t)
	d, err := c.Detail("PR1")
	if err != nil {
		t.Fatal(err)
	}
	if id := f.Requests()[0].Variables["id"]; id != "PR1" {
		t.Errorf("queried id %v", id)
	}
	if d.Body != "Description" || len(d.IssueComments) != 2 || d.Comments != 2 {
		t.Errorf("body/comments wrong: %+v", d)
	}
	if !d.IssueComments[1].IsBot || d.IssueComments[0].IsBot {
		t.Error("bot detection wrong")
	}

	if len(d.Reviews) != 2 {
		t.Fatalf("pending review should be hidden, got %d reviews", len(d.Reviews))
	}
	if r := d.Reviews[0]; r.State != gh.ReviewChangesRequested || r.CreatedAt.Day() != 3 {
		t.Errorf("review should use submittedAt: %+v", r)
	}
	if r := d.Reviews[1]; r.Author != "ghost" || r.CreatedAt.Day() != 4 {
		t.Errorf("unsubmitted review should fall back to createdAt: %+v", r)
	}

	if d.ThreadCount != 2 || d.Unresolved != 1 {
		t.Errorf("threads %d unresolved %d", d.ThreadCount, d.Unresolved)
	}
	t1, t2 := d.Threads[0], d.Threads[1]
	if t1.Line != 10 || t1.StartLine != 8 || t1.Side != gh.SideLeft || t1.ReviewID != "R1" || t1.DiffHunk == "" || len(t1.Comments) != 2 {
		t.Errorf("T1 = %+v", t1)
	}
	if t2.Line != 0 || t2.Side != gh.SideRight || !t2.IsOutdated || !t2.IsResolved || t2.ReviewID != "" {
		t.Errorf("T2 (no line, no side, no comments) = %+v", t2)
	}
	if !d.Viewed["main.go"] || d.Viewed["go.mod"] {
		t.Errorf("viewed = %v", d.Viewed)
	}
}

func TestDiff(t *testing.T) {
	c, f := githubtest.New(t)
	f.Diff = "diff --git a/x b/x\n"
	got, err := c.Diff("o/r", 1)
	if err != nil || got != f.Diff {
		t.Fatalf("Diff = %q, %v", got, err)
	}
	f.Fail["diff"] = 404
	if _, err := c.Diff("o/r", 1); err == nil {
		t.Error("want error on 404")
	}
}

// Each mutation's GraphQL document is derived from its input type by
// reflection; check the generated operation and the variables sent.
func TestMutations(t *testing.T) {
	for _, tc := range []struct {
		name  string
		call  func(*gh.Client) error
		op    string
		input string
	}{
		{"comment", func(c *gh.Client) error { return c.Comment("PR1", "hi") },
			"mutation AddComment($input:AddCommentInput!){addComment(input: $input){clientMutationId}}",
			`{"subjectId":"PR1","body":"hi"}`},
		{"reply", func(c *gh.Client) error { return c.Reply("T1", "ok") },
			"addPullRequestReviewThreadReply(input: $input)",
			`{"pullRequestReviewThreadId":"T1","body":"ok"}`},
		{"edit comment", func(c *gh.Client) error { return c.EditComment("IC1", "hi") },
			"updateIssueComment(input: $input)", `{"id":"IC1","body":"hi"}`},
		{"edit thread comment", func(c *gh.Client) error { return c.EditThreadComment("RC1", "hi") },
			"updatePullRequestReviewComment(input: $input)", `{"pullRequestReviewCommentId":"RC1","body":"hi"}`},
		{"edit review", func(c *gh.Client) error { return c.EditReview("R1", "hi") },
			"updatePullRequestReview(input: $input)", `{"pullRequestReviewId":"R1","body":"hi"}`},
		{"edit title leaves the description", func(c *gh.Client) error { return c.EditTitle("PR1", "t") },
			"updatePullRequest(input: $input)", `{"pullRequestId":"PR1","title":"t"}`},
		{"clear description", func(c *gh.Client) error { return c.EditDescription("PR1", "") },
			"updatePullRequest(input: $input)", `{"pullRequestId":"PR1","body":""}`},
		{"resolve", func(c *gh.Client) error { return c.SetResolved("T1", true) },
			"resolveReviewThread(input: $input)", `{"threadId":"T1"}`},
		{"unresolve", func(c *gh.Client) error { return c.SetResolved("T1", false) },
			"unresolveReviewThread(input: $input)", `{"threadId":"T1"}`},
		{"viewed", func(c *gh.Client) error { return c.SetViewed("PR1", "a.go", true) },
			"markFileAsViewed(input: $input)", `{"pullRequestId":"PR1","path":"a.go"}`},
		{"unviewed", func(c *gh.Client) error { return c.SetViewed("PR1", "a.go", false) },
			"mutation UnmarkFileAsViewed($input:UnmarkFileAsViewedInput!)", `{"pullRequestId":"PR1","path":"a.go"}`},
		{"review", func(c *gh.Client) error {
			return c.SubmitReview("PR1", gh.EventRequestChanges, "please", []gh.DraftThread{
				{Path: "a.go", Line: 5, Side: gh.SideRight, Body: "one line"},
				{Path: "b.go", Line: 9, StartLine: 7, Side: gh.SideLeft, Body: "range"},
				{Path: "c.go", Line: 3, StartLine: 3, Side: gh.SideRight, Body: "start == line"},
			})
		},
			"addPullRequestReview(input: $input)",
			`{"pullRequestId":"PR1","event":"REQUEST_CHANGES","body":"please","threads":[` +
				`{"path":"a.go","line":5,"side":"RIGHT","body":"one line"},` +
				`{"path":"b.go","line":9,"side":"LEFT","startLine":7,"startSide":"LEFT","body":"range"},` +
				`{"path":"c.go","line":3,"side":"RIGHT","body":"start == line"}]}`},
		{"approve, no body", func(c *gh.Client) error { return c.SubmitReview("PR1", gh.EventApprove, "", nil) },
			"addPullRequestReview", `{"pullRequestId":"PR1","event":"APPROVE"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, f := githubtest.New(t)
			if err := tc.call(c); err != nil {
				t.Fatal(err)
			}
			m := f.Mutations()
			if len(m) != 1 {
				t.Fatalf("%d mutations sent", len(m))
			}
			if !strings.Contains(m[0].Query, tc.op) {
				t.Errorf("query %q does not contain %q", m[0].Query, tc.op)
			}
			var want any
			if err := json.Unmarshal([]byte(tc.input), &want); err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(m[0].Variables["input"])
			wantJSON, _ := json.Marshal(want) // both sides key-sorted
			if string(got) != string(wantJSON) {
				t.Errorf("input\n got %s\nwant %s", got, tc.input)
			}
		})
	}
}

// The name comes from GitHub, then git's config, then the login.
func TestFirstName(t *testing.T) {
	old := gh.GitName
	defer func() { gh.GitName = old }()
	c, _ := githubtest.New(t)
	gh.GitName = func() string { return "Sam Smith" }
	if got := c.FirstName(); got != "Sam" {
		t.Errorf("with git's name: %q", got)
	}
	gh.GitName = func() string { return "" }
	if got := c.FirstName(); got != "tristan" {
		t.Errorf("with neither: %q", got)
	}
}

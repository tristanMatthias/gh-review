package sim

import (
	"strings"
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

func TestChecks(t *testing.T) {
	w := New()
	c := w.Client()
	sha := SHA("acme/api", 412)
	checks, err := c.Checks("acme/api", sha, "rate-limit")
	if err != nil {
		t.Fatal(err)
	}
	if len(checks.Workflows) != 2 || checks.Workflows[0].Name != "ci" || checks.Workflows[0].Outcome != gh.OutcomeFailure {
		t.Fatalf("workflows: %+v", checks.Workflows)
	}
	if runs := checks.Workflows[0].Runs; len(runs) != 3 || runs[0].ID != checks.Workflows[0].ID || runs[1].Outcome != gh.OutcomeFailure {
		t.Fatalf("ci's runs: %+v", runs)
	}
	job := checks.Workflows[0].Jobs[0]
	if job.Name != "test (ubuntu-latest)" || job.Outcome != gh.OutcomeFailure || job.FailedStep() != 3 {
		t.Fatalf("first job: %+v", job)
	}
	if len(checks.External) != 1 || checks.External[0].Outcome != gh.OutcomeFailure {
		t.Fatalf("external: %+v", checks.External)
	}
	log, err := c.JobLog("acme/api", job.ID)
	if err != nil || !strings.Contains(log, "--- FAIL: TestLimiterEvictsIdleBuckets") || !strings.Contains(log, "##[error]") {
		t.Fatalf("log (%v):\n%s", err, log)
	}

	if err := c.RerunFailed("acme/api", checks.Workflows[0].ID); err != nil {
		t.Fatal(err)
	}
	checks, _ = c.Checks("acme/api", sha, "rate-limit")
	if o := checks.Workflows[0].Outcome; o != gh.OutcomeRunning {
		t.Fatalf("after re-run: %s", o)
	}
}

func TestPendingChecks(t *testing.T) {
	c := New().Client()
	checks, err := c.Checks("acme/api", SHA("acme/api", 415), "orders-cursor")
	if err != nil {
		t.Fatal(err)
	}
	if checks.Workflows[0].Outcome != gh.OutcomeRunning {
		t.Fatalf("%+v", checks.Workflows[0])
	}
}

// A workflow that failed, then passed on the same commit: GitHub has the
// commit as failing, so the failure has to be there to see.
func TestEarlierFailure(t *testing.T) {
	w := New()
	w.RunAgain(w.PRs[0], "ci")
	checks, err := w.Client().Checks("acme/api", SHA("acme/api", 412), "rate-limit")
	if err != nil {
		t.Fatal(err)
	}
	if len(checks.Workflows) != 3 {
		t.Fatalf("workflows: %+v", checks.Workflows)
	}
	old, now := checks.Workflows[0], checks.Workflows[1]
	if !old.Earlier || old.Outcome != gh.OutcomeFailure || old.Jobs[0].FailedStep() < 0 {
		t.Errorf("the earlier run: %+v", old)
	}
	if now.Name != "ci" || now.Earlier || now.Outcome != gh.OutcomeSuccess || now.Number <= old.Number || len(now.Runs) != 4 {
		t.Errorf("the latest: %+v", now)
	}
}

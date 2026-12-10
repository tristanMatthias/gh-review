package sim

import (
	"fmt"
	"strings"
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

func TestChecks(t *testing.T) {
	w := New()
	c := w.Client()
	sha := fmt.Sprintf("%040x", 412)
	checks, err := c.Checks("acme/api", sha)
	if err != nil {
		t.Fatal(err)
	}
	if len(checks.Workflows) != 2 || checks.Workflows[0].Name != "ci" || checks.Workflows[0].Outcome != gh.OutcomeFailure {
		t.Fatalf("workflows: %+v", checks.Workflows)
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
	checks, _ = c.Checks("acme/api", sha)
	if o := checks.Workflows[0].Outcome; o != gh.OutcomeRunning {
		t.Fatalf("after re-run: %s", o)
	}
}

func TestPendingChecks(t *testing.T) {
	c := New().Client()
	checks, err := c.Checks("acme/api", fmt.Sprintf("%040x", 415))
	if err != nil {
		t.Fatal(err)
	}
	if checks.Workflows[0].Outcome != gh.OutcomeRunning {
		t.Fatalf("%+v", checks.Workflows[0])
	}
}

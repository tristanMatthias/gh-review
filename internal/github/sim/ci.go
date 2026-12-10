package sim

import (
	"crypto/sha1"
	"fmt"
	"strings"
	"time"
)

// Run is one run of a GitHub Actions workflow on a pull request's head.
type Run struct {
	ID       int64
	Workflow string
	Number   int
	SHA      string // the commit it ran on
	Created  time.Time
	Jobs     []*Job
}

// Job is a job of a run. A step's Status is "completed", "in_progress" or
// "queued"; Conclusion is set once it's completed.
type Job struct {
	ID    int64
	Name  string
	Steps []JobStep
	Log   string // set on a failure: the failing step's output
}

type JobStep struct {
	Name               string
	Status, Conclusion string
	Started            time.Time
	Took               time.Duration
}

// ExternalCheck is a check from another app (codecov, a deploy preview).
type ExternalCheck struct {
	Name, Conclusion, Title string
}

func (j *Job) status() (status, conclusion string) {
	done, failed := 0, false
	for _, s := range j.Steps {
		switch s.Status {
		case "in_progress":
			return "in_progress", ""
		case "completed":
			done++
			failed = failed || s.Conclusion == "failure"
		}
	}
	switch {
	case done == 0:
		return "queued", ""
	case done < len(j.Steps):
		return "in_progress", ""
	case failed:
		return "completed", "failure"
	}
	return "completed", "success"
}

func (j *Job) started() time.Time { return j.Steps[0].Started }
func (j *Job) completed() time.Time {
	last := j.Steps[len(j.Steps)-1]
	if last.Status != "completed" {
		return time.Time{}
	}
	return last.Started.Add(last.Took)
}

func (r *Run) status() (status, conclusion string) {
	status, conclusion = "completed", "success"
	for _, j := range r.Jobs {
		s, c := j.status()
		switch {
		case s != "completed":
			status = "in_progress"
		case c == "failure":
			conclusion = "failure"
		}
	}
	if status != "completed" {
		conclusion = ""
	}
	return
}

// steps lays out a job's steps from (name, seconds) pairs, ending ago
// before now. Until the step named failAt (if any), everything passes; it
// fails and the rest are skipped. Steps from runningAt on aren't done.
func (w *World) steps(end time.Duration, failAt, runningAt string, spec ...any) []JobStep {
	var total time.Duration
	for i := 1; i < len(spec); i += 2 {
		total += time.Duration(spec[i].(int)) * time.Second
	}
	at := w.ago(end + total)
	var out []JobStep
	state := "ok"
	for i := 0; i < len(spec); i += 2 {
		name, took := spec[i].(string), time.Duration(spec[i+1].(int))*time.Second
		s := JobStep{Name: name, Started: at, Took: took, Status: "completed", Conclusion: "success"}
		switch {
		case state == "failed":
			s.Conclusion, s.Took = "skipped", 0
		case state == "running":
			s.Status, s.Conclusion, s.Started, s.Took = "queued", "", time.Time{}, 0
		case name == failAt:
			s.Conclusion, state = "failure", "failed"
		case name == runningAt:
			s.Status, s.Conclusion, s.Took, state = "in_progress", "", 0, "running"
		}
		out = append(out, s)
		at = at.Add(took)
	}
	return out
}

func (w *World) job(name string, steps []JobStep, log string) *Job {
	w.nextID++
	return &Job{ID: int64(900000 + w.nextID), Name: name, Steps: steps, Log: log}
}

// run adds a run of workflow on p's head commit.
func (w *World) run(p *PR, workflow string, jobs ...*Job) {
	w.runOn(p, workflow, p.sha(), 0, jobs...)
}

// runOn adds a run on commit sha, ago before now: earlier pushes'.
func (w *World) runOn(p *PR, workflow, sha string, ago time.Duration, jobs ...*Job) {
	w.nextID++
	n := 100 + p.Number%50
	for _, r := range p.Runs {
		if r.Workflow == workflow {
			n = max(n, r.Number+1)
		}
	}
	p.Runs = append(p.Runs, &Run{ID: int64(700000 + w.nextID), Workflow: workflow, Number: n, SHA: sha, Created: w.ago(ago), Jobs: jobs})
}

// sha is p's head commit; older is the one k pushes before it.
func (p *PR) sha() string        { return commit(p.Repo, p.Number, 0) }
func (p *PR) older(k int) string { return commit(p.Repo, p.Number, k) }

// commit is a made-up but stable commit hash: push k back on PR n.
func commit(repo string, n, k int) string {
	return fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprintf("%s#%d~%d", repo, n, k))))
}

// SHA is the head commit of PR number n in repo, for tests.
func SHA(repo string, n int) string { return commit(repo, n, 0) }

// history gives p two earlier pushes: the first passed, the second broke
// lint. They're what [ and ] page through in a workflow's runs.
func (w *World) history(p *PR) {
	back := w.Now.Sub(p.Updated) + 3*time.Hour
	w.runOn(p, "ci", p.older(2), back,
		w.job("test (ubuntu-latest)", w.steps(back, "", "", goSteps("Run tests", 88)...), ""),
		w.job("lint", w.steps(back, "", "", goSteps("golangci-lint", 47)...), ""))
	back -= time.Hour
	w.runOn(p, "ci", p.older(1), back,
		w.job("test (ubuntu-latest)", w.steps(back, "", "", goSteps("Run tests", 90)...), ""),
		w.job("lint", w.steps(back, "golangci-lint", "", goSteps("golangci-lint", 51)...), lintLog))
}

const lintLog = "##[group]Run golangci-lint run\ngolangci-lint run\n##[endgroup]\n" +
	"internal/ratelimit/limiter.go:41:2: ineffectual assignment to tokens (ineffassign)\n" +
	"1 issues:\n* ineffassign: 1\n##[error]issues found"

// goSteps is a Go job's steps: name, seconds.
func goSteps(test string, secs int) []any {
	return []any{"Set up job", 2, "Checkout", 1, "Set up Go", 12, test, secs, "Post Set up Go", 1, "Complete job", 0}
}

// ci gives p workflow runs that agree with its checks rollup: all green,
// one test job failing, or still running.
func (w *World) ci(p *PR) {
	end := w.Now.Sub(p.Updated) + 5*time.Minute // finished a little before the PR's last update
	if p.Checks != "" {
		w.history(p)
	}
	switch p.Checks {
	case "":
		return
	case "PENDING":
		w.run(p, "ci",
			w.job("test (ubuntu-latest)", w.steps(0, "", "Run tests", goSteps("Run tests", 91)...), ""),
			w.job("test (windows-latest)", w.steps(0, "", "Set up Go", goSteps("Run tests", 131)...), ""),
			w.job("lint", w.steps(2*time.Minute, "", "", goSteps("golangci-lint", 49)...), ""))
		w.run(p, "codeql", w.job("analyze (go)", w.steps(0, "", "Checkout", "Set up job", 2, "Checkout", 1, "Initialize CodeQL", 20, "Analyze", 140, "Complete job", 0), ""))
		p.External = []ExternalCheck{{Name: "codecov/patch", Title: "waiting for the test upload"}}
	case "FAILURE", "ERROR":
		w.run(p, "ci",
			w.job("test (ubuntu-latest)", w.steps(end, "Run tests", "", goSteps("Run tests", 74)...), failingLog(p)),
			w.job("test (windows-latest)", w.steps(end+30*time.Second, "", "", goSteps("Run tests", 131)...), ""),
			w.job("lint", w.steps(end+90*time.Second, "", "", goSteps("golangci-lint", 49)...), ""))
		w.run(p, "codeql", w.job("analyze (go)", w.steps(end+time.Minute, "", "", "Set up job", 2, "Checkout", 1, "Initialize CodeQL", 20, "Analyze", 140, "Complete job", 0), ""))
		p.External = []ExternalCheck{{Name: "codecov/patch", Conclusion: "failure", Title: "61.2% of diff hit (target 80.0%)"}}
	default:
		w.run(p, "ci",
			w.job("test (ubuntu-latest)", w.steps(end, "", "", goSteps("Run tests", 91)...), ""),
			w.job("test (windows-latest)", w.steps(end+30*time.Second, "", "", goSteps("Run tests", 131)...), ""),
			w.job("lint", w.steps(end+90*time.Second, "", "", goSteps("golangci-lint", 49)...), ""))
		w.run(p, "codeql", w.job("analyze (go)", w.steps(end+time.Minute, "", "", "Set up job", 2, "Checkout", 1, "Initialize CodeQL", 20, "Analyze", 140, "Complete job", 0), ""))
		p.External = []ExternalCheck{{Name: "codecov/patch", Conclusion: "success", Title: "92.1% of diff hit (target 80.0%)"}}
	}
}

// failingLog is a test job's log ending in a failure in p's first file.
func failingLog(p *PR) string {
	pkg := "internal/server"
	if len(p.Files) > 0 {
		if i := strings.LastIndex(p.Files[0].Path, "/"); i > 0 {
			pkg = p.Files[0].Path[:i]
		}
	}
	return strings.Join([]string{
		"##[group]Run go test ./...",
		"go test ./...",
		"##[endgroup]",
		"ok  \tgithub.com/" + p.Repo + "/internal/config\t0.012s",
		"ok  \tgithub.com/" + p.Repo + "/internal/store\t0.231s",
		"--- FAIL: TestLimiterEvictsIdleBuckets (2.00s)",
		"    limiter_test.go:58: buckets after eviction = 1000, want 0",
		"--- FAIL: TestRetryAfterHeader (0.00s)",
		"    routes_test.go:112: Retry-After = \"\", want \"60\"",
		"FAIL",
		"FAIL\tgithub.com/" + p.Repo + "/" + pkg + "\t2.418s",
		"ok  \tgithub.com/" + p.Repo + "/internal/version\t0.004s",
		"FAIL",
		"##[error]Process completed with exit code 1.",
	}, "\n")
}

// log is a job's whole log, as GitHub serves it: each step a group, each
// line stamped.
func (j *Job) log() string {
	var b strings.Builder
	for _, s := range j.Steps {
		if s.Status != "completed" || s.Conclusion == "skipped" {
			continue
		}
		at := s.Started.UTC()
		line := func(text string) { fmt.Fprintf(&b, "%s %s\n", at.Format("2006-01-02T15:04:05.0000000Z"), text) }
		if s.Conclusion == "failure" && j.Log != "" {
			for _, l := range strings.Split(j.Log, "\n") {
				line(l)
			}
			continue
		}
		line("##[group]Run " + strings.ToLower(s.Name))
		line(strings.ToLower(s.Name))
		line("##[endgroup]")
		line("done in " + s.Took.String())
	}
	return b.String()
}

// rerunFailed starts the failed jobs of run id again; the PR's checks go
// back to pending.
func (w *World) rerunFailed(p *PR, id int64) bool {
	for _, r := range p.Runs {
		if r.ID != id {
			continue
		}
		for _, j := range r.Jobs {
			if _, c := j.status(); c == "failure" {
				for i := range j.Steps {
					j.Steps[i].Status, j.Steps[i].Conclusion, j.Steps[i].Started, j.Steps[i].Took = "queued", "", time.Time{}, 0
				}
				j.Steps[0].Status, j.Steps[0].Started = "in_progress", w.Now
				j.Log = ""
			}
		}
		p.Checks = "PENDING"
		return true
	}
	return false
}

// RunAgain gives p's workflow another run on the same commit, one that
// passed: the earlier one still counts.
func (w *World) RunAgain(p *PR, workflow string) {
	w.run(p, workflow, w.job("test (ubuntu-latest)", w.steps(0, "", "", goSteps("Run tests", 90)...), ""))
}

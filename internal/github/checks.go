package github

import (
	"cmp"
	"fmt"
	"io"
	"net/url"
	"slices"
	"sync"
	"time"
)

// Outcome is where a check, job or step stands, from GitHub's status and
// conclusion folded into one.
type Outcome string

const (
	OutcomeSuccess   Outcome = "success"
	OutcomeFailure   Outcome = "failure" // failure, timed out, startup failure, action required
	OutcomeRunning   Outcome = "running"
	OutcomeQueued    Outcome = "queued" // queued, waiting, pending, requested
	OutcomeCancelled Outcome = "cancelled"
	OutcomeSkipped   Outcome = "skipped" // skipped, neutral, stale
)

// outcome folds a status ("queued", "in_progress", "completed"…) and a
// conclusion ("success", "failure"…) into an Outcome.
func outcome(status, conclusion string) Outcome {
	switch status {
	case "in_progress":
		return OutcomeRunning
	case "queued", "waiting", "pending", "requested":
		return OutcomeQueued
	}
	switch conclusion {
	case "success":
		return OutcomeSuccess
	case "cancelled":
		return OutcomeCancelled
	case "skipped", "neutral", "stale":
		return OutcomeSkipped
	case "":
		return OutcomeQueued
	}
	return OutcomeFailure
}

// Rank orders outcomes by how much they need you: failures first.
func (o Outcome) Rank() int {
	return slices.Index([]Outcome{OutcomeFailure, OutcomeRunning, OutcomeQueued, OutcomeCancelled, OutcomeSuccess, OutcomeSkipped}, o)
}

// Done is whether it has finished, one way or another.
func (o Outcome) Done() bool { return o != OutcomeRunning && o != OutcomeQueued }

// Checks is everything that ran on a pull request's head commit: GitHub
// Actions workflows, and checks from elsewhere (codecov, a deploy preview).
type Checks struct {
	Workflows []Workflow
	External  []External
}

// Workflow is one run of an Actions workflow. Runs is every run of it on
// the pull request's branch, newest first, this one included; only this
// one has its Jobs (see Client.Jobs for the others').
type Workflow struct {
	ID      int64
	Name    string
	Number  int // the run's number, "#142"
	Attempt int // 2 after one re-run
	SHA     string
	Outcome Outcome
	URL     string
	Started time.Time
	Updated time.Time
	Jobs    []Job
	Runs    []Workflow
}

// Job is one job of a run, and its steps.
type Job struct {
	ID        int64
	RunID     int64
	Name      string
	Outcome   Outcome
	URL       string
	Started   time.Time
	Completed time.Time
	Steps     []Step
}

// Step is one step of a job. Number is its place in the job's log.
type Step struct {
	Number    int
	Name      string
	Outcome   Outcome
	Started   time.Time
	Completed time.Time
}

// External is a check not run by Actions: a check run from another app,
// or a commit status.
type External struct {
	Name        string
	Outcome     Outcome
	Description string
	URL         string
}

// Took is how long something ran: to now if it's still going, zero if it
// hasn't started.
func Took(started, completed time.Time) time.Duration {
	switch {
	case started.IsZero():
		return 0
	case completed.IsZero() || completed.Before(started):
		return time.Since(started)
	}
	return completed.Sub(started)
}

func (w Workflow) Took() time.Duration {
	var first, last time.Time
	for _, j := range w.Jobs {
		if !j.Started.IsZero() && (first.IsZero() || j.Started.Before(first)) {
			first = j.Started
		}
		end := j.Completed
		if !j.Outcome.Done() {
			end = time.Now()
		}
		if end.After(last) {
			last = end
		}
	}
	if first.IsZero() {
		return 0
	}
	return last.Sub(first)
}

func (j Job) Took() time.Duration  { return Took(j.Started, j.Completed) }
func (s Step) Took() time.Duration { return Took(s.Started, s.Completed) }

// FailedStep is the first step that failed, or -1.
func (j Job) FailedStep() int {
	return slices.IndexFunc(j.Steps, func(s Step) bool { return s.Outcome == OutcomeFailure })
}

// ---- REST shapes ----

type restRun struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Number     int       `json:"run_number"`
	Attempt    int       `json:"run_attempt"`
	SHA        string    `json:"head_sha"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	URL        string    `json:"html_url"`
	Started    time.Time `json:"run_started_at"`
	Updated    time.Time `json:"updated_at"`
}

type restStep struct {
	Number      int       `json:"number"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Conclusion  string    `json:"conclusion"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
}

type restJob struct {
	ID          int64      `json:"id"`
	RunID       int64      `json:"run_id"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Conclusion  string     `json:"conclusion"`
	URL         string     `json:"html_url"`
	StartedAt   time.Time  `json:"started_at"`
	CompletedAt time.Time  `json:"completed_at"`
	Steps       []restStep `json:"steps"`
}

type restCheckRun struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"details_url"`
	Output     struct {
		Title string `json:"title"`
	} `json:"output"`
	App struct {
		Slug string `json:"slug"`
	} `json:"app"`
}

type restStatus struct {
	Context     string `json:"context"`
	State       string `json:"state"`
	Description string `json:"description"`
	URL         string `json:"target_url"`
}

func (r restRun) workflow() Workflow {
	return Workflow{ID: r.ID, Name: r.Name, Number: r.Number, Attempt: r.Attempt, SHA: r.SHA, Outcome: outcome(r.Status, r.Conclusion),
		URL: r.URL, Started: r.Started, Updated: r.Updated}
}

// Checks fetches everything that ran on commit sha of repo, with each
// workflow's earlier runs on branch.
func (c *Client) Checks(repo, sha, branch string) (Checks, error) {
	var out Checks
	var runs struct {
		Runs []restRun `json:"workflow_runs"`
	}
	if err := c.rest.Get(fmt.Sprintf("repos/%s/actions/runs?branch=%s&event=pull_request&per_page=100", repo, url.QueryEscape(branch)), &runs); err != nil {
		return out, err
	}
	// each workflow's runs, newest first; the one shown is its latest on sha
	history := map[string][]Workflow{}
	latest := map[string]restRun{}
	for _, r := range runs.Runs {
		history[r.Name] = append(history[r.Name], r.workflow())
		if l, ok := latest[r.Name]; r.SHA == sha && (!ok || r.ID > l.ID) {
			latest[r.Name] = r
		}
	}
	for _, h := range history {
		slices.SortFunc(h, func(a, b Workflow) int { return cmp.Compare(b.ID, a.ID) })
	}
	out.Workflows = make([]Workflow, 0, len(latest))
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for _, r := range latest {
		w := r.workflow()
		w.Runs = history[r.Name]
		wg.Go(func() {
			jobs, err := c.Jobs(repo, r.ID)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			w.Jobs = jobs
			out.Workflows = append(out.Workflows, w)
		})
	}
	var checks struct {
		Runs []restCheckRun `json:"check_runs"`
	}
	var statuses []restStatus
	wg.Go(func() {
		err := c.rest.Get(fmt.Sprintf("repos/%s/commits/%s/check-runs?per_page=100", repo, sha), &checks)
		if err == nil {
			err = c.rest.Get(fmt.Sprintf("repos/%s/commits/%s/statuses?per_page=100", repo, sha), &statuses)
		}
		if err != nil {
			mu.Lock()
			errs = append(errs, err)
			mu.Unlock()
		}
	})
	wg.Wait()
	if len(errs) > 0 {
		return out, errs[0]
	}
	for _, r := range checks.Runs {
		if r.App.Slug == "github-actions" { // those are the jobs above
			continue
		}
		out.External = append(out.External, External{Name: r.Name, Outcome: outcome(r.Status, r.Conclusion), Description: r.Output.Title, URL: r.URL})
	}
	seen := map[string]bool{}
	for _, s := range statuses { // newest first: keep each context's latest
		if seen[s.Context] {
			continue
		}
		seen[s.Context] = true
		o := map[string]Outcome{"success": OutcomeSuccess, "pending": OutcomeRunning}[s.State]
		out.External = append(out.External, External{Name: s.Context, Outcome: cmp.Or(o, OutcomeFailure), Description: s.Description, URL: s.URL})
	}
	slices.SortStableFunc(out.Workflows, func(a, b Workflow) int {
		return cmp.Or(cmp.Compare(a.Outcome.Rank(), b.Outcome.Rank()), cmp.Compare(a.Name, b.Name))
	})
	slices.SortStableFunc(out.External, func(a, b External) int {
		return cmp.Or(cmp.Compare(a.Outcome.Rank(), b.Outcome.Rank()), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}

// Jobs fetches a workflow run's jobs and their steps.
func (c *Client) Jobs(repo string, run int64) ([]Job, error) {
	var resp struct {
		Jobs []restJob `json:"jobs"`
	}
	if err := c.rest.Get(fmt.Sprintf("repos/%s/actions/runs/%d/jobs?per_page=100", repo, run), &resp); err != nil {
		return nil, err
	}
	out := make([]Job, len(resp.Jobs))
	for i, j := range resp.Jobs {
		out[i] = Job{ID: j.ID, RunID: run, Name: j.Name, Outcome: outcome(j.Status, j.Conclusion), URL: j.URL, Started: j.StartedAt, Completed: j.CompletedAt}
		for _, s := range j.Steps {
			out[i].Steps = append(out[i].Steps, Step{Number: s.Number, Name: s.Name, Outcome: outcome(s.Status, s.Conclusion), Started: s.StartedAt, Completed: s.CompletedAt})
		}
	}
	slices.SortStableFunc(out, func(a, b Job) int { return cmp.Compare(a.Outcome.Rank(), b.Outcome.Rank()) })
	return out, nil
}

// JobLog is a finished job's whole log, as plain text.
func (c *Client) JobLog(repo string, job int64) (string, error) {
	resp, err := c.rest.Request("GET", fmt.Sprintf("repos/%s/actions/jobs/%d/logs", repo, job), nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// RerunFailed re-runs the failed jobs of a workflow run.
func (c *Client) RerunFailed(repo string, run int64) error {
	return c.rest.Post(fmt.Sprintf("repos/%s/actions/runs/%d/rerun-failed-jobs", repo, run), nil, nil)
}

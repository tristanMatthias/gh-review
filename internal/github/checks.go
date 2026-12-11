package github

import (
	"cmp"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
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
	Earlier bool // there's a newer run on the same commit, but this one failed or was cancelled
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
	WorkflowID int64     `json:"workflow_id"`
	Name       string    `json:"name"`
	Event      string    `json:"event"`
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
	name := r.Name
	if r.Event != "" && !strings.HasPrefix(r.Event, "pull_request") {
		name += " (" + r.Event + ")" // as GitHub has it
	}
	return Workflow{ID: r.ID, Name: name, Number: r.Number, Attempt: r.Attempt, SHA: r.SHA, Outcome: outcome(r.Status, r.Conclusion),
		URL: r.URL, Started: r.Started, Updated: r.Updated}
}

// group is what's the same from one run of a workflow to the next.
func (r restRun) group() string { return fmt.Sprintf("%d %s %s", r.WorkflowID, r.Name, r.Event) }

const (
	perPage = 100 // the most GitHub gives at once
	pages   = 10  // the most asked for
)

// all gets every page of a list: get fetches one, and says how many it had.
func all(get func(page string) (int, error)) error {
	for p := 1; p <= pages; p++ {
		n, err := get(fmt.Sprintf("per_page=%d&page=%d", perPage, p))
		if err != nil || n < perPage {
			return err
		}
	}
	return nil
}

// runs finds the runs on commit sha, whatever set them off, and the ones
// before them on the pull request's branch.
func (c *Client) runs(repo, sha, branch string) ([]restRun, error) {
	var out []restRun
	seen := map[int64]bool{}
	get := func(query string) (int, error) {
		var resp struct {
			Runs []restRun `json:"workflow_runs"`
		}
		err := c.rest.Get(fmt.Sprintf("repos/%s/actions/runs?%s", repo, query), &resp)
		for _, r := range resp.Runs {
			if !seen[r.ID] {
				seen[r.ID] = true
				out = append(out, r)
			}
		}
		return len(resp.Runs), err
	}
	if err := all(func(page string) (int, error) { return get("head_sha=" + sha + "&" + page) }); err != nil {
		return nil, err
	}
	_, err := get(fmt.Sprintf("branch=%s&event=pull_request&per_page=%d", url.QueryEscape(branch), perPage))
	return out, err
}

// Checks fetches everything that ran on commit sha of repo, with each
// workflow's earlier runs on branch. A workflow can run more than once on
// the same commit, and one that failed or was cancelled still counts against
// it (GitHub calls the commit failing) when a later one passes, so those are here as well as each workflow's latest.
func (c *Client) Checks(repo, sha, branch string) (Checks, error) {
	var out Checks
	runs, err := c.runs(repo, sha, branch)
	if err != nil {
		return out, err
	}
	// each workflow's runs, newest first; the one shown is its latest on sha
	history := map[string][]Workflow{}
	latest := map[string]restRun{}
	for _, r := range runs {
		g := r.group()
		history[g] = append(history[g], r.workflow())
		if l, ok := latest[g]; r.SHA == sha && (!ok || r.ID > l.ID) {
			latest[g] = r
		}
	}
	var shown []Workflow
	for _, r := range runs {
		w := r.workflow()
		switch {
		case r.SHA != sha:
			continue
		case latest[r.group()].ID == r.ID:
			w.Runs = history[r.group()]
		case w.Outcome == OutcomeFailure || w.Outcome == OutcomeCancelled:
			w.Earlier, w.Runs = true, []Workflow{w}
		default:
			continue
		}
		shown = append(shown, w)
	}
	for _, h := range history {
		slices.SortFunc(h, func(a, b Workflow) int { return cmp.Compare(b.ID, a.ID) })
	}
	out.Workflows = make([]Workflow, 0, len(shown))
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for _, w := range shown {
		wg.Go(func() {
			jobs, err := c.Jobs(repo, w.ID)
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
	var checks []restCheckRun
	var statuses []restStatus
	wg.Go(func() {
		err := all(func(page string) (int, error) {
			var resp struct {
				Runs []restCheckRun `json:"check_runs"`
			}
			err := c.rest.Get(fmt.Sprintf("repos/%s/commits/%s/check-runs?%s", repo, sha, page), &resp)
			checks = append(checks, resp.Runs...)
			return len(resp.Runs), err
		})
		if err == nil {
			err = all(func(page string) (int, error) {
				var resp []restStatus
				err := c.rest.Get(fmt.Sprintf("repos/%s/commits/%s/statuses?%s", repo, sha, page), &resp)
				statuses = append(statuses, resp...)
				return len(resp), err
			})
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
	for _, r := range checks {
		// the jobs above; a workflow can also report checks of its own
		if r.App.Slug == "github-actions" && (r.URL == "" || strings.Contains(r.URL, "/actions/runs/")) {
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
		return cmp.Or(cmp.Compare(a.Outcome.Rank(), b.Outcome.Rank()), cmp.Compare(a.Name, b.Name), cmp.Compare(b.ID, a.ID))
	})
	slices.SortStableFunc(out.External, func(a, b External) int {
		return cmp.Or(cmp.Compare(a.Outcome.Rank(), b.Outcome.Rank()), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}

// Jobs fetches a workflow run's jobs and their steps.
func (c *Client) Jobs(repo string, run int64) ([]Job, error) {
	var jobs []restJob
	err := all(func(page string) (int, error) {
		var resp struct {
			Jobs []restJob `json:"jobs"`
		}
		err := c.rest.Get(fmt.Sprintf("repos/%s/actions/runs/%d/jobs?%s", repo, run, page), &resp)
		jobs = append(jobs, resp.Jobs...)
		return len(resp.Jobs), err
	})
	if err != nil {
		return nil, err
	}
	out := make([]Job, len(jobs))
	for i, j := range jobs {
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
	err := c.rest.Post(fmt.Sprintf("repos/%s/actions/runs/%d/rerun-failed-jobs", repo, run), nil, nil)
	if err == nil {
		c.wrote.Add(1)
	}
	return err
}

// Package checks is a pull request's Checks tab: what ran on its head
// commit, as one tree of workflows, jobs and steps, with the selected
// one's log beside it. It opens on the first failure, at its first error.
package checks

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/session"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Poll is how often the checks reload while any are running.
const Poll = 10 * time.Second

type kind int

const (
	rowWorkflow kind = iota // a workflow run, its jobs under it
	rowJob                  // a job, its steps under it
	rowStep
	rowOthers   // the heading over checks from other apps
	rowExternal // one of those
)

// row is a line of the tree. wf, job and step index into what's shown
// (see jobs); ext into External.
type row struct {
	kind               kind
	wf, job, step, ext int
}

// JobsMsg is an earlier run's jobs, loaded to show it.
type JobsMsg struct {
	Run  int64
	Jobs []gh.Job
	Err  error
}

type Model struct {
	s       *session.Session
	list    ui.List
	folds   ui.Folds // flipped from each row's default (see folded)
	rows    []row
	version int
	landed  bool   // the cursor has been put on the first failure
	at      string // the row the log was last placed for
	search  ui.Search

	inLog bool  // the log has the keys
	shown int64 // the job whose log the pager holds
	log   ui.Pager
	logs  map[int64]*log

	run  map[string]int     // workflow → which of its Runs is shown; 0 = this commit's
	runs map[int64][]gh.Job // earlier runs' jobs, loaded; nil while loading
	w, h int
}

func New(s *session.Session) *Model {
	m := &Model{s: s, folds: ui.Folds{}, version: -1, logs: map[int64]*log{}, run: map[string]int{}, runs: map[int64][]gh.Job{},
		log: ui.NewPager(), search: ui.NewSearch("search", "workflow, job or step…")}
	m.log.WithCursor()
	return m
}

// Count is how many checks there are, for the tab.
func Count(s *session.Session) int {
	if s.Checks == nil {
		return 0
	}
	n := len(s.Checks.External)
	for _, w := range s.Checks.Workflows {
		n += len(w.Jobs)
	}
	return n
}

// Running is whether anything hasn't finished: the tab keeps reloading.
func Running(c *gh.Checks) bool {
	if c == nil {
		return false
	}
	for _, w := range c.Workflows {
		if !w.Outcome.Done() {
			return true
		}
	}
	for _, e := range c.External {
		if !e.Outcome.Done() {
			return true
		}
	}
	return false
}

// keys work in the tree.
var keys = append(ui.ListKeys(func(m *Model) *ui.List { return &m.list }, "workflows, jobs and steps alike"), ui.Keymap[*Model]{
	{Key: ui.K.Nav.Open, Help: "into the log", Icon: "📜", When: (*Model).hasLog, Do: (*Model).enterLog, Shot: "pr-checks-log",
		Featured: "Read why CI failed: every job's log, opened at the first error.",
		Doc:      "Moves into the log beside the tree, with a cursor to move line by line. `]` and `[` jump between errors and `/` searches; `y` and `o` link to the line you're on. `h` or `esc` goes back to the tree."},
	{Key: ui.K.Nav.NextGroup, Label: "]/[", Help: "next failure", Icon: "🎯", Doc: "Jumps to the next job or step that failed; `[` goes back to the one before.", When: (*Model).hasFailure,
		Do: func(m *Model) tea.Cmd { m.seekFailure(1); return nil }},
	{Key: ui.K.Nav.PrevGroup, Hidden: true, When: (*Model).hasFailure, Do: func(m *Model) tea.Cmd { m.seekFailure(-1); return nil }},
	{Key: ui.K.List.Fold, Help: "fold", Icon: "📁", Doc: "Folds a workflow to one line, or a job's steps away; again unfolds it. Failed jobs start unfolded.", When: (*Model).onFoldable, Do: (*Model).toggleFold},
	{Key: ui.K.List.FoldAll, Help: "fold all", Icon: "🗜️", Doc: "Folds every workflow to one line, or unfolds them all.", When: (*Model).loaded, Do: (*Model).foldAll},
	{Key: ui.K.Panes.Switch, Label: "^w", Help: "switch panel", Icon: "🪟", When: (*Model).hasLog, Do: (*Model).enterLog,
		Doc: "Moves between the tree and the log, as in the diff. `ctrl+l` goes to the log and `ctrl+h` back to the tree."},
	{Key: ui.K.Panes.Right, Hidden: true, When: (*Model).hasLog, Do: (*Model).enterLog},
	{Key: ui.K.Checks.Runs, Help: "runs", Icon: "🕰️", When: (*Model).onWorkflow, Do: (*Model).pickRun, ShotType: "j",
		Doc: "Lists the workflow's runs on this branch, newest first, with their commit and when they ran; pick one to see its jobs and logs. The workflow's row says which run you're looking at."},
	{Key: ui.K.List.Search, Help: "search", Icon: "🔍", ShotType: "lint", Do: func(m *Model) tea.Cmd { return m.search.Open() },
		Doc: "Narrows the tree as you type to workflows, jobs and steps whose names match, unfolding what it finds. `enter` keeps the search; `esc` clears it."},
	{Key: ui.K.Nav.Cancel, Help: "clear search", Icon: "🧹", ShotSetup: []string{"/", "l", "i", "n", "t", "enter"}, Doc: "Clears the search and shows the whole tree again.",
		When: func(m *Model) bool { return m.search.Query() != "" }, Do: func(m *Model) tea.Cmd { m.search.Clear(); m.relayout(); return nil }},
	{Key: ui.K.Checks.Rerun, Help: "re-run failed", Icon: "🔁", Doc: "Re-runs the failed jobs of the selected workflow, after you confirm. The tab follows them as they run.",
		When: (*Model).canRerun, Do: (*Model).rerun, Featured: "See why CI failed without leaving the terminal, and re-run it."},
}...)

// logKeys work in the log.
var logKeys = append(ui.PagerKeys(func(m *Model) *ui.Pager { return &m.log }), ui.Keymap[*Model]{
	{Key: ui.K.Nav.NextGroup, Label: "]/[", Help: "next error", Icon: "🎯", Doc: "Jumps to the next error in the log; `[` goes back to the one before.", When: (*Model).hasErrors,
		Do: func(m *Model) tea.Cmd { m.nextError(1); return nil }},
	{Key: ui.K.Nav.PrevGroup, Hidden: true, When: (*Model).hasErrors, Do: func(m *Model) tea.Cmd { m.nextError(-1); return nil }},
	{Key: ui.K.Panes.Switch, Label: "^w", Help: "switch panel", Icon: "🪟", Doc: "Goes back to the tree; `ctrl+h` does too.", Do: (*Model).leaveLog},
	{Key: ui.K.Panes.Left, Hidden: true, Do: (*Model).leaveLog},
	{Key: ui.K.Checks.CloseLog, Label: "h/esc", Help: "back to the tree", Icon: "🔙", Doc: "Leaves the log for the tree, on the step you were reading.", Do: (*Model).leaveLog},
	{Key: ui.K.Checks.Rerun, Help: "re-run failed", Icon: "🔁", Doc: "Re-runs the failed jobs of this job's workflow, after you confirm.", When: (*Model).canRerun, Do: (*Model).rerun},
}...)

func (m *Model) keys() ui.Keymap[*Model] {
	if m.inLog {
		return logKeys
	}
	return keys
}

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h }

func (m *Model) Help() []ui.HelpSection {
	if m.inLog {
		return []ui.HelpSection{logKeys.Section(m, "Checks · log")}
	}
	return []ui.HelpSection{keys.Section(m, "Checks")}
}

// Shots: the tree's keys, then the log's, reached by moving into the first
// failure's log.
func (m *Model) Shots() []ui.Shot {
	log := ui.Named(logKeys.Shots(m), "log")
	for i := range log {
		log[i].Before = append(ui.K.Nav.Open.Press(), log[i].Before...)
		log[i].Ready = nil
	}
	return append(keys.Shots(m), log...)
}

// Typing is whether a search field has the keys.
func (m *Model) Typing() bool {
	if m.inLog {
		return m.log.Typing()
	}
	return m.search.Typing()
}

// Claims is the keys this tab always takes, so the page around it can
// check none of its own are hidden.
func Claims() [][]ui.Key { return [][]ui.Key{keys.Claims(), logKeys.Claims()} }

func (m *Model) Update(msg tea.Msg) (tea.Cmd, bool) {
	m.ensure()
	cmd, ok := m.update(msg)
	return tea.Batch(cmd, m.follow()), ok
}

func (m *Model) update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case LogMsg:
		m.gotLog(msg)
		return nil, true
	case JobsMsg:
		m.runs[msg.Run] = msg.Jobs
		if msg.Err != nil {
			delete(m.runs, msg.Run)
			return ui.Fail(msg.Err), true
		}
		m.relayout()
		return nil, true
	case tea.KeyPressMsg:
		switch {
		case m.inLog && m.log.Typing():
			return m.log.Update(msg), true
		case !m.inLog && m.search.Typing():
			cmd, changed := m.search.Update(msg)
			if changed {
				m.relayout()
			}
			return cmd, true
		}
		return m.keys().Handle(m, msg)
	case ui.ClickMsg:
		switch msg.Kind {
		case "checks":
			m.leaveLog()
			i := m.list.Click(msg.Y)
			if msg.Double && m.foldable(m.rows[i]) {
				return m.toggleFold(), true
			}
			return nil, true
		case "checklog":
			if m.hasLog() {
				m.enterLog()
				m.log.SetCursor(m.log.Offset() + msg.Y)
			}
			return nil, true
		}
	case ui.WheelMsg:
		if msg.Kind == "checklog" {
			m.log.ScrollBy(msg.Delta)
		} else {
			m.list.Wheel(msg.Delta)
		}
		return nil, true
	}
	return nil, false
}

// ---- the tree ----

func (m *Model) loaded() bool { return m.s.Checks != nil }

func (m *Model) cur() (row, bool) {
	if m.list.Cursor < len(m.rows) {
		return m.rows[m.list.Cursor], true
	}
	return row{}, false
}

// workflow is workflow wi as shown: its latest run, or the earlier one
// picked with < and >, with that run's jobs.
func (m *Model) workflow(wi int) gh.Workflow {
	w := m.s.Checks.Workflows[wi]
	if i := m.run[w.Name]; i > 0 && i < len(w.Runs) {
		old := w.Runs[i]
		old.Runs, old.Jobs = w.Runs, m.runs[old.ID]
		return old
	}
	return w
}

// valid is whether r still points at something: switching runs changes
// which jobs there are.
func (m *Model) valid(r row) bool {
	c := m.s.Checks
	switch r.kind {
	case rowOthers:
		return true
	case rowExternal:
		return r.ext < len(c.External)
	}
	if r.wf >= len(c.Workflows) {
		return false
	}
	jobs := m.workflow(r.wf).Jobs
	switch r.kind {
	case rowJob:
		return r.job < len(jobs)
	case rowStep:
		return r.job < len(jobs) && r.step < len(jobs[r.job].Steps)
	}
	return true
}

func (m *Model) job(r row) gh.Job   { return m.workflow(r.wf).Jobs[r.job] }
func (m *Model) step(r row) gh.Step { return m.job(r).Steps[r.step] }

// key names a row so the cursor and folds survive a reload.
func (m *Model) key(r row) string {
	switch r.kind {
	case rowWorkflow:
		return "w:" + m.workflow(r.wf).Name
	case rowJob:
		return fmt.Sprintf("j:%s/%s", m.workflow(r.wf).Name, m.job(r).Name)
	case rowStep:
		return fmt.Sprintf("s:%s/%s/%d", m.workflow(r.wf).Name, m.job(r).Name, r.step)
	case rowOthers:
		return "others"
	}
	return "e:" + m.s.Checks.External[r.ext].Name
}

// folded is whether r's children are hidden: a job's steps start hidden
// unless it failed; space flips that.
func (m *Model) folded(r row) bool {
	def := r.kind == rowJob && m.job(r).Outcome != gh.OutcomeFailure
	return def != m.folds[m.key(r)]
}

func (m *Model) foldable(r row) bool {
	return r.kind == rowWorkflow || r.kind == rowOthers || (r.kind == rowJob && len(m.job(r).Steps) > 0)
}

// ensure lays the tree out again when the checks change.
func (m *Model) ensure() {
	if m.version != m.s.Version && m.s.Checks != nil {
		m.version = m.s.Version
		m.relayout()
	}
}

// relayout builds the rows, keeping the cursor on the same one; the first
// time, it lands on the first failure. A search shows what matches and
// what it's in, folded or not.
func (m *Model) relayout() {
	keep := ""
	if r, ok := m.cur(); ok && m.landed && m.valid(r) {
		keep = m.key(r)
	}
	q := m.search.Query()
	match := func(name string) bool { return q != "" && m.search.Match(name) }
	c := m.s.Checks
	m.rows = m.rows[:0]
	for wi := range c.Workflows {
		w := m.workflow(wi)
		wr := row{kind: rowWorkflow, wf: wi}
		var kids []row
		for ji, j := range w.Jobs {
			jr := row{kind: rowJob, wf: wi, job: ji}
			var steps []row
			for si, s := range j.Steps {
				if q == "" || match(s.Name) {
					steps = append(steps, row{kind: rowStep, wf: wi, job: ji, step: si})
				}
			}
			switch {
			case q == "" && m.folded(jr):
				kids = append(kids, jr)
			case q == "" || match(j.Name) || len(steps) > 0:
				kids = append(append(kids, jr), steps...)
			}
		}
		switch {
		case q == "" && m.folded(wr):
			m.rows = append(m.rows, wr)
		case q == "" || match(w.Name) || len(kids) > 0:
			m.rows = append(append(m.rows, wr), kids...)
		}
	}
	if len(c.External) > 0 {
		var ext []row
		for ei, e := range c.External {
			if q == "" || match(e.Name) {
				ext = append(ext, row{kind: rowExternal, ext: ei})
			}
		}
		if others := (row{kind: rowOthers}); q == "" || len(ext) > 0 {
			m.rows = append(m.rows, others)
			if q != "" || !m.folded(others) {
				m.rows = append(m.rows, ext...)
			}
		}
	}
	m.list.Layout(len(m.rows), nil)
	switch {
	case keep != "":
		m.list.Land(func(i int) bool { return m.key(m.rows[i]) == keep })
	case !m.landed && len(m.rows) > 0:
		m.landed = true
		m.list.Top()
		if !m.list.Seek(1, m.failed) && !m.failed(0) {
			m.list.Seek(1, m.running)
		}
	}
}

func (m *Model) outcome(r row) gh.Outcome {
	switch r.kind {
	case rowWorkflow:
		return m.workflow(r.wf).Outcome
	case rowJob:
		return m.job(r).Outcome
	case rowStep:
		return m.step(r).Outcome
	case rowExternal:
		return m.s.Checks.External[r.ext].Outcome
	}
	return gh.OutcomeSkipped
}

// failed is whether row i is the deepest thing shown that failed: a
// failed step, or a failed job whose steps are folded away.
func (m *Model) failed(i int) bool {
	r := m.rows[i]
	if m.outcome(r) != gh.OutcomeFailure {
		return false
	}
	switch r.kind {
	case rowStep, rowExternal:
		return true
	case rowJob:
		return m.folded(r) || m.job(r).FailedStep() < 0
	}
	return false
}

func (m *Model) running(i int) bool {
	r := m.rows[i]
	return r.kind == rowJob && m.outcome(r) == gh.OutcomeRunning
}

func (m *Model) hasFailure() bool {
	for i := range m.rows {
		if m.failed(i) {
			return true
		}
	}
	return false
}

func (m *Model) seekFailure(d int) {
	if m.list.Seek(d, m.failed) {
		return
	}
	for i := range m.rows { // wrap around
		if j := i; d < 0 {
			j = len(m.rows) - 1 - i
			if m.failed(j) {
				m.list.Set(j)
				return
			}
		} else if m.failed(j) {
			m.list.Set(j)
			return
		}
	}
}

func (m *Model) onFoldable() bool {
	r, ok := m.cur()
	return ok && m.foldable(r)
}

func (m *Model) onWorkflow() bool {
	r, ok := m.cur()
	return ok && (r.kind == rowWorkflow || r.kind == rowJob || r.kind == rowStep) && len(m.workflow(r.wf).Runs) > 1
}

// parent is the row r folds into: a step's job, a job's workflow.
func (m *Model) parent(r row) row {
	switch r.kind {
	case rowStep:
		return row{kind: rowJob, wf: r.wf, job: r.job}
	case rowJob:
		if !m.foldable(r) {
			return row{kind: rowWorkflow, wf: r.wf}
		}
	case rowExternal:
		return row{kind: rowOthers}
	}
	return r
}

func (m *Model) toggleFold() tea.Cmd {
	r, ok := m.cur()
	if !ok {
		return nil
	}
	if r.kind == rowStep || r.kind == rowExternal {
		r = m.parent(r)
	}
	k := m.key(r)
	m.folds.Toggle(k)
	m.relayout()
	m.list.Land(func(i int) bool { return m.key(m.rows[i]) == k })
	return nil
}

func (m *Model) foldAll() tea.Cmd {
	var keys []string
	for wi := range m.s.Checks.Workflows {
		keys = append(keys, m.key(row{kind: rowWorkflow, wf: wi}))
	}
	if len(m.s.Checks.External) > 0 {
		keys = append(keys, "others")
	}
	m.folds.All(keys)
	r, _ := m.cur()
	top := row{kind: rowWorkflow, wf: r.wf}
	if r.kind == rowOthers || r.kind == rowExternal {
		top = row{kind: rowOthers}
	}
	k := m.key(top)
	m.relayout()
	m.list.Land(func(i int) bool { return m.key(m.rows[i]) == k })
	return nil
}

// pickRun lists the workflow's runs to pick one to show.
func (m *Model) pickRun() tea.Cmd {
	r, _ := m.cur()
	w := m.s.Checks.Workflows[r.wf]
	items := make([]ui.Line, len(w.Runs))
	for i, run := range w.Runs {
		items[i] = append(ui.L(ui.OutcomeSeg(run.Outcome), ui.S(fmt.Sprintf(" #%d", run.Number), ui.Title), ui.S("  "+short(run.SHA), ui.FgS(ui.Teal)),
			ui.S("  "+m.commitsAgo(run.SHA), ui.Dim), ui.Gap(2)), ui.Age(run.Started)...)
	}
	return ui.Pick(w.Name+" runs on "+m.s.PR.HeadRef, items, m.run[w.Name], func(i int) tea.Cmd { return m.showRun(r.wf, i) })
}

// commitsAgo says how far back a run's commit is: "latest commit", or
// "a push before".
func (m *Model) commitsAgo(sha string) string {
	if sha == m.s.PR.HeadSHA {
		return "latest commit"
	}
	return "earlier push"
}

// showRun shows the workflow's i-th run (0 = latest), loading its jobs
// the first time.
func (m *Model) showRun(wf, i int) tea.Cmd {
	w := m.s.Checks.Workflows[wf]
	m.run[w.Name] = i
	k := m.key(row{kind: rowWorkflow, wf: wf})
	var cmd tea.Cmd
	if run := w.Runs[i]; i > 0 {
		if _, ok := m.runs[run.ID]; !ok {
			m.runs[run.ID] = nil
			repo := m.s.PR.Repo
			cmd = func() tea.Msg {
				jobs, err := m.s.GH.Jobs(repo, run.ID)
				return JobsMsg{Run: run.ID, Jobs: jobs, Err: err}
			}
		}
	}
	m.relayout()
	m.list.Land(func(i int) bool { return m.key(m.rows[i]) == k })
	return cmd
}

// rerunnable is the shown run of the workflow the cursor is in, if it
// failed.
func (m *Model) rerunnable() (gh.Workflow, bool) {
	r, ok := m.cur()
	if !ok || r.kind == rowOthers || r.kind == rowExternal {
		return gh.Workflow{}, false
	}
	w := m.workflow(r.wf)
	return w, w.Outcome == gh.OutcomeFailure
}

func (m *Model) canRerun() bool { _, ok := m.rerunnable(); return ok }

func (m *Model) rerun() tea.Cmd {
	w, _ := m.rerunnable()
	var failed []string
	for _, j := range w.Jobs {
		if j.Outcome == gh.OutcomeFailure {
			failed = append(failed, j.Name)
		}
	}
	body := fmt.Sprintf("Re-runs %s in %s #%d: %s.", ui.Plural(len(failed), "failed job"), w.Name, w.Number, strings.Join(failed, ", "))
	return ui.Confirm("Re-run failed jobs?", body, m.s.Rerun(w))
}

// Link is what's selected, for y and o: a log line, a step, a job, a
// workflow run or another app's check.
func (m *Model) Link() (string, string) {
	r, ok := m.cur()
	if !ok || m.s.Checks == nil {
		return "", ""
	}
	switch r.kind {
	case rowWorkflow:
		return m.workflow(r.wf).URL, "workflow run"
	case rowJob, rowStep:
		j := m.job(r)
		if l := m.logs[j.ID]; m.inLog && l != nil && l.err == nil {
			step, line := l.place(j, m.log.Cursor())
			return fmt.Sprintf("%s#step:%d:%d", j.URL, step, line), "log line"
		}
		if r.kind == rowStep {
			return fmt.Sprintf("%s#step:%d:1", j.URL, m.step(r).Number), "step"
		}
		return j.URL, "job"
	case rowExternal:
		return m.s.Checks.External[r.ext].URL, "check"
	}
	return "", ""
}

// ---- view ----

// summaryH is the bar and legend across the top, and a gap.
const summaryH = 6

func (m *Model) leftW() int { return min(46, max(30, m.w*2/5)) }
func (m *Model) bodyH() int { return max(1, m.h-summaryH) }

func (m *Model) View() *lipgloss.Layer {
	m.ensure()
	root := ui.Canvas(m.h)
	lw, bodyH := m.leftW(), m.bodyH()
	switch {
	case m.s.Checks == nil && m.s.ChecksErr != nil:
		return root.AddLayers(lipgloss.NewLayer(ui.Failed(m.s.ChecksErr, m.w)).Y(1))
	case m.s.Checks == nil:
		l, div, r := ui.Split(ui.FitLines(ui.SkelTree(lw-1, min(bodyH, 10), 1), lw, bodyH), lw,
			ui.FitLines(ui.SkelLines(min(m.w-lw-4, 60), 8, 1), m.w-lw-2, bodyH), bodyH)
		return root.AddLayers(lipgloss.NewLayer(ui.SkelBar(m.w-4, 0)).X(2), l.Y(summaryH), div.Y(summaryH), r.X(lw+2).Y(summaryH))
	case len(m.rows) == 0 && m.search.Query() == "":
		return root.AddLayers(lipgloss.NewLayer(ui.Empty("nothing ran on this commit", m.w)).Y(1))
	}
	root.AddLayers(lipgloss.NewLayer(m.summary(m.w - 2)).X(1))
	listH := bodyH
	if m.search.Shown() {
		listH -= m.search.Height()
		m.search.SetWidth(lw - 1)
		root.AddLayers(lipgloss.NewLayer(m.search.View(lw - 1)).Y(m.h - m.search.Height()))
	}
	m.list.Resize(listH)
	left := ui.Empty("nothing matches", lw)
	if len(m.rows) > 0 {
		left = m.list.View(lw, func(i int, sel bool) []string { return []string{m.search.Paint(m.renderRow(i, sel && !m.inLog, lw))} })
	}
	rw := m.w - lw - 3
	l, div, r := ui.Split(left, lw, ui.FitLines(m.detail(rw), rw, bodyH), bodyH)
	return root.AddLayers(l.Y(summaryH).ID(ui.Zone("checks", 0)), div.Y(summaryH), r.X(lw+2).Y(summaryH).ID(ui.Zone("checklog", 0)))
}

// summary is the panel across the top: which commit ran and when, a
// count of what failed, and the bar of every job and check by outcome.
func (m *Model) summary(w int) string {
	n := map[gh.Outcome]int{}
	var took time.Duration
	var started time.Time
	for wi := range m.s.Checks.Workflows {
		wf := m.workflow(wi)
		for _, j := range wf.Jobs {
			n[j.Outcome]++
		}
		took = max(took, wf.Took())
		if started.IsZero() || (!wf.Started.IsZero() && wf.Started.Before(started)) {
			started = wf.Started
		}
	}
	for _, e := range m.s.Checks.External {
		n[e.Outcome]++
	}
	total := 0
	for _, v := range n {
		total += v
	}
	parts := []ui.Part{
		{N: n[gh.OutcomeSuccess], Color: ui.Green, Label: "passed"},
		{N: n[gh.OutcomeFailure], Color: ui.Red, Label: "failed"},
		{N: n[gh.OutcomeRunning], Color: ui.Yellow, Label: "running"},
		{N: n[gh.OutcomeQueued] + n[gh.OutcomeSkipped] + n[gh.OutcomeCancelled], Color: ui.Muted, Label: "other"},
	}
	var shown []ui.Part
	for _, p := range parts {
		if p.N > 0 {
			shown = append(shown, p)
		}
	}
	metric := ui.Metric{Value: "✓", Label: "all passed", Color: ui.Green}
	switch {
	case n[gh.OutcomeFailure] > 0:
		metric = ui.Metric{Value: fmt.Sprint(n[gh.OutcomeFailure]), Label: "failed", Color: ui.Red}
	case n[gh.OutcomeRunning]+n[gh.OutcomeQueued] > 0:
		metric = ui.Metric{Value: fmt.Sprint(n[gh.OutcomeRunning] + n[gh.OutcomeQueued]), Label: "running", Color: ui.Yellow}
	}
	panel := ui.Panel{PadX: 1}
	inner := panel.Inner(w)
	mw, block := metric.Width(), metric.Lines()
	rw := inner - mw - 2

	sha := m.s.PR.HeadSHA
	for wi := range m.s.Checks.Workflows { // an earlier run picked: its commit
		if wf := m.workflow(wi); m.run[wf.Name] > 0 {
			sha = wf.SHA
		}
	}
	title := ui.L(ui.S("commit ", ui.Dim), ui.S(short(sha), ui.FgS(ui.Teal).Bold(true)), ui.S("  "+m.commitsAgo(sha), ui.Soft))
	if !started.IsZero() {
		title = append(append(title, ui.S(" · ran ", ui.Dim)), ui.Age(started)...)
		title = append(title, ui.S(" ago", ui.Dim))
	}
	right := ui.L(ui.S("took ", ui.Dim), ui.S(ui.Duration(took), ui.Bold))
	legend := append(ui.Legend(shown), ui.S(fmt.Sprintf("   · %s across %s", ui.Plural(total, "check"), ui.Plural(len(m.s.Checks.Workflows), "workflow")), ui.Dim))
	return panel.Render([]string{
		block[0] + "  " + ui.Spread(title, right, rw, nil),
		block[1] + "  " + ui.Spread(legend, nil, rw, nil),
		strings.Repeat(" ", mw+2) + ui.Progress(parts, rw).Render(rw, nil),
	}, w)
}

func (m *Model) renderRow(i int, sel bool, w int) string {
	r := m.rows[i]
	bg, bar := ui.Selected(sel)
	l := ui.L(bar)
	var right ui.Line
	fold := func(r row) ui.Seg {
		if !m.foldable(r) {
			return ui.Gap(2)
		}
		return ui.Fold(m.folded(r) && m.search.Query() == "")
	}
	switch r.kind {
	case rowWorkflow:
		wf := m.workflow(r.wf)
		l = append(l, fold(r), ui.OutcomeSeg(wf.Outcome), ui.S(" "+wf.Name, ui.Title))
		if wf.Number > 0 {
			st := ui.Dim
			if m.run[wf.Name] > 0 { // an earlier run: say so
				st = ui.FgS(ui.Yellow)
			}
			l = append(l, ui.S(fmt.Sprintf(" #%d", wf.Number), st))
		}
		right = ui.L(ui.S(ui.Duration(wf.Took()), ui.Dim))
		if m.folded(r) {
			right = ui.L(ui.S(ui.Plural(len(wf.Jobs), "job"), ui.Dim))
		}
	case rowJob:
		j := m.job(r)
		l = append(l, ui.Gap(2), fold(r), ui.OutcomeSeg(j.Outcome), ui.S(" "+j.Name, nameStyle(j.Outcome)))
		right = ui.L(ui.S(ui.Duration(j.Took()), ui.Dim))
	case rowStep:
		s := m.step(r)
		l = append(l, ui.Gap(6), ui.OutcomeSeg(s.Outcome), ui.S(" "+s.Name, nameStyle(s.Outcome)))
		right = ui.L(ui.S(ui.Duration(s.Took()), ui.Dim))
	case rowOthers:
		l = append(l, fold(r), ui.S("other checks", ui.Title))
		right = ui.L(ui.S(fmt.Sprint(len(m.s.Checks.External)), ui.Dim))
	case rowExternal:
		e := m.s.Checks.External[r.ext]
		l = append(l, ui.Gap(4), ui.OutcomeSeg(e.Outcome), ui.S(" "+e.Name, nameStyle(e.Outcome)))
	}
	return ui.Spread(l, append(right, ui.Gap(1)), w, bg)
}

func nameStyle(o gh.Outcome) lipgloss.Style {
	switch o {
	case gh.OutcomeFailure:
		return ui.FgS(ui.Red)
	case gh.OutcomeSkipped, gh.OutcomeCancelled, gh.OutcomeQueued:
		return ui.Dim
	}
	return ui.Soft
}

// detail is the right pane: a job or step's log, a workflow's runs, or
// what another app said about its check.
func (m *Model) detail(w int) []string {
	r, ok := m.cur()
	if !ok {
		return nil
	}
	head := func(o gh.Outcome, name string, right ui.Line) []string {
		return []string{ui.Spread(ui.L(ui.OutcomeSeg(o), ui.S(" "+name, ui.Title)), right, w, nil), ui.Rule(w)}
	}
	switch r.kind {
	case rowJob, rowStep:
		return m.logView(r, w)
	case rowWorkflow:
		wf := m.workflow(r.wf)
		out := head(wf.Outcome, wf.Name, ui.L(ui.S(ui.Duration(wf.Took()), ui.Dim)))
		if len(wf.Runs) > 1 {
			out = append(out, ui.L(ui.S("runs on this branch", ui.Dim), ui.S("  ", ui.Dim), ui.S("<", ui.FgS(ui.Blue).Bold(true)), ui.S(" older  ", ui.Dim),
				ui.S(">", ui.FgS(ui.Blue).Bold(true)), ui.S(" newer", ui.Dim)).Render(w, nil))
		}
		for i, run := range wf.Runs {
			bar := ui.Gap(1)
			if i == m.run[wf.Name] {
				bar = ui.Mark(ui.Blue)
			}
			this := ""
			if run.SHA == m.s.PR.HeadSHA {
				this = "  latest commit"
			}
			out = append(out, ui.Spread(ui.L(bar, ui.Gap(1), ui.OutcomeSeg(run.Outcome), ui.S(fmt.Sprintf(" #%d", run.Number), ui.Title),
				ui.S("  "+short(run.SHA), ui.FgS(ui.Teal)), ui.S(this, ui.Dim)), ui.Age(run.Started), w, nil))
		}
		return out
	case rowExternal:
		e := m.s.Checks.External[r.ext]
		b := ui.Lookup(ui.OutcomeBadges, e.Outcome)
		out := head(e.Outcome, e.Name, ui.L(ui.S(b.Label, ui.FgS(b.Color))))
		if e.Description != "" {
			out = append(out, ui.L(ui.S(e.Description, ui.Soft)).Render(w, nil), "")
		}
		if e.URL != "" {
			out = append(out, ui.L(ui.S(ui.K.App.Open.Label(), ui.FgS(ui.Blue).Bold(true)), ui.S(" opens "+e.URL, ui.Dim)).Render(w, nil))
		}
		return out
	}
	return []string{ui.Empty("checks from apps other than GitHub Actions", w)}
}

func short(sha string) string { return sha[:min(7, len(sha))] }

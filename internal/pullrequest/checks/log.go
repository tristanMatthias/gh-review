package checks

import (
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// LogMsg is a job's log, loaded.
type LogMsg struct {
	Job  int64
	Text string
	Err  error
}

// log is a job's log as it's shown: rendered lines, when each was
// printed (to find a step's lines), and which are errors.
type log struct {
	lines  []string
	times  []time.Time
	errors []int
	err    error
}

var (
	stamp = regexp.MustCompile(`^(\d{4}-\d\d-\d\dT[\d:.]+Z) ?`)
	// failing is a line a test run or build prints when something broke.
	failing = regexp.MustCompile(`^(--- FAIL|FAIL\b|panic:|fatal error:|Error:|error:|ERROR\b|npm ERR!|E   )|\berror\[|: error:|\bFAILED\b`)
)

// parseLog turns GitHub's raw log into lines to show: timestamps off,
// groups as headings, errors in red and remembered for ] and [.
func parseLog(raw string, w int) *log {
	l := &log{}
	var at time.Time
	add := func(line ui.Line, isErr bool) {
		if isErr {
			l.errors = append(l.errors, len(l.lines))
		}
		l.lines = append(l.lines, line.Render(w, nil))
		l.times = append(l.times, at)
	}
	inFail := false // under a failing test: its indented output says why
	for _, s := range strings.Split(strings.TrimRight(raw, "\n"), "\n") {
		s = strings.TrimRight(s, "\r")
		if m := stamp.FindStringSubmatch(s); m != nil {
			at, _ = time.Parse(time.RFC3339Nano, m[1])
			s = s[len(m[0]):]
		}
		s = strings.ReplaceAll(s, "\t", "    ")
		if inFail = inFail && strings.HasPrefix(s, " "); inFail {
			add(ui.L(ui.S(s, ui.FgS(ui.Red).Faint(true))), false)
			continue
		}
		switch {
		case strings.HasPrefix(s, "##[group]"):
			add(ui.L(ui.S("▸ "+strings.TrimPrefix(s, "##[group]"), ui.FgS(ui.Blue).Bold(true))), false)
		case strings.HasPrefix(s, "##[endgroup]"):
		case strings.HasPrefix(s, "##[error]"):
			add(ui.L(ui.S("✗ "+strings.TrimPrefix(s, "##[error]"), ui.FgS(ui.Red).Bold(true))), true)
		case strings.HasPrefix(s, "##[warning]"):
			add(ui.L(ui.S("⚠ "+strings.TrimPrefix(s, "##[warning]"), ui.FgS(ui.Yellow))), false)
		case strings.HasPrefix(s, "##["):
			add(ui.L(ui.S(s[strings.Index(s, "]")+1:], ui.Dim)), false)
		case failing.MatchString(s):
			add(ui.L(ui.S(s, ui.FgS(ui.Red))), true)
			inFail = strings.HasPrefix(s, "--- FAIL")
		case strings.HasPrefix(s, "ok "):
			add(ui.L(ui.S(s, ui.FgS(ui.Green))), false)
		default:
			add(ui.L(ui.S(s, ui.Soft)), false)
		}
	}
	return l
}

// stepLine is the first line step i of j printed, or -1: lines are
// matched to steps by when they were printed.
func (l *log) stepLine(j gh.Job, i int) int {
	s := j.Steps[i]
	if s.Started.IsZero() {
		return -1
	}
	end := s.Completed
	if i+1 < len(j.Steps) && !j.Steps[i+1].Started.IsZero() {
		end = j.Steps[i+1].Started
	}
	for n, t := range l.times {
		if !t.Before(s.Started.Truncate(time.Second)) && (end.IsZero() || t.Before(end.Add(time.Second))) {
			return n
		}
	}
	return -1
}

// place is which step line n is in, by its number, and the line within it
// (from 1): GitHub's log links are #step:N:L.
func (l *log) place(j gh.Job, n int) (step, line int) {
	step, first := 1, 0
	for i, s := range j.Steps {
		if at := l.stepLine(j, i); at >= 0 && at <= n {
			step, first = s.Number, at
		}
	}
	return step, n - first + 1
}

// line is place backwards: where line n of a step (by its number) is.
func (l *log) line(j gh.Job, step, n int) int {
	first := 0
	for i, s := range j.Steps {
		if s.Number == step {
			first = max(0, l.stepLine(j, i))
		}
	}
	return max(0, min(first+n-1, len(l.lines)-1))
}

// start is where to open the log for row r: the step's first line, or
// the job's first error (else its end, where a failure usually is).
func (l *log) start(r row, j gh.Job) int {
	if r.kind == rowStep {
		if n := l.stepLine(j, r.step); n >= 0 {
			if s := j.Steps[r.step]; s.Outcome == gh.OutcomeFailure { // straight to why
				if i, _ := slices.BinarySearch(l.errors, n); i < len(l.errors) {
					return l.errors[i]
				}
			}
			return n
		}
	}
	if len(l.errors) > 0 {
		return l.errors[0]
	}
	return len(l.lines) - 1
}

// ---- in the model ----

// logJob is the job of the selected row, and whether it has a log yet:
// GitHub serves one only once its job is done.
func (m *Model) logJob() (gh.Job, bool) {
	r, ok := m.cur()
	if !ok || (r.kind != rowJob && r.kind != rowStep) {
		return gh.Job{}, false
	}
	j := m.job(r)
	return j, j.Outcome.Done() && j.Outcome != gh.OutcomeSkipped && j.ID != 0
}

func (m *Model) hasLog() bool {
	j, ok := m.logJob()
	l := m.logs[j.ID]
	return ok && l != nil && l.err == nil && len(l.lines) > 0
}

// follow keeps the log beside the tree on the selected job, loading it
// the first time, and placed at the selected step or the first error.
func (m *Model) follow() tea.Cmd {
	r, ok := m.cur()
	j, done := m.logJob()
	if !ok || !done {
		return nil
	}
	l, asked := m.logs[j.ID]
	if !asked {
		m.logs[j.ID] = nil // asked for
		repo := m.s.PR.Repo
		return func() tea.Msg {
			text, err := m.s.GH.JobLog(repo, j.ID)
			return LogMsg{Job: j.ID, Text: text, Err: err}
		}
	}
	if l == nil || l.err != nil {
		return nil
	}
	if k := m.key(r); m.shown != j.ID || m.at != k {
		if m.shown != j.ID {
			m.log.ClearSearch()
			m.log.SetLines(l.lines)
			m.log.SetMarks(l.errors, ui.Red)
		}
		m.shown, m.at = j.ID, k
		m.log.Resize(m.logH())
		m.log.Reveal(l.start(r, j))
	}
	return nil
}

func (m *Model) gotLog(msg LogMsg) {
	l := &log{err: msg.Err}
	if msg.Err == nil {
		l = parseLog(msg.Text, max(20, m.w-m.leftW()-6))
	}
	m.logs[msg.Job] = l
	m.at = "" // place it afresh
}

// enterLog gives the log the keys, its cursor where it was placed.
func (m *Model) enterLog() tea.Cmd {
	m.inLog = true
	m.log.Focus(true)
	return nil
}

// leaveLog gives the keys back to the tree, on the step the log's cursor
// is in.
func (m *Model) leaveLog() tea.Cmd {
	if !m.inLog {
		return nil
	}
	m.inLog = false
	m.log.Focus(false)
	r, _ := m.cur()
	j := m.job(r)
	if l := m.logs[j.ID]; l != nil && !m.folded(row{kind: rowJob, wf: r.wf, job: r.job}) {
		step, _ := l.place(j, m.log.Cursor())
		for i, s := range j.Steps {
			if s.Number == step {
				k := m.key(row{kind: rowStep, wf: r.wf, job: r.job, step: i})
				m.list.Land(func(n int) bool { return m.key(m.rows[n]) == k })
				m.at = k // already placed: keep the log where it is
			}
		}
	}
	return nil
}

// nextError jumps to the log's next error (d = 1) or the one before.
func (m *Model) nextError(d int) {
	l := m.logs[m.shown]
	if l == nil || len(l.errors) == 0 {
		return
	}
	i, found := slices.BinarySearch(l.errors, m.log.Cursor())
	switch {
	case d > 0 && found:
		i++
	case d < 0:
		i--
	}
	i = (i%len(l.errors) + len(l.errors)) % len(l.errors)
	m.log.Reveal(l.errors[i])
}

func (m *Model) hasErrors() bool {
	l := m.logs[m.shown]
	return l != nil && len(l.errors) > 0
}

// logH is the log's height under its heading.
func (m *Model) logH() int { return max(1, m.bodyH()-2) }

// logView is the right pane for a job or step: its log, or while the job
// runs, its steps.
func (m *Model) logView(r row, w int) []string {
	j := m.job(r)
	name := j.Name
	if r.kind == rowStep {
		name += " › " + m.step(r).Name
	}
	l, done := m.logs[j.ID], j.Outcome.Done()
	right := ui.L(ui.S(ui.Duration(j.Took()), ui.Dim))
	if l != nil && l.err == nil {
		right = m.log.Status()
		if len(l.errors) > 0 {
			right = append(ui.L(ui.S(ui.Plural(len(l.errors), "error"), ui.FgS(ui.Red)), ui.Gap(2)), right...)
		}
	}
	out := []string{ui.Spread(ui.L(ui.OutcomeSeg(j.Outcome), ui.S(" "+name, ui.Title)), right, w, nil), ui.Rule(w)}
	switch {
	case !done || j.Outcome == gh.OutcomeSkipped: // no log yet: its steps so far
		for _, s := range j.Steps {
			out = append(out, ui.Spread(ui.L(ui.Gap(2), ui.OutcomeSeg(s.Outcome), ui.S(" "+s.Name, nameStyle(s.Outcome))), ui.L(ui.S(ui.Duration(s.Took()), ui.Dim)), w, nil))
		}
		return append(out, "", ui.L(ui.S("  the log shows here once the job finishes", ui.Dim)).Render(w, nil))
	case l == nil: // loading
		return append(out, ui.SkelLines(min(w-2, 72), m.logH(), 2)...)
	case l.err != nil:
		return append(out, ui.Failed(l.err, w))
	}
	m.log.Resize(m.logH())
	return append(out, strings.Split(m.log.View(w), "\n")...)
}

// FirstErrors is up to n of the lines in a raw job log that say why it
// failed, without timestamps or markers: for a summary elsewhere.
func FirstErrors(raw string, n int) []string {
	var out []string
	for _, s := range strings.Split(raw, "\n") {
		s = strings.TrimRight(s, "\r")
		if m := stamp.FindStringSubmatch(s); m != nil {
			s = s[len(m[0]):]
		}
		switch {
		case strings.HasPrefix(s, "##[error]"):
			s = strings.TrimPrefix(s, "##[error]")
		case strings.HasPrefix(s, "##["), !failing.MatchString(s):
			continue
		}
		if s = strings.TrimSpace(strings.ReplaceAll(s, "\t", " ")); s != "" && len(out) < n {
			out = append(out, s)
		}
	}
	return out
}

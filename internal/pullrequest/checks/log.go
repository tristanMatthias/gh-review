package checks

import (
	"regexp"
	"slices"
	"strings"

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

// log is a job's log as it's shown: rendered lines, and which of them are
// errors and step headings.
type log struct {
	lines  []string
	errors []int
	err    error
}

var (
	stamp = regexp.MustCompile(`^\d{4}-\d\d-\d\dT[\d:.]+Z ?`)
	// failing is a line a test run or build prints when something broke.
	failing = regexp.MustCompile(`^(--- FAIL|FAIL\b|panic:|fatal error:|Error:|error:|ERROR\b|npm ERR!|E   )|\berror\[|: error:|\bFAILED\b`)
)

// parseLog turns GitHub's raw log into lines to show: timestamps off,
// groups as headings, errors in red and remembered for ] and [.
func parseLog(raw string, w int) log {
	var l log
	add := func(line ui.Line, isErr bool) {
		if isErr {
			l.errors = append(l.errors, len(l.lines))
		}
		l.lines = append(l.lines, line.Render(w, nil))
	}
	inFail := false // under a failing test: its indented output says why
	for _, s := range strings.Split(strings.TrimRight(raw, "\n"), "\n") {
		s = strings.ReplaceAll(stamp.ReplaceAllString(strings.TrimRight(s, "\r"), ""), "\t", "    ")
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

// first is the line to open a log at: the first error, or the end of a
// log with none (where a failure usually is).
func (l log) first() int {
	if len(l.errors) > 0 {
		return l.errors[0]
	}
	return len(l.lines)
}

// ---- in the model ----

// logJob is the job whose log the cursor is on, if it's finished: GitHub
// serves a log only once its job is done.
func (m *Model) logJob() (gh.Job, bool) {
	r, ok := m.cur()
	if !ok || r.kind != rowJob {
		return gh.Job{}, false
	}
	j := m.job(r)
	return j, j.Outcome.Done() && j.Outcome != gh.OutcomeSkipped
}

func (m *Model) canOpenLog() bool { _, ok := m.logJob(); return ok }
func (m *Model) reading() bool    { return m.open != 0 }

// openLog shows the selected job's log, at its first error, loading it
// the first time.
func (m *Model) openLog() tea.Cmd {
	j, _ := m.logJob()
	m.open = j.ID
	m.log = ui.NewPager()
	if l, ok := m.logs[j.ID]; ok && l.err == nil {
		m.showLog(l)
		return nil
	}
	delete(m.logs, j.ID)
	repo := m.s.PR.Repo
	return func() tea.Msg {
		text, err := m.s.GH.JobLog(repo, j.ID)
		return LogMsg{Job: j.ID, Text: text, Err: err}
	}
}

func (m *Model) showLog(l log) {
	m.log.SetLines(l.lines)
	m.log.SetMarks(l.errors, ui.Red)
	m.log.Resize(m.logH())
	m.log.Reveal(l.first())
}

func (m *Model) closeLog() tea.Cmd { m.open = 0; return nil }

// loaded takes a log that came back.
func (m *Model) gotLog(msg LogMsg) {
	l := log{err: msg.Err}
	if msg.Err == nil {
		l = parseLog(msg.Text, max(20, m.w-m.leftW()-5))
	}
	m.logs[msg.Job] = l
	if m.open == msg.Job && msg.Err == nil {
		m.showLog(l)
	}
}

// nextError jumps to the log's next error (d = 1) or the one before.
func (m *Model) nextError(d int) {
	l := m.logs[m.open]
	if len(l.errors) == 0 {
		return
	}
	at := m.log.Offset() + m.log.Half()*2/3 // about where Reveal puts a line
	i, found := slices.BinarySearch(l.errors, at)
	switch {
	case d > 0 && found:
		i++
	case d < 0:
		i--
	}
	i = (i%len(l.errors) + len(l.errors)) % len(l.errors)
	m.log.Reveal(l.errors[i])
}

func (m *Model) hasErrors() bool { return len(m.logs[m.open].errors) > 0 }

// logH is the log's height under its heading.
func (m *Model) logH() int { return max(1, m.h-summaryH-2) }

// logView is the right pane while reading a log.
func (m *Model) logView(w int) string {
	var j gh.Job
	for _, wf := range m.s.Checks.Workflows {
		for _, jj := range wf.Jobs {
			if jj.ID == m.open {
				j = jj
			}
		}
	}
	l, ok := m.logs[m.open]
	head := ui.L(ui.OutcomeSeg(j.Outcome), ui.S(" "+j.Name, ui.Title), ui.S(" · log", ui.Dim))
	right := m.log.Status()
	if ok && len(l.errors) > 0 {
		right = append(ui.L(ui.S(ui.Plural(len(l.errors), "error")+"  ", ui.FgS(ui.Red))), right...)
	}
	out := ui.Spread(head, right, w, nil) + "\n" + ui.Rule(w) + "\n"
	switch {
	case !ok:
		return out + ui.Busy("loading the log").Render(w, nil)
	case l.err != nil:
		return out + ui.Failed(l.err, w)
	}
	m.log.Resize(m.logH())
	return out + m.log.View(w)
}

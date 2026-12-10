// Package checks is a pull request's Checks tab: what ran on its head
// commit, workflow by workflow. It opens on the first failure, with the
// step that broke beside it.
package checks

import (
	"fmt"
	"image/color"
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
	rowJob
	rowOthers   // the heading over checks from other apps
	rowExternal // one of those
)

// row is a line of the list: wf and job index into the checks, ext into
// External.
type row struct {
	kind         kind
	wf, job, ext int
}

type Model struct {
	s       *session.Session
	list    ui.List
	folds   ui.Folds
	rows    []row
	version int
	landed  bool          // the cursor has been put on the first failure
	open    int64         // the job whose log is shown; 0 = none
	log     ui.Pager      // that log
	logs    map[int64]log // logs loaded, by job
	w, h    int
}

func New(s *session.Session) *Model {
	return &Model{s: s, folds: ui.Folds{}, version: -1, logs: map[int64]log{}}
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

var keys = append(ui.ListKeys(func(m *Model) *ui.List { return &m.list }, "checks"), ui.Keymap[*Model]{
	{Key: ui.K.Nav.Open, Help: "log", Icon: "📜", When: (*Model).canOpenLog, Do: (*Model).openLog, Shot: "pr-checks-log",
		Featured: "Read why CI failed: the job's log opens at the first error.",
		Doc:      "Opens the job's log beside the list, scrolled to the first error, with every error marked in red. `]` and `[` jump between errors and `/` searches; `h` or `esc` goes back to the list."},
	{Key: ui.K.Nav.NextGroup, Label: "]/[", Help: "next failure", Icon: "🎯", Doc: "Jumps to the next job that failed; `[` goes back to the one before.", When: (*Model).hasFailure,
		Do: func(m *Model) tea.Cmd { m.seekFailure(1); return nil }},
	{Key: ui.K.Nav.PrevGroup, Hidden: true, When: (*Model).hasFailure, Do: func(m *Model) tea.Cmd { m.seekFailure(-1); return nil }},
	{Key: ui.K.List.Fold, Help: "fold", Icon: "📁", Doc: "Folds a workflow to one line, or unfolds it.", When: (*Model).onWorkflow, Do: (*Model).toggleFold},
	{Key: ui.K.List.FoldAll, Help: "fold all", Icon: "🗜️", Doc: "Folds every workflow to one line, or unfolds them all.", When: (*Model).loaded, Do: (*Model).foldAll},
	{Key: ui.K.Checks.Rerun, Help: "re-run failed", Icon: "🔁", Doc: "Re-runs the failed jobs of the selected workflow, after you confirm. The tab follows them as they run.",
		When: (*Model).canRerun, Do: (*Model).rerun, Featured: "See why CI failed without leaving the terminal, and re-run it."},
	{Key: ui.K.List.Browser, Help: "open", Icon: "🌐", Doc: "Opens the selected job, workflow run or check on GitHub (or wherever the check links).", When: (*Model).hasURL,
		Do: func(m *Model) tea.Cmd { return ui.Browse(m.url()) }},
}...)

// logKeys are the keys while a log is open.
var logKeys = append(ui.PagerKeys(func(m *Model) *ui.Pager { return &m.log }), ui.Keymap[*Model]{
	{Key: ui.K.Nav.NextGroup, Label: "]/[", Help: "next error", Icon: "🎯", Doc: "Jumps to the next error in the log; `[` goes back to the one before.", When: (*Model).hasErrors,
		Do: func(m *Model) tea.Cmd { m.nextError(1); return nil }},
	{Key: ui.K.Nav.PrevGroup, Hidden: true, When: (*Model).hasErrors, Do: func(m *Model) tea.Cmd { m.nextError(-1); return nil }},
	{Key: ui.K.Checks.CloseLog, Label: "h/esc", Help: "back", Icon: "🔙", Doc: "Closes the log and goes back to the list of jobs.", Do: (*Model).closeLog},
	{Key: ui.K.Checks.Rerun, Help: "re-run failed", Icon: "🔁", Doc: "Re-runs the failed jobs of this job's workflow, after you confirm.", When: (*Model).canRerun, Do: (*Model).rerun},
	{Key: ui.K.List.Browser, Help: "open", Icon: "🌐", Doc: "Opens the job on GitHub.", When: (*Model).hasURL, Do: func(m *Model) tea.Cmd { return ui.Browse(m.url()) }},
}...)

func (m *Model) keys() ui.Keymap[*Model] {
	if m.reading() {
		return logKeys
	}
	return keys
}

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h }

func (m *Model) Help() []ui.HelpSection {
	if m.reading() {
		return []ui.HelpSection{logKeys.Section(m, "Checks · log")}
	}
	return []ui.HelpSection{keys.Section(m, "Checks")}
}

// Shots: the list's keys, then the log's, reached by opening the first
// failure's log.
func (m *Model) Shots() []ui.Shot {
	log := ui.Named(logKeys.Shots(m), "log")
	for i := range log {
		log[i].Before = append(ui.K.Nav.Open.Press(), log[i].Before...)
		log[i].Ready = nil
	}
	return append(keys.Shots(m), log...)
}

// Typing is whether the log's search has the keys.
func (m *Model) Typing() bool { return m.reading() && m.log.Typing() }

func (m *Model) Update(msg tea.Msg) (tea.Cmd, bool) {
	m.ensure()
	switch msg := msg.(type) {
	case LogMsg:
		m.gotLog(msg)
		return nil, true
	case tea.KeyPressMsg:
		if m.Typing() {
			return m.log.Update(msg), true
		}
		return m.keys().Handle(m, msg)
	case ui.ClickMsg:
		if msg.Kind == "checks" {
			i := m.list.Click(msg.Y)
			if msg.Double && m.rows[i].kind == rowWorkflow {
				return m.toggleFold(), true
			}
			return nil, true
		}
	case ui.WheelMsg:
		if m.reading() {
			m.log.ScrollBy(msg.Delta)
		} else {
			m.list.Wheel(msg.Delta)
		}
		return nil, true
	}
	return nil, false
}

// ---- state ----

func (m *Model) loaded() bool { return m.s.Checks != nil }

func (m *Model) cur() (row, bool) {
	if m.list.Cursor < len(m.rows) {
		return m.rows[m.list.Cursor], true
	}
	return row{}, false
}

func (m *Model) workflow(r row) gh.Workflow { return m.s.Checks.Workflows[r.wf] }

func (m *Model) job(r row) gh.Job { return m.s.Checks.Workflows[r.wf].Jobs[r.job] }

// key names a row so the cursor survives a reload.
func (m *Model) key(r row) string {
	switch r.kind {
	case rowWorkflow:
		return "w:" + m.workflow(r).Name
	case rowJob:
		return fmt.Sprintf("j:%s/%s", m.workflow(r).Name, m.job(r).Name)
	case rowOthers:
		return "others"
	}
	return "e:" + m.s.Checks.External[r.ext].Name
}

// ensure lays the rows out again when the checks change, keeping the
// cursor on the same one; the first time, it lands on the first failure.
func (m *Model) ensure() {
	if m.version == m.s.Version || m.s.Checks == nil {
		return
	}
	m.version = m.s.Version
	keep := ""
	if r, ok := m.cur(); ok && m.landed {
		keep = m.key(r)
	}
	c := m.s.Checks
	m.rows = m.rows[:0]
	for wi, w := range c.Workflows {
		m.rows = append(m.rows, row{kind: rowWorkflow, wf: wi})
		if !m.folds[w.Name] {
			for ji := range w.Jobs {
				m.rows = append(m.rows, row{kind: rowJob, wf: wi, job: ji})
			}
		}
	}
	if len(c.External) > 0 {
		m.rows = append(m.rows, row{kind: rowOthers})
		if !m.folds["others"] {
			for ei := range c.External {
				m.rows = append(m.rows, row{kind: rowExternal, ext: ei})
			}
		}
	}
	m.list.Layout(len(m.rows), nil)
	switch {
	case keep != "":
		m.list.Land(func(i int) bool { return m.key(m.rows[i]) == keep })
	case !m.landed:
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
		return m.workflow(r).Outcome
	case rowJob:
		return m.job(r).Outcome
	case rowExternal:
		return m.s.Checks.External[r.ext].Outcome
	}
	return gh.OutcomeSkipped
}

// failed and running are whether row i is a job or check that did.
func (m *Model) failed(i int) bool {
	r := m.rows[i]
	return r.kind != rowWorkflow && r.kind != rowOthers && m.outcome(r) == gh.OutcomeFailure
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
	if !m.list.Seek(d, m.failed) {
		m.list.Land(m.failed) // wrap around to the first
		if d < 0 {
			for i := len(m.rows) - 1; i >= 0; i-- {
				if m.failed(i) {
					m.list.Set(i)
					break
				}
			}
		}
	}
}

func (m *Model) onWorkflow() bool {
	r, ok := m.cur()
	return ok && (r.kind == rowWorkflow || r.kind == rowJob || r.kind == rowOthers || r.kind == rowExternal)
}

// group is the fold key of the workflow (or the others) row r is in.
func (m *Model) group(r row) string {
	if r.kind == rowOthers || r.kind == rowExternal {
		return "others"
	}
	return m.workflow(r).Name
}

func (m *Model) toggleFold() tea.Cmd {
	r, ok := m.cur()
	if !ok {
		return nil
	}
	g := m.group(r)
	m.folds.Toggle(g)
	m.version = -1
	m.landed = false // land on the heading, below
	m.ensure()
	m.list.Land(func(i int) bool {
		k := m.rows[i].kind
		return (k == rowWorkflow || k == rowOthers) && m.group(m.rows[i]) == g
	})
	m.landed = true
	return nil
}

func (m *Model) foldAll() tea.Cmd {
	var keys []string
	for _, w := range m.s.Checks.Workflows {
		keys = append(keys, w.Name)
	}
	if len(m.s.Checks.External) > 0 {
		keys = append(keys, "others")
	}
	r, _ := m.cur()
	g := m.group(r)
	m.folds.All(keys)
	m.version, m.landed = -1, false
	m.ensure()
	m.list.Land(func(i int) bool { return m.group(m.rows[i]) == g })
	m.landed = true
	return nil
}

// rerunnable is the workflow the cursor is in, if it failed and finished.
func (m *Model) rerunnable() (gh.Workflow, bool) {
	r, ok := m.cur()
	if !ok || (r.kind != rowWorkflow && r.kind != rowJob) {
		return gh.Workflow{}, false
	}
	w := m.workflow(r)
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
	body := fmt.Sprintf("Re-runs %s in %s: %s.", ui.Plural(len(failed), "failed job"), w.Name, strings.Join(failed, ", "))
	return ui.Confirm("Re-run failed jobs?", body, m.s.Rerun(w))
}

func (m *Model) url() string {
	r, ok := m.cur()
	if !ok {
		return ""
	}
	switch r.kind {
	case rowWorkflow:
		return m.workflow(r).URL
	case rowJob:
		return m.job(r).URL
	case rowExternal:
		return m.s.Checks.External[r.ext].URL
	}
	return ""
}

func (m *Model) hasURL() bool { return m.url() != "" }

// ---- view ----

// summaryH is the bar and legend across the top, and a gap.
const summaryH = 3

func (m *Model) leftW() int { return min(46, max(28, m.w*2/5)) }

func (m *Model) View() *lipgloss.Layer {
	m.ensure()
	root := ui.Canvas(m.h)
	switch {
	case m.s.Checks == nil && m.s.ChecksErr != nil:
		return root.AddLayers(lipgloss.NewLayer(ui.Failed(m.s.ChecksErr, m.w)).Y(1))
	case m.s.Checks == nil:
		lw := m.leftW()
		bar := ui.SkelBar(m.w-4, 0)
		l, div, r := ui.Split(ui.FitLines(ui.SkelTree(lw-1, min(m.h-summaryH, 10), 1), lw, m.h-summaryH), lw,
			ui.FitLines(ui.SkelLines(min(m.w-lw-4, 60), 6, 1), m.w-lw-2, m.h-summaryH), m.h-summaryH)
		return root.AddLayers(lipgloss.NewLayer(bar).X(2), l.Y(summaryH), div.Y(summaryH), r.X(m.leftW()+2).Y(summaryH))
	case len(m.rows) == 0:
		return root.AddLayers(lipgloss.NewLayer(ui.Empty("nothing ran on this commit", m.w)).Y(1))
	}
	root.AddLayers(lipgloss.NewLayer(m.summary(m.w - 4)).X(2))
	lw, bodyH := m.leftW(), m.h-summaryH
	m.list.Resize(bodyH)
	left := m.list.View(lw, func(i int, sel bool) []string { return []string{m.renderRow(i, sel, lw)} })
	right := ui.FitLines(m.detail(m.w-lw-3), m.w-lw-3, bodyH)
	if m.reading() {
		right = ui.FitLines(strings.Split(m.logView(m.w-lw-3), "\n"), m.w-lw-3, bodyH)
	}
	l, div, r := ui.Split(left, lw, right, bodyH)
	return root.AddLayers(l.Y(summaryH).ID(ui.Zone("checks", 0)), div.Y(summaryH), r.X(lw+2).Y(summaryH))
}

// summary is the bar of every job and check by outcome, its legend and
// how long the run took.
func (m *Model) summary(w int) string {
	n := map[gh.Outcome]int{}
	var took time.Duration
	for _, wf := range m.s.Checks.Workflows {
		for _, j := range wf.Jobs {
			n[j.Outcome]++
		}
		took = max(took, wf.Took())
	}
	for _, e := range m.s.Checks.External {
		n[e.Outcome]++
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
	right := ui.L(ui.S(ui.Duration(took), ui.Dim))
	bar := ui.Progress(parts, max(10, w-right.Width()-2))
	return ui.Spread(bar, right, w, nil) + "\n" + ui.Legend(shown).Render(w, nil)
}

func (m *Model) renderRow(i int, sel bool, w int) string {
	r := m.rows[i]
	bg, bar := ui.Selected(sel)
	l := ui.L(bar)
	var right ui.Line
	switch r.kind {
	case rowWorkflow:
		wf := m.workflow(r)
		l = append(l, ui.Fold(m.folds[wf.Name]), ui.OutcomeSeg(wf.Outcome), ui.S(" "+wf.Name, ui.Title))
		right = ui.L(ui.S(ui.Duration(wf.Took()), ui.Dim))
		if m.folds[wf.Name] {
			right = ui.L(ui.S(ui.Plural(len(wf.Jobs), "job"), ui.Dim))
		}
	case rowJob:
		j := m.job(r)
		l = append(l, ui.Gap(4), ui.OutcomeSeg(j.Outcome), ui.S(" "+j.Name, nameStyle(j.Outcome)))
		right = ui.L(ui.S(ui.Duration(j.Took()), ui.Dim))
	case rowOthers:
		l = append(l, ui.Fold(m.folds["others"]), ui.S("other checks", ui.Title))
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

// detail is the right pane: the selected job's steps, a workflow's jobs,
// or what another app said about its check.
func (m *Model) detail(w int) []string {
	r, ok := m.cur()
	if !ok {
		return nil
	}
	head := func(o gh.Outcome, name string, took time.Duration) []string {
		b := ui.Lookup(ui.OutcomeBadges, o)
		return []string{
			ui.Spread(ui.L(ui.OutcomeSeg(o), ui.S(" "+name, ui.Title)), ui.L(ui.S(ui.Duration(took), ui.Dim)), w, nil),
			ui.L(ui.S(b.Label, ui.FgS(b.Color))).Render(w, nil), "",
		}
	}
	item := func(mark color.Color, o gh.Outcome, name string, took time.Duration) string {
		bar := ui.Gap(1)
		if mark != nil {
			bar = ui.Mark(mark)
		}
		return ui.Spread(ui.L(bar, ui.Gap(1), ui.OutcomeSeg(o), ui.S(" "+name, nameStyle(o))), ui.L(ui.S(ui.Duration(took), ui.Dim)), w, nil)
	}
	switch r.kind {
	case rowJob:
		j := m.job(r)
		out := head(j.Outcome, j.Name, j.Took())
		fail := j.FailedStep()
		for i, s := range j.Steps {
			var mark color.Color
			if i == fail {
				mark = ui.Red
			}
			out = append(out, item(mark, s.Outcome, s.Name, s.Took()))
		}
		if fail >= 0 {
			out = append(out, "", ui.L(ui.S("  failed at ", ui.Dim), ui.S(j.Steps[fail].Name, ui.FgS(ui.Red))).Render(w, nil))
		}
		return out
	case rowWorkflow:
		wf := m.workflow(r)
		out := head(wf.Outcome, wf.Name, wf.Took())
		for _, j := range wf.Jobs {
			out = append(out, item(nil, j.Outcome, j.Name, j.Took()))
		}
		return out
	case rowExternal:
		e := m.s.Checks.External[r.ext]
		out := head(e.Outcome, e.Name, 0)
		if e.Description != "" {
			out = append(out, ui.L(ui.S(e.Description, ui.Soft)).Render(w, nil), "")
		}
		if e.URL != "" {
			out = append(out, ui.L(ui.S(ui.K.List.Browser.Label(), ui.FgS(ui.Blue).Bold(true)), ui.S(" opens "+e.URL, ui.Dim)).Render(w, nil))
		}
		return out
	}
	return []string{ui.Empty("checks from apps other than GitHub Actions", w)}
}

// Claims is the keys this tab always takes, so the page around it can
// check none of its own are hidden.
func Claims() [][]ui.Key { return [][]ui.Key{keys.Claims(), logKeys.Claims()} }

package app

import (
	"os"
	"runtime"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tristanmatthias/gh-review/internal/feedback"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/update"
	"github.com/tristanmatthias/gh-review/internal/updates"
)

// The feedback box: ! from anywhere. It's about where you were when you
// opened it, and an error on screen is a bug to report.

// keysKept is how many of the last keys pressed a bug report has.
const keysKept = 10

// crashedMsg is yes to telling us about last time's crash.
type crashedMsg struct{ feedback.Crash }

// feedback opens the box: to report the error on screen, if there's one.
func (m *Model) feedback() tea.Cmd {
	if err := ui.ErrorOnScreen(); err != "" {
		return m.report(err)
	}
	return m.box.Show(m.snapshot())
}

// report opens the box on a bug, with this error in it.
func (m *Model) report(err string) tea.Cmd {
	s := m.snapshot()
	s.Error = err
	return m.box.Report(s)
}

// feedbackClick gives the box a click on it, where on it it was.
func (m *Model) feedbackClick(msg tea.MouseClickMsg) tea.Cmd {
	if m.comp == nil {
		return nil
	}
	hit := m.comp.Hit(msg.X, msg.Y)
	if hit.ID() != "feedback" {
		return nil
	}
	return m.box.Click(msg.X-hit.Bounds().Min.X, msg.Y-hit.Bounds().Min.Y)
}

// offerCrash asks, at launch, to tell us about the last crash, if there was
// one it hasn't asked about.
func offerCrash() tea.Cmd {
	c, ok := feedback.LastCrash()
	if !ok {
		return nil
	}
	return ui.Confirm("gh-review stopped working last time",
		"Sorry about that. Would you tell us what happened? You'll see everything that would be sent, and can take things out, before it goes.",
		ui.Emit(crashedMsg{c}))
}

// pressed remembers a key pressed, by its name, for a bug report. What's
// typed is never kept: it could be anything.
func (m *Model) pressed(k tea.KeyPressMsg) {
	if ui.K.App.Feedback.Matches(k) {
		return
	}
	m.keys = append(m.keys, k.String())
	m.keys = m.keys[max(0, len(m.keys)-keysKept):]
}

// System is what it's running on: the OS, the processor and the terminal.
// Screenshots have their own.
var System = func() (os, arch, term string) { return runtime.GOOS, runtime.GOARCH, terminal() }

// snapshot is where you are, for feedback.
func (m *Model) snapshot() feedback.Snapshot {
	goos, arch, term := System()
	s := feedback.Snapshot{
		Version: update.Version(), Newer: m.update.shown, OS: goos, Arch: arch,
		Terminal: term, Width: m.w, Height: m.h, Colors: m.profile,
		Route: ui.Route(m.top()), Background: updates.Background(),
		Screen: plain(m.frame), Error: ui.LastError(), Keys: slices.Clone(m.keys), Private: m.private(),
	}
	if p, ok := m.top().(ui.OnPR); ok {
		if pr, ok := p.PR(); ok {
			s.PR = &feedback.PR{Repo: pr.Repo, Number: pr.Number, Title: pr.Title, URL: pr.URL}
		}
	}
	return s
}

// terminal is what you're running it in.
func terminal() string {
	if t := os.Getenv("TERM_PROGRAM"); t != "" {
		return strings.TrimSpace(t + " " + os.Getenv("TERM_PROGRAM_VERSION"))
	}
	return os.Getenv("TERM")
}

// plain is a frame as text, without its colours or the spaces at the ends
// of its lines.
func plain(frame string) string {
	lines := strings.Split(ansi.Strip(frame), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// everyday is branch names everyone has: they say nothing about you.
var everyday = []string{"main", "master", "develop", "trunk", "staging", "production"}

// private is the names of everything of yours: the repositories, pull
// requests and branches you have a part in. What goes with feedback by
// itself has them taken out.
func (m *Model) private() []string {
	var out []string
	add := func(s ...string) {
		for _, x := range s {
			if x != "" && !slices.Contains(everyday, x) && !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
	}
	for _, p := range m.store.PRs.Data {
		add(p.Repo, p.Title, p.HeadRef)
	}
	if p, ok := m.top().(ui.OnPR); ok {
		if pr, ok := p.PR(); ok {
			add(pr.Repo, pr.Title, pr.HeadRef)
		}
	}
	return out
}

// Private is the names of everything of yours, as they were last, for
// taking out of a crash report: it's safe from anywhere.
func (m *Model) Private() []string {
	if p := m.secrets.Load(); p != nil {
		return *p
	}
	return nil
}

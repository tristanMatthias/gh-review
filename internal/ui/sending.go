package ui

import (
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Sending is something on its way to GitHub from a box, for as long as that
// takes: water running through the pipes while it goes, then a moment of it
// going through, or the whole of the error if it didn't. The composer merges
// with one; anything sent from a box can.
//
//	cmd := s.Start("merging…", func() (string, tea.Cmd, error) { … })
//	if cmd, mine := s.Took(msg); mine { … }
//	lines := s.Lines(w, h, keys)
type Sending struct {
	stage stage
	run   int       // counts them, to tell a late answer from this one's
	says  string    // while running, and once it's done
	err   string    // all of it
	since time.Time // it was done
	view  Pager     // of the error
}

// stage is how far it's got.
type stage int

const (
	writing stage = iota // nothing's being sent
	running
	failed
	finished
)

// sentMsg is how it went.
type sentMsg struct {
	run  int
	done string
	then tea.Cmd
	err  error
}

// Start sends: work runs in the background and says what it did, what to do
// next, or why it couldn't.
func (s *Sending) Start(busy string, work func() (done string, then tea.Cmd, err error)) tea.Cmd {
	s.run++
	s.stage, s.says, s.err = running, busy, ""
	run := s.run
	return func() tea.Msg {
		done, then, err := work()
		return sentMsg{run, done, then, err}
	}
}

// Took takes the answer, if msg is one. What it said is toasted and its
// next step run. An answer to what was forgotten is only toasted.
func (s *Sending) Took(msg tea.Msg) (cmd tea.Cmd, mine bool) {
	m, ok := msg.(sentMsg)
	switch {
	case !ok:
		return nil, false
	case m.run != s.run:
		if m.err != nil {
			return Fail(m.err), true
		}
		return tea.Batch(Toast(m.done), m.then), true
	case m.err != nil:
		s.stage, s.err, s.view = failed, m.err.Error(), NewPager()
		return nil, true
	}
	s.stage, s.says, s.since = finished, m.done, Now()
	return tea.Batch(Toast(m.done), m.then), true
}

// Forget lets what's running go on by itself: its answer is only toasted.
func (s *Sending) Forget() { s.run++; s.Reset() }

// Reset goes back to before it was sent, to change it and try again.
func (s *Sending) Reset() { s.stage, s.err = writing, "" }

// Idle is whether nothing's been sent; Busy whether it's on its way; Failed
// whether it didn't work, and Sent whether it did.
func (s *Sending) Idle() bool   { return s.stage == writing }
func (s *Sending) Busy() bool   { return s.stage == running }
func (s *Sending) Failed() bool { return s.stage == failed }
func (s *Sending) Sent() bool   { return s.stage == finished }

// Run is the number of what's being sent, to tell its timers from the next's.
func (s *Sending) Run() int { return s.run }

// Error is all of why it didn't work.
func (s *Sending) Error() string { return s.err }

// Done is what it said it did.
func (s *Sending) Done() string { return s.says }

// Since is how long ago it was done.
func (s *Sending) Since() time.Duration { return Now().Sub(s.since) }

// Edge is the colour of the box around it: blue while it goes, then green
// or red.
func (s *Sending) Edge() color.Color {
	return map[stage]color.Color{writing: Blue, running: Blue, failed: Red, finished: Green}[s.stage]
}

// Key copies or scrolls the error.
func (s *Sending) Key(k tea.KeyPressMsg) tea.Cmd {
	if s.stage != failed {
		return nil
	}
	if K.App.CopyLink.Matches(k) {
		return copyText(s.err, "📋 copied the error")
	}
	PagerKeys(func(s *Sending) *Pager { return &s.view }).Handle(s, k)
	return nil
}

// Lines is it, w wide, with keys under it: while it failed, y copies the
// error, and j and k scroll it if it's long. room is how many lines the error
// may take before it scrolls; leaving after is how far through going away
// the water is, once it's done, from 0 to 1.
func (s *Sending) Lines(w, room int, leaving float64, keys []HelpItem) []string {
	var parts []string
	put := func(ls ...Line) {
		for _, l := range ls {
			parts = append(parts, l.Render(w, nil))
		}
	}
	// water is the animation with room around it, and what's happening in
	// its top right corner, which the pipes leave empty.
	water := func(pipes []Line, says Line) {
		n := min(says.Width(), w*4/5)
		parts = append(parts, "", pipes[0][:w-n].Render(w-n, nil)+says.Render(n, nil))
		put(pipes[1:]...)
		put(Line{})
	}
	switch s.stage {
	case running:
		water(Merging(w, false, 0), Busy(s.says))
	case finished:
		water(Merging(w, true, leaving), L(S("✓ "+s.says, FgS(Green).Bold(true))))
	case failed:
		ShowsError(s.err)
		var lines []string
		for _, p := range strings.Split(strings.TrimSpace(s.err), "\n") {
			for _, l := range wrap(L(S(p, Plain)), w-4) { // the pager's gutter and scrollbar
				lines = append(lines, l.Render(w-4, nil))
			}
		}
		put(L(S("✗ That didn't work", FgS(Red).Bold(true))), Line{})
		s.view.SetLines(lines)
		s.view.Resize(min(len(lines), max(4, room)))
		parts = append(parts, strings.Split(s.view.View(w), "\n")...)
		if s.view.Percent() < 100 || s.view.Offset() > 0 {
			keys = append(keys, HelpItem{Key: "j/k", Desc: "scroll"})
		}
	}
	return append(parts, "", HelpLine(keys, w).Render(w, nil))
}

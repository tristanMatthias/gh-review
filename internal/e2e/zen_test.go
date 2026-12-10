package e2e

import (
	"strings"
	"testing"
	"time"
)

// line reads down the file until it's all read.
func read(t *testing.T, s *Session, every time.Duration) {
	t.Helper()
	for range 400 {
		if v := s.View(); strings.Contains(v, "all read") {
			return
		}
		s.World.Now = s.World.Now.Add(every)
		s.Press("j")
	}
	t.Fatalf("never finished the file:\n%s", s.View())
}

// Zen mode hides everything but the file; reading all of every file and
// marking each viewed ends in the card, and what was read shows on the
// pull request too.
func TestZen(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "enter")
	s.Lacks("lines reviewed")
	s.Press("Z") // from any tab
	s.Contains("1 of 3 files", "plans.yaml")
	s.Lacks("gh-review", "Conversation", "@@", "? help")
	if n := strings.Count(s.View(), "\n") + 1; n != Height {
		t.Errorf("%d lines, want the whole screen", n)
	}
	for i := range 3 {
		read(t, s, time.Second)
		if i == 0 {
			s.Press("esc")
			s.Contains("lines reviewed", "Conversation")
			s.Press("Z")
			s.Contains("all read") // remembered
		}
		s.Press("m")
	}
	s.Contains("That's all of it", "★ every file viewed", "★ every changed line read", "★ never skimmed", "S submit review")
	s.Press("S")
	s.Contains("Submit review")
	s.Press("esc", "esc")
	s.Contains("Conversation", "3/3 viewed")
}

// The file list is a drawer in zen mode: shut until asked for, and then
// it does all it does beside the diff.
func TestZenFiles(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "enter", "Z")
	s.Lacks("limiter.go")
	s.Press("t")
	s.Contains("limiter.go", "routes.go", "0/3 viewed")
	s.Press("/")
	s.Type("rout")
	s.Contains("files: rout", "3 of 3 files") // the match shows behind
	s.Lacks("limiter.go")
	s.Press("enter", "esc")
	s.Contains("limiter.go")
	s.Press("m", "H")
	s.Contains("1/3 viewed")
	s.Press("esc")
	s.Lacks("1/3 viewed")
	s.Contains("of 3 files")
	s.Press("h", "enter") // in and out, as beside the diff
	s.Lacks("1/3 viewed", "gh-review")
}

// Going fast loses the flow; jumping past lines doesn't read them.
func TestZenSkim(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "enter", "Z", "n") // a longer file
	read(t, s, 0)
	s.Contains("skimming", "Flow  ●", " points")
}

// What's been read survives a restart.
func TestReadingPersists(t *testing.T) {
	dir := t.TempDir()
	s := Start(t, dir)
	s.Press("P", "enter", "2")
	s.Lacks("lines reviewed")
	for range 8 {
		s.Press("j")
	}
	s.Contains("lines reviewed")
	s.Press("esc")
	s = Start(t, dir)
	s.Press("P", "enter")
	s.Contains("lines reviewed")
}

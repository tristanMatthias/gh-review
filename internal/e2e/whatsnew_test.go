package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/whatsnew"
)

func clips(id string, _ int) (ui.Clip, error) {
	return ui.Clip{Frames: []ui.ClipFrame{{Lines: []string{"a clip of " + id}, For: 1}}}, nil
}

// Being on the page is enough, on any of its tabs.
func TestWhatsNew(t *testing.T) {
	s := Start(t, t.TempDir())
	s.App.WhatsNew(whatsnew.Rehearse(clips))
	s.Press("P")
	s.Lacks("✦ New")
	s.Press("enter")
	s.Contains("✦ New features ✦", "1 of 3", "a clip of reviewers")
	s.Press("right")
	s.Contains("2 of 3")
	s.Press("left", "left")
	s.Contains("1 of 3")
	s.Press("right", "right", "right") // the arrows stop at the last
	s.Contains("3 of 3")
	s.Press("enter")
	s.Lacks("✦ New")
	s.Press("2", "1", "esc", "enter") // and that's that
	s.Lacks("✦ New")
}

func TestWhatsNewIsShownOnce(t *testing.T) {
	dir := t.TempDir()
	visit := func() *Session {
		s := Start(t, dir)
		s.App.WhatsNew(whatsnew.New(func(string, int) (ui.Clip, error) { return ui.Clip{}, errors.New("no clip") }))
		s.Press("P", "enter")
		return s
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{}"), 0o644); err != nil { // been here a while
		t.Fatal(err)
	}
	s := visit()
	s.Contains("1 of 3", "See who has reviewed") // without its clip
	s.Press("esc")
	s.Press("j")
	s.Lacks("✦ New")
	visit().Lacks("✦ New") // nor the rest, so soon
}

// Someone new to it all hears of one thing at a time.
func TestWhatsNewToANewcomer(t *testing.T) {
	s := Start(t, t.TempDir())
	s.App.WhatsNew(whatsnew.New(clips))
	s.Press("P", "enter")
	s.Contains("✦ New feature ✦", "See who has reviewed")
	s.Lacks("1 of")
}

package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/update"
	"github.com/tristanmatthias/gh-review/internal/whatsnew"
)

func clips(id string, _ int) (ui.Clip, error) {
	return ui.Clip{Frames: []ui.ClipFrame{{Lines: []string{"a clip of " + id}, For: 1}}}, nil
}

func offline() ([]update.Release, error) { return nil, errors.New("offline") }

// asOf has the app be the given release, with nothing announced since, so
// what these tests expect doesn't change each time a feature is added.
func asOf(t *testing.T, tag string) {
	t.Helper()
	all, version := whatsnew.Features, DemoVersion
	i := slices.IndexFunc(all, func(f whatsnew.Feature) bool { return f.In == tag })
	if i < 0 {
		t.Fatalf("no feature in %s", tag)
	}
	whatsnew.Features, DemoVersion = all[i:], tag
	t.Cleanup(func() { whatsnew.Features, DemoVersion = all, version })
}

// Being on the page is enough, on any of its tabs, and what's been shown
// after an update is shown again where it is.
func TestWhatsNew(t *testing.T) {
	asOf(t, "v0.13.2")
	s := Start(t, t.TempDir())
	s.App.WhatsNew(whatsnew.Rehearse(clips, whatsnew.DemoReleases))
	s.Press("j") // anything: the update comes first
	s.Contains("✦ New features in "+DemoVersion+" ✦", "1 of 5", "a clip of reviewers")
	s.Press("right", "right", "right", "right")
	s.Contains("5 of 5", "Everything else", "branch name with B")
	s.Lacks("See who has reviewed") // it had a page
	s.Press("enter", "j")
	s.Lacks("✦ New") // no more, until you go somewhere else
	s.Press("P")
	s.Lacks("✦ New")
	s.Press("U")
	s.Contains("a clip of backdrops", "✦ New feature in "+DemoVersion+" ✦")
	s.Press("enter", "P")
	s.Lacks("✦ New")
	s.Press("enter")
	s.Contains("1 of 3", "a clip of reviewers")
	s.Press("left")
	s.Contains("1 of 3")
	s.Press("right", "right", "right") // the arrows stop at the last
	s.Contains("3 of 3")
	s.Press("enter")
	s.Lacks("✦ New")
	s.Press("2", "1", "esc", "enter") // and that's that
	s.Lacks("✦ New")
}

// After an update everything in it is shown, once, even offline; and then
// each thing once where it is.
func TestWhatsNewIsShownOnce(t *testing.T) {
	asOf(t, "v0.13.2")
	dir := t.TempDir()
	visit := func(keys ...string) *Session {
		s := Start(t, dir)
		s.App.WhatsNew(whatsnew.New(func(string, int) (ui.Clip, error) { return ui.Clip{}, errors.New("no clip") }, offline))
		s.Press(keys...)
		return s
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{}"), 0o644); err != nil { // been here a while
		t.Fatal(err)
	}
	s := visit("j")
	s.Contains("in "+DemoVersion, "1 of 4", "See who has reviewed") // without its clip
	s.Press("esc")
	s.Press("P", "enter")
	s.Contains("1 of 3") // and not what they've had for ages
	s.Press("esc")
	visit("j").Lacks("✦ New")
	visit("P", "enter").Lacks("✦ New") // nor the rest, so soon
}

// Someone new to it all hears of one thing at a time, and nothing of an
// update they didn't make.
func TestWhatsNewToANewcomer(t *testing.T) {
	s := Start(t, t.TempDir())
	s.App.WhatsNew(whatsnew.New(clips, whatsnew.DemoReleases))
	s.Press("j") // the oldest there is, where it is
	s.Contains("✦ New feature in v0.8.0", "Start with what needs you")
	s.Lacks("1 of")
	s.Press("esc", "P", "enter") // and no more today
	s.Lacks("✦ New")
}

func TestReleases(t *testing.T) {
	asOf(t, "v0.13.2")
	s := Start(t, t.TempDir())
	s.Contains("✦ " + DemoVersion)
	s.Press("v")
	s.Contains("✦ Releases", "VERSION", "RELEASED", "v0.12.0", "v0.6.1", "v0.1.0", "you're on "+DemoVersion)
	s.Press("enter")
	s.Contains("✦ New features in " + DemoVersion)
	s.Press("esc") // back to the list
	s.Contains("✦ Releases")
	s.Press("j", "enter")
	s.Contains("in v0.13.1", "1 of 7", "Every comment, newest first")
	s.Press("left", "right", "right", "right", "right", "right", "right")
	s.Contains("7 of 7", "🐛 Fixes", "GitHub stack (#44)")
	s.Press("enter", "esc")
	s.Lacks("✦ Releases")
	s.Contains("things need you")
	for x := range Width { // the version in the corner is a button
		if s.Send(tea.MouseClickMsg{X: x, Y: Height - 3, Button: tea.MouseLeft}); s.App.Overlay() == "news" {
			return
		}
	}
	t.Error("can't click the version")
}

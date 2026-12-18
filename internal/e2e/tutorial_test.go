package e2e

import (
	"fmt"
	"testing"

	"github.com/tristanmatthias/gh-review/internal/tutorial"
)

// Every story of the tutorial can be done, one after the other, by doing
// what each step says, and each step only moves on once it's done.
func TestTutorial(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("ctrl+t")
	if s.App.Overlay() != "tour" {
		t.Fatalf("overlay %q", s.App.Overlay())
	}
	s.Contains("Learn gh-review", "0 of 8 done", "Find your way around", "Tell us what you think")
	s.Press("enter")
	tour := s.App.Tour()
	for i, story := range tutorial.Stories {
		for j, step := range story.Steps {
			if si, sj := tour.Current(); si != i || sj != j || tour.Cheering() {
				t.Fatalf("%s: on story %d step %d, not step %d (%q)\n%s", story.ID, si, sj, j, step.Say, s.View())
			}
			s.Press(step.Try...)
			if si, sj := tour.Current(); si == i && sj == j && !tour.Cheering() {
				t.Fatalf("%s step %d didn't move on after %v (%q)\n%s", story.ID, j+1, step.Try, step.Say, s.View())
			}
		}
		if !tour.Cheering() || !tour.Done(story.ID) {
			t.Fatalf("%s: not done", story.ID)
		}
		s.Contains(story.Title + ": done!")
		s.Press("enter")
	}
	if s.App.Overlay() != "tour" {
		t.Fatalf("all done, overlay %q", s.App.Overlay())
	}
	s.Contains(fmt.Sprintf("%d of %d done", len(tutorial.Stories), len(tutorial.Stories)))
}

// A step only moves on once it's done: not on other keys. ctrl+t pauses
// for the list of stories, enter carries on where you were, and the
// stories you've done are kept, and shown done, next time.
func TestTutorialMenu(t *testing.T) {
	dir := t.TempDir()
	s := Start(t, dir)
	s.Press("ctrl+t", "enter")
	tour := s.App.Tour()
	s.Press("j", "k", "P") // not what it asked for
	if _, step := tour.Current(); step != 0 {
		t.Fatalf("moved on to step %d", step)
	}
	s.Contains("Find your way around", "1 / 6", "press", "▐ ? ▌")
	s.Press("?")
	if _, step := tour.Current(); step != 1 {
		t.Fatalf("step %d", step)
	}

	s.Press("ctrl+t") // the stories, with where you're up to
	s.Contains("step 2 of 6", "carry on")
	s.Press("enter")
	if s.App.Overlay() != "help" {
		t.Fatalf("not carried on: overlay %q", s.App.Overlay())
	}

	s.Press("esc", "ctrl+t", "8") // straight to a story
	s.Press("!", "esc")
	s.Contains("Tell us what you think: done!", "next: 🧭 Find your way around")
	s.Press("esc") // play around
	if tour.On() {
		t.Fatal("still on")
	}
	s.Press("ctrl+t")
	s.Contains("1 of 8 done", "✓ done")
	s.Press("q")
	if s.App.Tour() != nil {
		t.Fatal("didn't leave")
	}

	s = Start(t, dir)
	s.Press("ctrl+t")
	s.Contains("1 of 8 done", "✓ done")
	s.Lacks("step 2 of 6") // a story you didn't finish starts again
}

// On your own pull requests, ctrl+t leaves for a pretend project to take
// the tutorial on, straight away.
func TestTutorialFromYours(t *testing.T) {
	s := StartAsYours(t, t.TempDir())
	s.Press("ctrl+t")
	if !s.App.WantsTour() || s.App.Overlay() != "" {
		t.Fatalf("wants it %v, overlay %q", s.App.WantsTour(), s.App.Overlay())
	}
}

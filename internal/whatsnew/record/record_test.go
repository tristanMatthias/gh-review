package record

import (
	"slices"
	"testing"

	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/whatsnew"
)

// Every feature can be filmed, moves, and fits in the box.
func TestEveryClip(t *testing.T) {
	routes := []string{"updates", "reviews", "inbox", "pullrequest", "pullrequest/conversation", "pullrequest/diff", "pullrequest/checks"}
	seen := map[string]bool{}
	for _, f := range whatsnew.Features {
		t.Run(f.ID, func(t *testing.T) {
			if seen[f.ID] {
				t.Error("another has the same ID")
			}
			seen[f.ID] = true
			if f.At != "" && f.At != f.Clip.Show && !slices.Contains(routes, f.At) {
				t.Errorf("comes up at %q, which is nowhere", f.At)
			}
			if f.Title == "" || f.Text == "" || f.Icon == "" {
				t.Error("needs a title, a text and an icon")
			}
			if f.Clip.Show == "" {
				return
			}
			room := ui.ShowcaseInner(150)
			c := Clip(t, f.Clip, t.TempDir(), room)
			if w, h := c.Size(); w > room || h > 18 {
				t.Errorf("%d×%d is too big", w, h)
			}
			if len(c.Frames) < 2 {
				t.Error("nothing happens")
			}
		})
	}
}

func TestColoursThereAndBack(t *testing.T) {
	was := colours()
	if err := setColours(was); err != nil || colours() != was {
		t.Errorf("%v: %s, not %s", err, colours(), was)
	}
	if setColours("red") == nil {
		t.Error("took red")
	}
}

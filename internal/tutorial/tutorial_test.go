package tutorial

import (
	"image"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

type probe struct{ route, page, overlay string }

func (p probe) Route() string     { return p.route }
func (p probe) Page() string      { return p.page }
func (p probe) Overlay() string   { return p.overlay }
func (p probe) Depth() int        { return 1 }
func (p probe) Shows(string) bool { return false }

func press(t *Tour, k string) { t.Key(tea.KeyPressMsg{Code: rune(k[0]), Text: k}) }

// A step with a check moves on once it holds after a key; one without,
// once its key is pressed. Finishing a story is remembered.
func TestCheck(t *testing.T) {
	t.Setenv("GH_REVIEW_STATE_DIR", t.TempDir())
	tour := New()
	tour.Stories = []Story{{ID: "s", Steps: []Step{
		{Keys: []ui.Key{ui.K.App.Help}, Done: open("help")},
		{Keys: []ui.Key{ui.K.Mark.Done}},
	}}}
	tour.Start(0)
	tour.Check(probe{overlay: "help"}) // no key yet
	if _, step := tour.Current(); step != 0 {
		t.Fatal("moved on without a key")
	}
	press(tour, "j")
	tour.Check(probe{})
	if _, step := tour.Current(); step != 0 {
		t.Fatal("moved on before it held")
	}
	tour.Check(probe{overlay: "help"})
	if _, step := tour.Current(); step != 1 {
		t.Fatal("didn't move on once it held")
	}
	press(tour, "j")
	tour.Check(probe{})
	if tour.Cheering() {
		t.Fatal("done on the wrong key")
	}
	press(tour, "x")
	tour.Check(probe{})
	if !tour.Cheering() || !tour.Done("s") || !New().Done("s") {
		t.Fatal("not done, or not remembered")
	}
}

// The card goes beside what it's about if there's room, else under or over
// it, else in the corner; never on the header or the footer.
func TestPlace(t *testing.T) {
	for _, c := range []struct {
		name string
		spot image.Rectangle
		want image.Point
	}{
		{"beside", image.Rect(0, 5, 40, 10), image.Pt(42, 5)},
		{"to the left", image.Rect(60, 5, 100, 10), image.Pt(8, 5)},
		{"under", image.Rect(10, 2, 95, 8), image.Pt(45, 9)},
		{"over", image.Rect(10, 25, 95, 28), image.Pt(45, 14)},
		{"the corner", image.Rect(0, 1, 100, 28), image.Pt(47, 17)},
	} {
		if got := Place(c.spot, 50, 10, 100, 30); got != c.want {
			t.Errorf("%s: %v, not %v", c.name, got, c.want)
		}
	}
}

// Someone new starts with the tour, once.
func TestFirst(t *testing.T) {
	t.Setenv("GH_REVIEW_STATE_DIR", t.TempDir())
	if First(false) {
		t.Error("for someone who isn't new")
	}
	if !First(true) || First(true) {
		t.Error("not once")
	}
}

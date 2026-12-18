// Package tutorial teaches gh-review by doing: short stories, one for each
// thing people come to it for, each a few steps long. A card hovers over
// the app saying what to press, the rest of the screen dims around what
// it's about, and it moves on once you've done it, for real, on a pretend
// project (see internal/github/sim). Nothing goes to GitHub.
//
// The stories are data (see Stories): to teach something new, add one.
package tutorial

import (
	"image/color"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Probe is what a step can see of the app, to tell if you've done it.
type Probe interface {
	Route() string          // where you are: "updates", "pullrequest/diff"
	Page() string           // the page's title: "Reviews"
	Overlay() string        // what's open in front: "help", "composer"; "" for nothing
	Depth() int             // screens open on the page: 1 is the page itself
	Shows(text string) bool // whether it's on screen
}

// Story is one thing people come to gh-review for, learned a step at a time.
type Story struct {
	ID, Icon, Title string
	Hue             color.Color // its colour, on its card; green is for done
	Pitch           string      // what it's for, on its card
	Then            string      // what you can do now, when it's done
	Steps           []Step
}

// Step is one thing to do. It's done when Done says so, after a key; with
// no Done, when one of its Keys is pressed.
type Step struct {
	Say  string   // markdown: what to do, and why
	Keys []ui.Key // the keys to press, shown on the card
	Spot string   // what to light up: the start of a layer's ID ("card" is every card#n); what's open in front is lit up anyway
	Done func(Probe) bool
	Try  []string // keys that do it, for the tests and the clip
}

// LeaveMsg is that you've had enough of the tour: the app goes back to
// where you were before it.
type LeaveMsg struct{}

// progress is the stories you've finished, by ID.
var progress = state.Setting[map[string]bool]{Key: "done", File: "tutorial.json"}

// Tour is the stories, which one you're on and how far, and whether the
// list of them is open.
type Tour struct {
	Stories []Story
	done    map[string]bool
	menu    bool // the list of stories is open, and has the keys
	sel     int  // the story selected in it
	story   int  // the one you're on; -1 for none
	step    int
	key     bool // the step's key was pressed
	pressed bool // a key since the step came up: Done is only asked after one
	cheer   bool // you've just finished the story: the card says well done
}

// New is the tour, with the list of stories open.
func New() *Tour {
	t := &Tour{Stories: Stories, done: progress.Get(nil), story: -1, menu: true}
	if t.done == nil {
		t.done = map[string]bool{}
	}
	t.sel = t.next(-1)
	return t
}

// Menu is whether the list of stories is open: it has every key.
func (t *Tour) Menu() bool { return t != nil && t.menu }

// On is whether a story is going, or has just finished: there's a card.
func (t *Tour) On() bool { return t != nil && !t.menu && (t.story >= 0 || t.cheer) }

// Done is whether you've finished the story.
func (t *Tour) Done(id string) bool { return t.done[id] }

// Current is the story you're on, and the step: -1 for none.
func (t *Tour) Current() (story, step int) { return t.story, t.step }

// Step is the step you're on, if a story is going.
func (t *Tour) Step() (Step, bool) {
	if t == nil || t.story < 0 || t.cheer {
		return Step{}, false
	}
	return t.Stories[t.story].Steps[t.step], true
}

// Start begins story i, at its first step.
func (t *Tour) Start(i int) {
	t.story, t.step, t.menu, t.cheer, t.key, t.pressed = i, 0, false, false, false, false
	t.sel = i
}

// next is the first story after i you haven't done, going round to the
// start; or the one after i, if you've done them all.
func (t *Tour) next(i int) int {
	for d := 1; d <= len(t.Stories); d++ {
		if j := (i + d) % len(t.Stories); !t.done[t.Stories[j].ID] {
			return j
		}
	}
	return (i + 1) % len(t.Stories)
}

// Key takes a key before the app does: taken is whether the app should
// see it too. ctrl+t opens the list of stories from anywhere, which then
// has the keys; anything else goes to the app, and might be what the step
// asks for.
func (t *Tour) Key(msg tea.KeyPressMsg) (cmd tea.Cmd, taken bool) {
	if t == nil {
		return nil, false
	}
	if t.menu {
		return t.menuKey(msg), true
	}
	if ui.K.App.Tour.Matches(msg) {
		t.menu = true
		return nil, true
	}
	if t.cheer {
		switch {
		case ui.K.Nav.Enter.Matches(msg):
			if t.all() {
				t.cheer, t.menu = false, true
			} else {
				t.Start(t.next(t.story))
			}
			return nil, true
		case ui.K.Nav.Cancel.Matches(msg):
			t.cheer, t.story = false, -1
			return nil, true
		}
		return nil, false
	}
	if s, ok := t.Step(); ok {
		t.pressed = true
		if slices.ContainsFunc(s.Keys, func(k ui.Key) bool { return k.Matches(msg) }) {
			t.key = true
		}
	}
	return nil, false
}

// menuKeys are the list of stories' own: it's a grid, two across.
var menuKeys = ui.Keymap[*Tour]{
	{Key: ui.K.Nav.Down, Help: "move", Do: func(t *Tour) tea.Cmd { t.move(2); return nil }},
	{Key: ui.K.Nav.Up, Hidden: true, Do: func(t *Tour) tea.Cmd { t.move(-2); return nil }},
	{Key: ui.K.Nav.Right, Hidden: true, Do: func(t *Tour) tea.Cmd { t.move(1); return nil }},
	{Key: ui.K.Nav.Left, Hidden: true, Do: func(t *Tour) tea.Cmd { t.move(-1); return nil }},
	{Key: ui.K.Nav.Enter, Help: "start", Do: func(t *Tour) tea.Cmd {
		if t.sel == t.story && !t.cheer {
			t.menu = false // carry on
		} else {
			t.Start(t.sel)
		}
		return nil
	}},
	{Key: ui.K.Tabs.Jump, Hidden: true, DoKey: func(t *Tour, msg tea.KeyPressMsg) tea.Cmd {
		if i := ui.Digit(msg); i >= 0 && i < len(t.Stories) {
			t.Start(i)
		}
		return nil
	}},
	{Key: ui.Key{"esc", "ctrl+t"}, Help: "close", Do: func(t *Tour) tea.Cmd { t.menu = false; return nil }},
	{Key: ui.Key{"q"}, Help: "leave the tour", Do: func(*Tour) tea.Cmd { return ui.Emit(LeaveMsg{}) }},
}

func (t *Tour) menuKey(msg tea.KeyPressMsg) tea.Cmd {
	cmd, _ := menuKeys.Handle(t, msg)
	return cmd
}

func (t *Tour) move(d int) {
	if to := t.sel + d; to >= 0 && to < len(t.Stories) {
		t.sel = to
	}
}

// Check moves on once you've done the step. It's asked after everything
// the app does, with what it can see.
func (t *Tour) Check(p Probe) {
	s, ok := t.Step()
	if !ok || !t.pressed {
		return
	}
	if s.Done != nil && !s.Done(p) || s.Done == nil && !t.key {
		return
	}
	t.key, t.pressed = false, false
	if t.step++; t.step < len(t.Stories[t.story].Steps) {
		return
	}
	t.done[t.Stories[t.story].ID] = true
	progress.Set(t.done)
	t.step, t.cheer = 0, true
}

// all is whether you've done every story.
func (t *Tour) all() bool {
	for _, s := range t.Stories {
		if !t.done[s.ID] {
			return false
		}
	}
	return true
}

// count is how many stories you've done.
func (t *Tour) count() (n int) {
	for _, s := range t.Stories {
		if t.done[s.ID] {
			n++
		}
	}
	return n
}

// taken is whether someone new to gh-review has been shown the tour.
var taken = state.Setting[bool]{Key: "taken", File: "tutorial.json"}

// First is whether to start with the tour: once, for someone new to
// gh-review, the first time it opens.
func First(newcomer bool) bool {
	if !newcomer || taken.Get(false) {
		return false
	}
	taken.Set(true)
	return true
}

// Cheering is whether you've just finished a story, and the card says so.
func (t *Tour) Cheering() bool { return t.cheer }

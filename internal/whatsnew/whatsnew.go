// Package whatsnew tells people about new features, as they come across
// them: a box comes up the first time they're somewhere a feature is, with a
// clip of it working. Each is shown once.
//
// Announcing a feature is adding it to Features. At is the route it comes up
// on (see ui.Route): just being there is enough, and nothing has to be set
// up for it. "pullrequest" is any tab of a pull request, "pullrequest/diff"
// only the changed files. It can also be the ID of a layer, for something
// that isn't always on the screen it's part of.
//
// The clips aren't files. They're recorded when they're needed, by running
// gh-review itself on the simulated GitHub and cutting out one part of the
// screen (see whatsnew/record), so they're always how it looks now, in the
// colours of the terminal they're shown in.
package whatsnew

import (
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/github/sim"
	"github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Feature is one thing to tell people about.
type Feature struct {
	ID    string // how it's remembered that it's been seen: never change it
	At    string // where it comes up
	Icon  string
	Title string
	Text  string // markdown; a sentence or two
	Clip  Clip   // none if there's nothing to see
}

// Clip is how to record a feature working.
type Clip struct {
	On     string // the simulated pull request it's on: "acme/api#412"
	Show   string // the ID of the layer to cut out
	Trim   Trim   // what to leave off it
	Height int    // of the terminal, for something that fills it; 40 if 0
	Before []Step // done before it starts
	Steps  []Step
}

// Trim is cells off each side.
type Trim struct{ Top, Right, Bottom, Left int }

// Step is one thing that happens: a key, something typed, or something on
// GitHub.
type Step struct {
	Key   ui.Key
	Type  string
	World func(*sim.World)
	Say   string        // a word or two on it
	Busy  time.Duration // how long what the key started takes
	Hold  time.Duration // how long to look at it after; a moment if 0
}

// How often people hear from us.
const (
	atOnce = 3              // pages at a time
	rest   = 20 * time.Hour // from one time to the next
	settle = 900 * time.Millisecond
)

var (
	seenSetting = state.Setting[map[string]time.Time]{Key: "seen", File: "whatsnew.json"}
	newcomer    = state.Setting[bool]{Key: "newcomer", File: "whatsnew.json"}
)

// Recorder records a feature's clip, w cells wide at most.
type Recorder func(id string, w int) (ui.Clip, error)

// News decides what to show, and when. A nil one never has anything.
type News struct {
	features []Feature
	record   Recorder
	seen     map[string]time.Time
	perVisit int
	forget   bool // nothing's written down, and there's no wait
	fetching bool
	clips    sync.Map // by ID and width

	box     *ui.Showcase
	showing []Feature
}

// New is the news for whoever's running gh-review. Someone who has just
// started using it hears of one thing at a time: it's all new to them.
func New(r Recorder) *News {
	n := &News{features: Features, record: r, perVisit: atOnce, seen: seenSetting.Get(nil)}
	if n.seen == nil {
		n.seen = map[string]time.Time{}
		if _, err := os.Stat(state.Path("settings.json")); err != nil {
			newcomer.Set(true)
		}
		seenSetting.Set(n.seen)
	}
	if newcomer.Get(false) {
		n.perVisit = 1
	}
	return n
}

// Rehearse shows everything, every time, for the demo and for trying out
// a new one.
func Rehearse(r Recorder) *News {
	return &News{features: Features, record: r, perVisit: len(Features), seen: map[string]time.Time{}, forget: true}
}

// ReadyMsg is clips recorded, for Show.
type ReadyMsg struct {
	features []Feature
	slides   []ui.Slide
}

type clipKey struct {
	id string
	w  int
}

// due is what's to be shown, given what's on screen.
func (n *News) due(on func(place string) bool) []Feature {
	if !n.forget && slices.ContainsFunc(slices.Collect(maps.Values(n.seen)), func(t time.Time) bool { return time.Since(t) < rest }) {
		return nil
	}
	var out []Feature
	for _, f := range n.features {
		if _, seen := n.seen[f.ID]; !seen && len(out) < n.perVisit && on(f.At) {
			out = append(out, f)
		}
	}
	return out
}

// Check looks for something new where you are, and gets it ready. It's
// asked after everything that happens; calm is whether now's a good time.
func (n *News) Check(calm bool, on func(string) bool, w int) tea.Cmd {
	if n == nil || n.fetching || n.Open() || !calm {
		return nil
	}
	fs := n.due(on)
	if len(fs) == 0 {
		return nil
	}
	n.fetching = true
	inner := ui.ShowcaseInner(w)
	return func() tea.Msg {
		wait := time.After(settle)
		msg := ReadyMsg{features: fs, slides: make([]ui.Slide, len(fs))}
		var wg sync.WaitGroup
		for i, f := range fs {
			wg.Go(func() { msg.slides[i] = ui.Slide{Icon: f.Icon, Title: f.Title, Text: f.Text, Clip: n.clip(f, inner)} })
		}
		wg.Wait()
		<-wait
		return msg
	}
}

func (n *News) clip(f Feature, w int) ui.Clip {
	if f.Clip.Show == "" || n.record == nil {
		return ui.Clip{}
	}
	if c, ok := n.clips.Load(clipKey{f.ID, w}); ok {
		return c.(ui.Clip)
	}
	c, err := n.record(f.ID, w)
	if err != nil { // the words will do
		c = ui.Clip{}
	}
	n.clips.Store(clipKey{f.ID, w}, c)
	return c
}

// Show opens the box, unless it's become a bad time or you've gone
// elsewhere: then it's looked at again after the next thing that happens.
func (n *News) Show(msg ReadyMsg, calm bool, on func(string) bool) {
	n.fetching = false
	if !calm || !slices.ContainsFunc(msg.features, func(f Feature) bool { return on(f.At) }) {
		return
	}
	n.box, n.showing = ui.NewShowcase(msg.slides), msg.features
	n.mark()
}

// mark remembers that the page that's up has been seen.
func (n *News) mark() {
	n.seen[n.showing[n.box.Slide()].ID] = time.Now()
	if !n.forget {
		seenSetting.Set(n.seen)
	}
}

func (n *News) Open() bool { return n != nil && n.box != nil }

// Update is a key while it's open. Closing it early leaves the pages that
// weren't reached for another day; not in a rehearsal, which would go on
// and on.
func (n *News) Update(k tea.KeyPressMsg) {
	if !n.box.Update(k) {
		n.mark()
		return
	}
	if n.forget {
		for _, f := range n.showing {
			n.seen[f.ID] = time.Now()
		}
	}
	n.box = nil
}

func (n *News) View(w, h int) string { return n.box.View(w, h) }

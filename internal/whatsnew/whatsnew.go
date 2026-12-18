// Package whatsnew tells people about new features, as they come across
// them: a box comes up the first time they're somewhere a feature is, with a
// clip of it working. Each is shown once. They're shown together, with the
// rest of what changed, after an update and in the list of releases.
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
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/github/sim"
	"github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/update"
)

// Feature is one thing to tell people about.
type Feature struct {
	ID    string // how it's remembered that it's been seen: never change it
	At    string // where it comes up; only with its release if empty
	In    string // the release it came in: "v0.13.2"
	PR    int    // its pull request, to leave it out of the rest of that release's notes
	Icon  string
	Title string
	Text  string // markdown; a sentence or two
	Clip  Clip   // none if there's nothing to see
}

// Clip is how to record a feature working.
type Clip struct {
	On     string        // the simulated pull request it's on: "acme/api#412"; the first page if none
	Show   string        // the ID of the layer to cut out
	Trim   Trim          // what to leave off it
	Width  int           // of the terminal, the room there is if 0: what doesn't fit is off the right
	Height int           // of the terminal, for something that fills it; 40 if 0
	Every  time.Duration // from one frame to the next, for a big picture; 60ms if 0
	Before []Step        // done before it starts
	Steps  []Step
}

// Screen is what to Show for all of it, not one layer.
const Screen = "screen"

const repoURL = "https://github.com/" + update.Repo

// Words is the text, with the pull request to read more in.
func (f Feature) Words() string {
	if f.PR == 0 {
		return f.Text
	}
	return fmt.Sprintf("%s (#%d)", f.Text, f.PR)
}

// Trim is cells off each side.
type Trim struct{ Top, Right, Bottom, Left int }

// Step is one thing that happens: a key, something typed, or something on
// GitHub.
type Step struct {
	Key   ui.Key
	Type  string
	Paste string
	World func(*sim.World)
	Say   string        // a word or two on it
	Busy  time.Duration // how long what the key started takes
	Hold  time.Duration // how long to look at it after; a moment if 0
}

// How often people hear from us.
const (
	// the last release that couldn't say what's new: what anyone who was
	// here before had, at most
	before = "v0.13.1"

	catchUp = 3              // releases at once, after skipping some
	atOnce  = 3              // pages at a time
	pause   = 20 * time.Hour // from one time to the next
	settle  = 900 * time.Millisecond
)

var (
	seenSetting = state.Setting[map[string]time.Time]{Key: "seen", File: "whatsnew.json"}
	lastRun     = state.Setting[string]{Key: "version", File: "whatsnew.json"}
	newcomer    = state.Setting[bool]{Key: "newcomer", File: "whatsnew.json"}
)

// Recorder records a feature's clip, w cells wide at most.
type Recorder func(id string, w int) (ui.Clip, error)

// Lister is every release, newest first.
type Lister func() ([]update.Release, error)

// News decides what to show, and when. A nil one never has anything.
type News struct {
	features []Feature
	record   Recorder
	releases Lister
	version  string // what's running; empty for a build that isn't a release
	was      string // what ran last time
	seen     map[string]time.Time
	perVisit int
	quiet    bool // nothing comes up by itself
	forget   bool // nothing's written down, and there's no wait
	launched bool // what's new in this version has been dealt with
	fetching bool
	clips    sync.Map // by ID and width

	list    *releases    // the box of them, behind the one it opened
	box     *ui.Showcase // what's new
	showing []Feature    // in box, if it's because of where you are
	told    bool         // you've just closed one: nothing more until you move on
	toldOn  string       // the route that was on
}

// New is the news for whoever's running gh-review. Someone who has just
// started using it hears of one thing at a time, old and new: it's all new to
// them.
func New(r Recorder, rs Lister) *News {
	n := &News{record: r, releases: rs, perVisit: atOnce, seen: seenSetting.Get(nil), was: lastRun.Get("")}
	if v := update.Version(); v != "dev" {
		n.version = v
	}
	if n.seen == nil {
		n.seen = map[string]time.Time{}
		if _, err := os.Stat(state.Path("settings.json")); err != nil {
			newcomer.Set(true)
			n.launched = true
		}
		seenSetting.Set(n.seen)
	}
	for _, f := range Features {
		if update.Newer(f.In, before) {
			n.features = append(n.features, f)
		}
	}
	if newcomer.Get(false) { // it's all new: the tutorial teaches it (see Newcomer)
		n.features = nil
	}
	if n.version == "" || n.was != "" && !update.Newer(n.version, n.was) {
		n.launched = true
	}
	if n.launched && n.version != "" {
		lastRun.Set(n.version)
	}
	return n
}

// Rehearse shows everything, every time, for the demo and for trying out
// a new one.
func Rehearse(r Recorder, rs Lister) *News {
	return &News{features: In(update.Version()), record: r, releases: rs, version: update.Version(), perVisit: len(Features), seen: map[string]time.Time{}, forget: true}
}

// Newcomer is whether gh-review is new to whoever's running it: they're
// offered the tutorial, not told of features one by one.
func (n *News) Newcomer() bool { return n != nil && newcomer.Get(false) }

// Hush has nothing come up by itself: the releases still open when asked for.
func (n *News) Hush() { n.quiet = true }

// ReadyMsg is clips recorded, for Show.
type ReadyMsg struct {
	slides   []ui.Slide
	features []Feature // for where you are
	picked   bool      // a release from the list
}

// LoadedMsg is the list of releases.
type LoadedMsg struct {
	all []update.Release
	err error
}

type clipKey struct {
	id string
	w  int
}

// due is what's to be shown, given what's on screen.
func (n *News) due(on func(place string) bool) []Feature {
	if !n.forget && slices.ContainsFunc(slices.Collect(maps.Values(n.seen)), func(t time.Time) bool { return time.Since(t) < pause }) {
		return nil
	}
	var out []Feature
	for _, f := range n.features {
		if _, seen := n.seen[f.ID]; !seen && f.At != "" && len(out) < n.perVisit && on(f.At) {
			out = append(out, f)
		}
	}
	return out
}

// Check looks for something new, in this version or where you are, and gets
// it ready. It's asked after everything that happens; calm is whether now's
// a good time, and route where you are.
func (n *News) Check(calm bool, route string, on func(string) bool, w int) tea.Cmd {
	if n == nil || n.quiet || n.fetching || n.Open() || !calm {
		return nil
	}
	if n.told {
		n.told, n.toldOn = false, route
	}
	inner := ui.ShowcaseInner(w)
	if !n.launched {
		n.fetching = true
		return after(settle, func() tea.Msg { return ReadyMsg{slides: n.sinceLast(inner)} })
	}
	if route == n.toldOn {
		return nil
	}
	n.toldOn = ""
	fs := n.due(on)
	if len(fs) == 0 {
		return nil
	}
	n.fetching = true
	return after(settle, func() tea.Msg { return ReadyMsg{features: fs, slides: n.slides(fs, inner)} })
}

// after does f, taking at least d.
func after(d time.Duration, f tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		wait := time.After(d)
		msg := f()
		<-wait
		return msg
	}
}

// slides records fs' clips, all at once.
func (n *News) slides(fs []Feature, w int) []ui.Slide {
	out := make([]ui.Slide, len(fs))
	var wg sync.WaitGroup
	for i, f := range fs {
		wg.Go(func() {
			out[i] = ui.Slide{Icon: f.Icon, Title: f.Title, Text: f.Words(), Repo: repoURL, In: f.In, Clip: n.clip(f, w)}
		})
	}
	wg.Wait()
	return out
}

// release is everything in r: its features, then the rest of its notes.
func (n *News) release(r update.Release, w int) []ui.Slide {
	fs := In(r.Tag)
	out := n.slides(fs, w)
	if text := rest(r.Notes, fs); text != "" || len(fs) == 0 {
		s := ui.Slide{Icon: "📋", Title: "Everything else", Text: text, Repo: repoURL, In: r.Tag}
		if len(fs) == 0 {
			s.Title = "What changed"
		}
		// one kind of thing: its heading is title enough
		if head, body, ok := strings.Cut(text, "\n\n"); ok && strings.HasPrefix(head, "#") && !strings.Contains(body, "\n#") {
			if icon, title, ok := strings.Cut(strings.TrimLeft(head, "# "), " "); ok {
				s.Icon, s.Title, s.Text = icon, title, body
			}
		}
		if text == "" {
			s.Text = "_This release has no notes._"
		}
		out = append(out, s)
	}
	return out
}

// sinceLast is the releases since the one that ran last time.
func (n *News) sinceLast(w int) []ui.Slide {
	var all []update.Release
	if n.releases != nil {
		all, _ = n.releases() // the features are known without
	}
	var out []ui.Slide
	count := 0
	for _, r := range all {
		later := r.Tag == n.version || n.was != "" && update.Newer(r.Tag, n.was) && update.Newer(n.version, r.Tag)
		if later && count < catchUp {
			out = append(out, n.release(r, w)...)
			count++
		}
	}
	if count == 0 {
		out = n.slides(In(n.version), w)
	}
	return out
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
	switch {
	case msg.picked:
		if n.list != nil { // closed since, if not
			n.list.opening = ""
			n.box, n.showing = ui.NewShowcase(msg.slides), nil
		}
		return
	case n.Open(): // you've opened the releases yourself
		n.fetching = false
		return
	case msg.features == nil: // this version
		n.fetching = false
		if !calm {
			return
		}
		n.launched = true
		if !n.forget {
			lastRun.Set(n.version)
		}
		if len(msg.slides) > 0 {
			n.box, n.showing = ui.NewShowcase(msg.slides), nil
		}
		return
	}
	n.fetching = false
	if !calm || !slices.ContainsFunc(msg.features, func(f Feature) bool { return on(f.At) }) {
		return
	}
	n.box, n.showing = ui.NewShowcase(msg.slides), msg.features
	n.mark()
}

// Releases opens the list of them.
func (n *News) Releases() tea.Cmd {
	if n == nil || n.releases == nil {
		return nil
	}
	n.list = &releases{loading: true, on: n.version}
	return func() tea.Msg {
		rs, err := n.releases()
		return LoadedMsg{rs, err}
	}
}

func (n *News) Loaded(msg LoadedMsg) {
	if n.list != nil {
		n.list.set(msg.all, msg.err)
	}
}

// mark remembers that the page that's up has been seen, if it came up
// because of where you are. One in a release hasn't: it's shown again there.
func (n *News) mark() {
	if n.showing == nil {
		return
	}
	n.seen[n.showing[n.box.Slide()].ID] = time.Now()
	if !n.forget {
		seenSetting.Set(n.seen)
	}
}

func (n *News) Open() bool { return n != nil && (n.box != nil || n.list != nil) }

// Update is a key while it's open, on a screen w wide. Closing it early
// leaves the pages that weren't reached for another day; not in a rehearsal,
// which would go on and on.
func (n *News) Update(k tea.KeyPressMsg, w int) tea.Cmd {
	if n.box == nil {
		r, closed := n.list.update(k)
		switch {
		case closed:
			n.list = nil
		case r != nil:
			inner := ui.ShowcaseInner(w)
			return func() tea.Msg { return ReadyMsg{picked: true, slides: n.release(*r, inner)} }
		}
		return nil
	}
	if !n.box.Update(k) {
		n.mark()
		return nil
	}
	if n.forget {
		for _, f := range n.showing {
			n.seen[f.ID] = time.Now()
		}
	}
	n.told = true
	n.box = nil // back to the list, if it was opened from there
	return nil
}

func (n *News) View(w, h int) string {
	if n.box != nil {
		return n.box.View(w, h)
	}
	return n.list.view(w, h)
}

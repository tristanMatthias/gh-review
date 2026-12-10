package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/ui/uitest"
)

// Visit is one declared shot, performed: the session is left in the state
// the shot shows.
type Visit struct {
	ui.Shot // as declared; Name is unique
	Screen  string
	Keys    []string // everything pressed since launch
	Before  string   // the frame just before the shot's own keys
	Frames  []Frame  // every step from the screen to the shot, for an animation
	Session *Session
}

// Frame is one step of a shot's animation: the screen after pressing Key.
type Frame struct {
	Key  string // "" for the first frame
	View string // as the terminal draws it, with colour
}

// maxCursorSteps bounds the search for a row where a shot's key applies.
const maxCursorSteps = 60

// Crawl performs every shot the app declares (see ui.Shot) and calls visit
// with each. It starts on every page, and follows shots that open a new
// screen to that screen's shots. Each shot runs in a fresh world.
func Crawl(t uitest.TB, visit func(Visit)) {
	dir, err := os.MkdirTemp("", "gh-review-e2e-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	c := &crawler{t: t, dir: dir, visit: visit, seen: map[string]bool{}, taken: map[string]bool{}}
	s := c.start(nil)
	// the first page (Updates) last: its cards open pull requests on
	// whichever tab they're about, so those are crawled from Reviews instead
	pages := s.App.Pages()
	for _, p := range append(pages[1:], pages[0]) {
		c.crawl(p.Key.Press())
	}
}

type crawler struct {
	t     uitest.TB
	dir   string // each session's state dir goes in here
	n     int
	visit func(Visit)
	seen  map[string]bool // screen types already crawled
	taken map[string]bool // shot names already performed
}

func (c *crawler) start(path []string) *Session {
	c.n++
	s := Start(c.t, filepath.Join(c.dir, strconv.Itoa(c.n)))
	s.Press(path...)
	return s
}

func (c *crawler) crawl(path []string) {
	s := c.start(path)
	screen := fmt.Sprintf("%T", s.App.Top())
	if c.seen[screen] {
		return
	}
	c.seen[screen] = true
	for _, shot := range s.App.Shots() {
		if shot.Name == "" {
			continue
		}
		if c.taken[shot.Name] {
			continue
		}
		c.taken[shot.Name] = true
		c.take(path, shot.Name, screen)
	}
}

func (c *crawler) take(path []string, name, screen string) {
	s := c.start(path)
	shot, ok := find(s.App.Shots(), name)
	if !ok {
		c.t.Fatalf("shot %s: gone on replay", name)
	}
	keys := slices.Clone(path)
	frame := func() string { return s.App.Model.View().Content } // with colour
	frames := []Frame{{View: frame()}}
	press := func(ks ...string) {
		for _, k := range ks {
			s.Press(k)
			keys = append(keys, k)
			frames = append(frames, Frame{k, frame()})
		}
	}
	press(shot.Before...)
	if shot.Ready != nil {
		shot, _ = find(s.App.Shots(), name) // bound to the state after Before
		for i := 0; !shot.Ready(); i++ {
			if i == maxCursorSteps {
				c.t.Fatalf("shot %s: no row where %v applies after %d moves", name, shot.Keys, maxCursorSteps)
			}
			press("j")
		}
	}
	before := s.View()
	depth := s.App.Depth()
	press(shot.Keys...)
	if shot.Type != "" {
		for _, w := range strings.SplitAfter(shot.Type, " ") { // a word at a time
			s.Type(w)
			frames = append(frames, Frame{View: frame()})
		}
	}
	if shot.Msg != nil {
		s.Send(shot.Msg)
		frames = append(frames, Frame{View: frame()})
	}
	shot.Name = name
	c.visit(Visit{Shot: shot, Screen: screen, Keys: keys, Before: before, Frames: frames, Session: s})
	if s.App.Depth() > depth && shot.Type == "" && shot.Msg == nil {
		c.crawl(keys)
	}
}

func find(shots []ui.Shot, name string) (ui.Shot, bool) {
	for _, s := range shots {
		if s.Name == name {
			return s, true
		}
	}
	return ui.Shot{}, false
}

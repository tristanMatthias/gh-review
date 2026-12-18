package app

import (
	"image"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tristanmatthias/gh-review/internal/tutorial"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// The tutorial (see package tutorial) runs on a pretend project, never on
// your own: from your own, ctrl+t asks, then gh-review leaves for the
// pretend one (see WantsTour) and comes back after.

// Sandbox says gh-review is on a pretend project, so the tutorial can run
// right here.
func (m *Model) Sandbox() { m.sandbox = true }

// StartTour opens the tutorial's list of stories. alone is that gh-review
// was started for it: leaving it quits.
func (m *Model) StartTour(alone bool) {
	m.tour, m.tourOnly = tutorial.New(), alone
}

// WantsTour is whether gh-review quit to take the tutorial, on a pretend
// project.
func (m *Model) WantsTour() bool { return m.wantTour }

// tourKey is what ctrl+t does, and the tutorial's say in every key. On a
// pretend project, the tutorial starts here; on yours, gh-review leaves for
// one (see WantsTour).
func (m *Model) tourKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.tour != nil {
		return m.tour.Key(msg)
	}
	if !ui.K.App.Tour.Matches(msg) {
		return nil, false
	}
	if m.sandbox {
		m.StartTour(false)
		return nil, true
	}
	m.wantTour = true
	return tea.Quit, true
}

// leaveTour is that you've had enough of the tutorial.
func (m *Model) leaveTour() tea.Cmd {
	if m.tourOnly {
		return tea.Quit
	}
	m.tour = nil
	return nil
}

// probe is what the tutorial sees of the app.
type probe struct {
	m    *Model
	seen *string
}

func (p probe) Route() string   { return ui.Route(p.m.top()) }
func (p probe) Page() string    { return p.m.pages[p.m.page].Title }
func (p probe) Overlay() string { return p.m.overlay() }
func (p probe) Depth() int      { return len(p.m.stack) }
func (p probe) Shows(text string) bool {
	if *p.seen == "" {
		p.m.bare = true
		*p.seen = ansi.Strip(p.m.View().Content)
		p.m.bare = false
	}
	return strings.Contains(*p.seen, text)
}

// checkTour moves the tutorial on, if you've done what it asked.
func (m *Model) checkTour() {
	if m.tour.On() {
		m.tour.Check(probe{m: m, seen: new(string)})
	}
}

// overlays are the layers in front of the screen, by ID: when one's open,
// the tutorial lights it up, as that's what you're using.
var overlays = []string{"feedback", "composer", "confirm", "pick", "ask", "stack", "stack-offer", "description", "help", "update", "news"}

// spot is what the tutorial lights up: what's in front, what the step is
// about, or the page.
func (m *Model) spot(s tutorial.Step) image.Rectangle {
	for _, id := range overlays {
		if l := m.comp.GetLayer(id); l != nil {
			return image.Rect(l.GetX(), l.GetY(), l.GetX()+l.Width(), l.GetY()+l.Height())
		}
	}
	if r, ok := ui.Find(m.comp, m.w, m.h, s.Spot); ok {
		return r
	}
	return image.Rect(0, 1, m.w, m.h-2)
}

// drawTour puts the tutorial over the frame: the rest dimmed around what
// it's about, and its card, or its list of stories, in front.
func (m *Model) drawTour(c *lipgloss.Canvas) {
	if m.bare || m.tour == nil {
		return
	}
	var box string
	var at image.Point
	switch {
	case m.tour.Menu():
		box = m.tour.MenuView(m.w, m.h-3)
		ui.Spotlight(c, image.Rectangle{})
		at = image.Pt(max(0, (m.w-lipgloss.Width(box))/2), max(1, 1+(m.h-3-lipgloss.Height(box))/2))
	case m.tour.On():
		box = m.tour.CardView(m.w)
		s, _ := m.tour.Step()
		spot := m.spot(s)
		ui.Spotlight(c, spot)
		at = tutorial.Place(spot, lipgloss.Width(box), lipgloss.Height(box), m.w, m.h)
	default:
		return
	}
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	ui.Shadow(c, image.Rect(at.X+2, at.Y+1, at.X+bw+2, at.Y+bh+1))
	c.Compose(lipgloss.NewCompositor(lipgloss.NewLayer(box).X(at.X).Y(at.Y)))
}

// overlay names what's open in front of the screen, if anything.
func (m *Model) overlay() string {
	switch {
	case m.tour.Menu():
		return "tour"
	case m.box.Open():
		return "feedback"
	case m.composer.Open:
		return "composer"
	case m.confirm != nil:
		return "confirm"
	case m.pick != nil:
		return "pick"
	case m.ask != nil:
		return "ask"
	case m.desc != nil:
		return "description"
	case m.stacked != nil:
		return "stack"
	case m.offer != nil:
		return "stack-offer"
	case m.update.open:
		return "update"
	case m.help.Open:
		return "help"
	case m.news.Open():
		return "news"
	}
	return ""
}

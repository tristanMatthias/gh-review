// Package e2e runs the whole program against the simulated GitHub (see
// internal/github/sim): the end-to-end tests and the screenshot tool both
// start here.
package e2e

import (
	"os"
	"time"

	"github.com/tristanmatthias/gh-review/internal/app"
	"github.com/tristanmatthias/gh-review/internal/feedback"
	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/github/sim"
	"github.com/tristanmatthias/gh-review/internal/inbox"
	"github.com/tristanmatthias/gh-review/internal/reviews"
	"github.com/tristanmatthias/gh-review/internal/store"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/ui/backdrop"
	"github.com/tristanmatthias/gh-review/internal/ui/uitest"
	"github.com/tristanmatthias/gh-review/internal/update"
	"github.com/tristanmatthias/gh-review/internal/updates"
	"github.com/tristanmatthias/gh-review/internal/whatsnew"
)

// DemoVersion is the version the app reports in demos and screenshots.
var DemoVersion = whatsnew.Features[0].In

// Size is the terminal the app is driven at: wide enough for every column.
const Width, Height = 150, 40

// clock is when every session happens: the greeting and the sea behind the
// cards follow the time of day, and screenshots mustn't.
var clock = time.Date(2026, 12, 10, 2, 0, 0, 0, time.UTC)

// Session is the running program and the world behind it.
type Session struct {
	*uitest.Driver
	World *sim.World
	App   app.Root
}

// Start launches gh-review on a fresh simulated world. stateDir isolates
// read markers; it should be empty and private to this session. It knows
// it's a pretend project, as the demo does (see app.Model.Sandbox).
func Start(t uitest.TB, stateDir string) *Session {
	t.Helper()
	s := StartAsYours(t, stateDir)
	s.App.Sandbox()
	return s
}

// StartAsYours is Start, with gh-review thinking it's on your own pull
// requests.
func StartAsYours(t uitest.TB, stateDir string) *Session {
	t.Helper()
	_ = os.Setenv("GH_REVIEW_STATE_DIR", stateDir)
	_ = os.Setenv("GH_REVIEW_NO_UPDATE_CHECK", "1")
	update.SetVersion(DemoVersion)
	w := sim.NewAt(clock)
	ui.Now = func() time.Time { return w.Now } // ages stay put across runs
	updates.Pick = func(int) int { return 0 }  // the same greeting every run
	backdrop.Still = true
	feedback.SearchAfter = 0 // timers don't run here
	app.System = func() (string, string, string) { return "darwin", "arm64", "Ghostty 1.2.3" }
	gh.OpenInBrowser = func(string) error { return nil }
	ui.Clipboard = func(string) error { return nil }
	c := w.Client()
	st := store.New(c)
	root := app.Root{Model: app.New(st,
		app.Page{Title: "Updates", Emoji: "✨", Key: ui.K.App.Updates, Screen: updates.New(st)},
		app.Page{Title: "Reviews", Emoji: "👀", Key: ui.K.App.Reviews, Screen: reviews.New(st)},
		app.Page{Title: "Inbox", Emoji: "📥", Key: ui.K.App.Inbox, Screen: inbox.New(st)},
	)}
	news := whatsnew.Rehearse(nil, whatsnew.DemoReleases)
	news.Hush()
	root.WhatsNew(news)
	return &Session{Driver: uitest.NewRoot(t, root, Width, Height), World: w, App: root}
}

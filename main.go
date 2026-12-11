// gh-review — a keyboard- and mouse-driven TUI for GitHub pull request reviews.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/tristanmatthias/gh-review/internal/app"
	"github.com/tristanmatthias/gh-review/internal/feedback"
	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/github/sim"
	"github.com/tristanmatthias/gh-review/internal/inbox"
	"github.com/tristanmatthias/gh-review/internal/reviews"
	"github.com/tristanmatthias/gh-review/internal/store"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/ui/backdrop"
	"github.com/tristanmatthias/gh-review/internal/update"
	"github.com/tristanmatthias/gh-review/internal/updates"
	"github.com/tristanmatthias/gh-review/internal/whatsnew"
	"github.com/tristanmatthias/gh-review/internal/whatsnew/record"
)

const usage = `gh-review: a TUI for GitHub pull request reviews

Usage:
  gh review            open the TUI
  gh review <link>     open a pull request, or a comment, line or job on one; or owner/repo#12
  gh review update     install the latest release
  gh review version    print the version
  gh review --demo     try it on a simulated project (no login needed)

Set GH_REVIEW_NO_UPDATE_CHECK=1 to skip the update check on launch, and
GH_REVIEW_NO_NEWS=1 not to be shown new features.
`

func main() {
	defer feedback.Catch(nil)
	update.Cleanup()
	if len(os.Args) > 1 && os.Args[1] == "--demo" {
		update.SetVersion(whatsnew.Features[0].In)
		w := sim.New()
		w.Latency = 150 * time.Millisecond // enough to see loading states
		w.MergeTime = 4 * time.Second
		_ = os.Setenv("GH_REVIEW_NO_UPDATE_CHECK", "1")
		_ = os.Setenv("GH_REVIEW_STATE_DIR", filepath.Join(os.TempDir(), "gh-review-demo"))
		run(w.Client(), nil, news(whatsnew.Rehearse(record.Self, whatsnew.DemoReleases)))
		return
	}
	var start *gh.Ref
	if len(os.Args) > 1 {
		if r, ok := gh.ParseRef(os.Args[1]); ok {
			start = &r
		}
	}
	if len(os.Args) > 1 && start == nil {
		switch os.Args[1] {
		case "update", "upgrade":
			if err := update.Run(os.Stdout); err != nil {
				fmt.Fprintln(os.Stderr, "update failed:", err)
				os.Exit(1)
			}
		case "version", "--version", "-v":
			fmt.Println("gh-review", update.Version())
		case record.Command:
			record.Main(os.Args[2:])
		case "help", "--help", "-h":
			fmt.Print(usage)
		default:
			fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
			os.Exit(2)
		}
		return
	}
	client, err := gh.New()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	run(client, start, news(whatsnew.New(record.Self, update.Releases)))
}

// news is n, or with GH_REVIEW_NO_NEWS one that waits to be asked.
func news(n *whatsnew.News) *whatsnew.News {
	if os.Getenv("GH_REVIEW_NO_NEWS") != "" {
		n.Hush()
	}
	return n
}

// run opens the app, on a pull request if start names one.
func run(client *gh.Client, start *gh.Ref, news *whatsnew.News) {
	st := store.New(client)
	m := app.New(st,
		app.Page{Title: "Updates", Emoji: "✨", Key: ui.K.App.Updates, Screen: updates.New(st)},
		app.Page{Title: "Reviews", Emoji: "👀", Key: ui.K.App.Reviews, Screen: reviews.New(st)},
		app.Page{Title: "Inbox", Emoji: "📥", Key: ui.K.App.Inbox, Screen: inbox.New(st)},
	)
	m.WhatsNew(news)
	if start != nil {
		m.Open(*start)
	}
	backdrop.Live = true
	stage := backdrop.NewStage(os.Stdout)
	program := tea.NewProgram(feedback.Guard(m, m.Private), tea.WithOutput(stage), tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
		switch msg := msg.(type) {
		case tea.ColorProfileMsg:
			stage.Colors(msg.Profile == colorprofile.TrueColor)
		case tea.WindowSizeMsg:
			stage.Resize(msg.Width, msg.Height)
		}
		return app.Filter(m, msg) // the app, not the guard around it
	}))
	stage.Wake = func() { program.Send(backdrop.ChangedMsg{}) }
	if _, err := program.Run(); err != nil {
		if errors.Is(err, tea.ErrProgramPanic) {
			fmt.Fprintln(os.Stderr, "\ngh-review stopped working: sorry! Next time it starts, it'll offer to tell us what happened.")
		} else {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
	if m.Restart() { // an update was installed: carry on in the new version
		if err := update.Restart(m.Page()); err != nil {
			fmt.Fprintln(os.Stderr, "restart failed, run gh review again:", err)
			os.Exit(1)
		}
	}
}

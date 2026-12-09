// gh-review — a keyboard- and mouse-driven TUI for GitHub pull request reviews.
package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/gh-review/internal/activity"
	"github.com/tristanmatthias/gh-review/internal/app"
	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/inbox"
	"github.com/tristanmatthias/gh-review/internal/update"
)

const usage = `gh-review: a TUI for GitHub pull request reviews

Usage:
  gh review            open the TUI
  gh review update     install the latest release
  gh review version    print the version

Set GH_REVIEW_NO_UPDATE_CHECK=1 to skip the update check on launch.
`

func main() {
	update.Cleanup()
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "update", "upgrade":
			if err := update.Run(os.Stdout); err != nil {
				fmt.Fprintln(os.Stderr, "update failed:", err)
				os.Exit(1)
			}
		case "version", "--version", "-v":
			fmt.Println("gh-review", update.Version())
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
	if _, err := tea.NewProgram(app.New(client,
		app.Page{Title: "Inbox", Emoji: "📥", Key: "I", Screen: inbox.New(client)},
		app.Page{Title: "Activity", Emoji: "💬", Key: "A", Screen: activity.New(client)},
	)).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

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
)

func main() {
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

package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// Canvas is a screen's empty base layer, h lines tall, for its parts to be
// placed on.
func Canvas(h int) *lipgloss.Layer { return lipgloss.NewLayer(strings.Repeat("\n", max(0, h-1))) }

// Raw is text with no style of its own: emoji, spacing.
func Raw(text string) Seg { return S(text, lipgloss.NewStyle()) }

// Plural is "1 comment", "3 comments".
func Plural(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

// Browse opens url on github.com, toasting if it can't.
func Browse(url string) tea.Cmd {
	return func() tea.Msg {
		if err := gh.OpenInBrowser(url); err != nil {
			return ToastMsg{Text: err.Error(), Err: true}
		}
		return ToastMsg{Text: "opened in browser"}
	}
}

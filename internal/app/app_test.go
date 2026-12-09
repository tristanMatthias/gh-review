package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/tristanmatthias/gh-review/internal/activity"
	"github.com/tristanmatthias/gh-review/internal/github/githubtest"
	"github.com/tristanmatthias/gh-review/internal/inbox"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/ui/uitest"
)

// program adapts the root model to ui.Screen so uitest can drive it.
type program struct{ *Model }

func (p program) Update(msg tea.Msg) tea.Cmd { _, c := p.Model.Update(msg); return c }
func (p program) SetSize(w, h int)           { p.Model.Update(tea.WindowSizeMsg{Width: w, Height: h}) }
func (p program) View() *lipgloss.Layer      { return lipgloss.NewLayer(p.Model.View().Content) }
func (p program) Help() []ui.HelpSection     { return p.helpSections() }
func (p program) Crumb() string              { return p.top().Crumb() }
func (p program) Typing() bool               { return p.top().Typing() }

func start(t *testing.T) (*uitest.Driver, *Model) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("AppData", dir)
	t.Setenv("GH_REVIEW_NO_UPDATE_CHECK", "1")
	c, _ := githubtest.New(t)
	m := New(c,
		Page{Title: "Inbox", Emoji: "📥", Key: "I", Screen: inbox.New(c)},
		Page{Title: "Activity", Emoji: "💬", Key: "A", Screen: activity.New(c)},
	)
	return uitest.NewRoot(t, program{m}, 160, 40), m
}

func TestAppStartsOnInbox(t *testing.T) {
	d, _ := start(t)
	d.Contains("gh-review", "Inbox", "Activity", "@tristan", "PR 1", "? help")
}

func TestAppSwitchPages(t *testing.T) {
	d, m := start(t)
	d.Press("A")
	if m.page != 1 || d.Screen.Crumb() != "activity" {
		t.Fatalf("A should switch to Activity, on %q", d.Screen.Crumb())
	}
	d.Press("I")
	if m.page != 0 {
		t.Fatal("I should switch back to Inbox")
	}
}

func TestAppHelpOverlay(t *testing.T) {
	d, m := start(t)
	d.Press("?")
	if !m.help {
		t.Fatal("? should open help")
	}
	d.Contains("Keyboard shortcuts", "Everywhere", "Mouse")
	d.Press("j") // swallowed while help is open
	d.Press("esc")
	if m.help {
		t.Fatal("esc should close help")
	}
	d.Lacks("Keyboard shortcuts")
}

func TestAppOpenAndBack(t *testing.T) {
	d, m := start(t)
	d.Press("enter")
	if len(m.stack) != 2 {
		t.Fatalf("enter should push the PR, stack = %d", len(m.stack))
	}
	d.Contains("‹ back", "Conversation", "Files changed")
	d.Press("esc")
	if len(m.stack) != 1 {
		t.Fatal("esc should pop back to the inbox")
	}
	if d.Quit() {
		t.Fatal("popping a pushed screen must not quit")
	}
}

func TestAppSwitchingPageDropsPushedScreens(t *testing.T) {
	d, m := start(t)
	d.Press("enter", "A")
	if len(m.stack) != 1 || m.page != 1 {
		t.Fatalf("stack %d page %d", len(m.stack), m.page)
	}
}

func TestAppQuit(t *testing.T) {
	d, _ := start(t)
	d.Press("q")
	if !d.Quit() {
		t.Fatal("q on the inbox should quit")
	}
}

func TestAppComposerIsModal(t *testing.T) {
	d, m := start(t)
	d.Press("enter", "c") // comment on the PR
	if !m.composer.Open {
		t.Fatal("c should open the composer")
	}
	d.Type("A") // typed into the composer, not a page switch
	if m.page != 0 || !strings.Contains(d.View(), "A") {
		t.Fatal("keys should go to the composer while it is open")
	}
}

func TestAppToast(t *testing.T) {
	d, _ := start(t)
	d.Send(ui.ToastMsg{Text: "hello toast"})
	d.Contains("hello toast")
}

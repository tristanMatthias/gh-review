package app

import (
	"strings"
	"testing"

	"github.com/tristanmatthias/gh-review/internal/github/githubtest"
	"github.com/tristanmatthias/gh-review/internal/inbox"
	"github.com/tristanmatthias/gh-review/internal/reviews"
	"github.com/tristanmatthias/gh-review/internal/store"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/ui/uitest"
	"github.com/tristanmatthias/gh-review/internal/update"
)

func start(t *testing.T) (*uitest.Driver, *Model) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("AppData", dir)
	t.Setenv("GH_REVIEW_NO_UPDATE_CHECK", "1")
	c, _ := githubtest.New(t)
	st := store.New(c)
	m := New(st,
		Page{Title: "Reviews", Emoji: "👀", Key: ui.K.App.Reviews, Screen: reviews.New(st)},
		Page{Title: "Inbox", Emoji: "📥", Key: ui.K.App.Inbox, Screen: inbox.New(st)},
	)
	return uitest.NewRoot(t, Root{m}, 160, 40), m
}

func TestAppStartsOnInbox(t *testing.T) {
	d, _ := start(t)
	d.Contains("gh-review", "Reviews", "Inbox", "@tristan", "PR 1", "? help")
}

func TestAppSwitchPages(t *testing.T) {
	d, m := start(t)
	d.Press("I")
	if m.page != 1 || d.Screen.Crumb() != "inbox" {
		t.Fatalf("A should switch to Inbox, on %q", d.Screen.Crumb())
	}
	d.Press("P")
	if m.page != 0 {
		t.Fatal("I should switch back to Reviews")
	}
}

func TestAppHelpOverlay(t *testing.T) {
	d, m := start(t)
	d.Press("?")
	if !m.help.Open {
		t.Fatal("? should open help")
	}
	d.Contains("Keyboard shortcuts", "Everywhere", "Mouse")
	d.Press("j") // swallowed while help is open
	d.Press("esc")
	if m.help.Open {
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
		t.Fatal("esc should pop back to the reviews")
	}
	if d.Quit() {
		t.Fatal("popping a pushed screen must not quit")
	}
}

func TestAppSwitchingPageDropsPushedScreens(t *testing.T) {
	d, m := start(t)
	d.Press("enter", "I")
	if len(m.stack) != 1 || m.page != 1 {
		t.Fatalf("stack %d page %d", len(m.stack), m.page)
	}
}

func TestAppQuit(t *testing.T) {
	d, _ := start(t)
	d.Press("q")
	if !d.Quit() {
		t.Fatal("q on the reviews should quit")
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

// After an update, gh-review restarts on the page you were on.
func TestRestartAfterUpdate(t *testing.T) {
	_, m := start(t)
	m.switchTo(1)
	m.updateDone(updateDoneMsg{tag: "v9.9.9"})
	if !m.Restart() || m.Page() != 1 {
		t.Fatalf("restart %v on page %d", m.Restart(), m.Page())
	}
	t.Setenv(update.ResumeEnv, "1")
	_, m = start(t)
	if m.page != 1 {
		t.Errorf("should resume on page 1, on %d", m.page)
	}
	if update.ResumePage() != -1 {
		t.Error("the resume page should be forgotten once used")
	}
}

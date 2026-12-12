package e2e

import (
	"net/url"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/tristanmatthias/gh-review/internal/feedback"
	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/ui/uitest"
)

const home = feedback.Repo

// browsed is where the browser was sent, from here on.
func browsed(t *testing.T) *[]string {
	var to []string
	was := gh.OpenInBrowser
	gh.OpenInBrowser = func(u string) error { to = append(to, u); return nil }
	t.Cleanup(func() { gh.OpenInBrowser = was })
	return &to
}

// open opens the box on the cards and picks the nth kind, from 1.
func open(s *Session, n string) {
	s.Press(ui.K.App.Feedback.Press()...)
	s.Contains("What would you like to tell us?")
	s.Press(n)
}

// write fills in a bug.
func write(s *Session, title, happened, expected string) {
	open(s, "1")
	s.Type(title)
	pastTitle(s)
	s.Type(happened)
	s.Press("tab")
	s.Type(expected)
}

// pastTitle goes from the title to the first question: past what's like it,
// if anything is.
func pastTitle(s *Session) {
	s.Press("enter")
	if strings.Contains(s.View(), "Asked already?") {
		s.Press("tab")
	}
}

// box is what the feedback box shows.
func box(s *Session) string {
	s.View() // draw it
	l := s.App.Layer("feedback")
	if l == nil {
		return ""
	}
	return ansi.Strip(l.GetContent())
}

// The whole of it: write a bug, look it over, send it, and it's on GitHub,
// with nothing of yours in it.
func TestFileABug(t *testing.T) {
	s := Start(t, t.TempDir())
	to := browsed(t)
	s.Press("P", "enter") // a pull request of yours: acme/api#412
	s.Contains("Add rate limiting")
	write(s, "Refresh loses my place", "I pressed R and the diff went back to the top.", "It stays where I was.")
	s.Contains("Submit a bug", "Refresh loses my place", "☐ the pull request")

	s.Press(ui.K.Write.Send.Press()...) // look it over, as it'll look on GitHub
	s.Contains("This is what will be posted", "🐛 Refresh loses my place", "What happened?", "▸ About gh-review and where it was", "Sent from gh-review with !")
	s.Lacks("###", "<details>", "<summary>", "| Screen |", "Last keys")
	s.Press("]", "space") // what goes with it, folded away as on GitHub
	s.Contains("▾ About gh-review and where it was", "Screen", "pullrequest/conversation", "Last keys")
	s.Lacks("| Screen |")
	for _, secret := range []string{"acme", "rate limiting", "rate-limit", "412"} {
		if b := box(s); strings.Contains(strings.ToLower(b), secret) {
			t.Errorf("%q is in what will be posted:\n%s", secret, b)
		}
	}

	send := s.App.Update(uitest.Key(ui.K.Write.Send.Press()[0])) // send it: a spinner while it goes
	s.Contains("Sending…", "Refresh loses my place")
	s.Lacks("✓ filed")
	s.Run(send)
	is := s.World.IssueNumbered(home, 48)
	if is == nil {
		t.Fatalf("not filed:\n%s", s.View())
	}
	for _, want := range []string{"### What happened?\n\nI pressed R and the diff went back to the top.", "| Screen | pullrequest/conversation |", "| Last keys | `P` `enter` |"} {
		if !strings.Contains(is.Body, want) {
			t.Errorf("missing %q:\n%s", want, is.Body)
		}
	}
	for _, secret := range []string{"acme", "rate limiting", "rate-limit", "412"} {
		if strings.Contains(strings.ToLower(is.Body+is.Title), secret) {
			t.Errorf("%q was sent without being ticked:\n%s", secret, is.Body)
		}
	}
	if is.Title != "🐛 Refresh loses my place" || len(is.Labels) != 0 {
		t.Errorf("filed %q with labels %v (GitHub drops them without triage)", is.Title, is.Labels)
	}
	s.Contains("filed #48", "copy the link")
	s.Press("y")
	s.Press("o")
	if len(*to) != 1 || (*to)[0] != "https://github.com/"+home+"/issues/48" {
		t.Errorf("opened %v", *to)
	}
	if ts := s.Toasts(); !strings.Contains(strings.Join(ts, "|"), "copied link to #48") {
		t.Errorf("toasts %q", ts)
	}
	s.Press("esc")
	if s.App.Overlay() != "" {
		t.Errorf("still open: %s", s.App.Overlay())
	}
	if d, ok := feedback.Saved(); ok {
		t.Errorf("a draft is left after sending: %+v", d)
	}
}

// Ticked, the pull request goes too; and what's on screen.
func TestTickToShare(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "enter")
	write(s, "Refresh loses my place", "It jumped.", "It stays.")
	s.Press("tab") // to what goes with it
	for !strings.Contains(s.View(), "☑ the pull request") {
		s.Press("space")
		if strings.Contains(s.View(), "☐ the pull request") {
			s.Press("l")
		}
	}
	s.Press(ui.K.Write.Send.Press()...)
	s.Press(ui.K.Write.Send.Press()...)
	body := s.World.IssueNumbered(home, 48).Body
	if !strings.Contains(body, "[acme/api#412](https://github.com/acme/api/pull/412) Add rate limiting") {
		t.Errorf("the pull request isn't in it:\n%s", body)
	}
}

// Before you've finished the title, what's like it is there to 👍 or open,
// rather than filing it again.
func TestAlreadyAsked(t *testing.T) {
	s := Start(t, t.TempDir())
	to := browsed(t)
	open(s, "1")
	s.Type("The diff jumps to the top")
	s.Contains("Asked already?", "#31 Diff jumps back to the top after a refresh", "👍 3")
	s.Press("tab", "+")
	s.Contains("👍 4")
	if ups := s.World.IssueNumbered(home, 31).Reactions["THUMBS_UP"]; len(ups) != 4 {
		t.Errorf("👍 on GitHub: %v", ups)
	}
	s.Press("o")
	if len(*to) != 1 || !strings.HasSuffix((*to)[0], "/issues/31") {
		t.Errorf("opened %v", *to)
	}
	s.Press("+")
	s.Contains("👍 3")
}

// ! opens on what you can send, as cards: pick one with the keys, a
// number or the mouse, and its form opens, under a title of its own. esc
// goes back to the cards, and esc again closes the box.
func TestPickAKind(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press(ui.K.App.Feedback.Press()...)
	s.Contains("What would you like to tell us?", "🐛 Bug", "Something's broken", "💡 Idea", "❓ Question", "💬 Other")
	s.Lacks("What happened?", "Submit")
	s.Press("l", "enter")
	s.Contains("💡 Submit an idea", "What would it let you do?")
	s.Lacks("🐛 Bug", "Something's broken")
	s.Press("esc")
	s.Contains("What would you like to tell us?")
	s.Press("4")
	s.Contains("💬 Send feedback", "Tell us more")
	s.Press("esc")

	click(t, s, "❓ Question")
	s.Contains("❓ Ask a question", "What would you like to know?")
	s.Press("esc", "esc")
	if s.App.Overlay() != "" {
		t.Errorf("esc twice didn't close it: %s", s.App.Overlay())
	}
}

// click clicks on text on screen.
func click(t *testing.T, s *Session, text string) {
	t.Helper()
	for y, l := range strings.Split(ansi.Strip(s.View()), "\n") {
		if i := strings.Index(l, text); i >= 0 {
			s.Send(tea.MouseClickMsg{X: ansi.StringWidth(l[:i]) + 1, Y: y, Button: tea.MouseLeft})
			return
		}
	}
	t.Fatalf("%q isn't on screen:\n%s", text, s.View())
}

// esc keeps what you've written: open it again and it's straight back to it,
// and so it is the next time gh-review starts.
func TestDraftsAreKept(t *testing.T) {
	dir := t.TempDir()
	s := Start(t, dir)
	open(s, "2") // an idea
	s.Type("Snooze a card")
	s.Press("esc") // back to the cards
	s.Contains("What would you like to tell us?")
	s.Press("enter") // the idea's still picked, and what's written still there
	s.Contains("💡 Submit an idea", "Snooze a card")
	s.Press("esc", "esc")
	if s.App.Overlay() != "" {
		t.Fatal("esc didn't close it")
	}
	if ts := s.Toasts(); !strings.Contains(ts[len(ts)-1], "kept for later") {
		t.Errorf("toasts %q", ts)
	}
	s.Press("P", ui.K.App.Feedback.Press()[0]) // straight to it
	s.Contains("💡 Submit an idea", "Snooze a card", "What would it let you do?")
	s.Lacks("What would you like to tell us?")

	s.Press("esc", "esc")
	next := Start(t, dir) // the next run
	next.Press(ui.K.App.Feedback.Press()...)
	next.Contains("💡 Submit an idea", "Snooze a card")
}

// If GitHub won't take it, the whole error shows, and it opens on GitHub
// filled in instead.
func TestBrowserWhenRefused(t *testing.T) {
	s := Start(t, t.TempDir())
	to := browsed(t)
	open(s, "2") // an idea
	s.Type("Snooze a card")
	pastTitle(s)
	s.Type("It'd let me rest.")
	s.World.Refuse = "Resource not accessible by personal access token"
	s.Press(ui.K.Write.Send.Press()...)
	s.Press(ui.K.Write.Send.Press()...)
	s.Contains("That didn't work", "Resource not accessible by personal access token", "fill it in on GitHub")
	s.Press("b")
	if len(*to) != 1 {
		t.Fatalf("opened %v", *to)
	}
	u, _ := url.Parse((*to)[0])
	if q := u.Query(); u.Path != "/"+home+"/issues/new" || q.Get("title") != "💡 Snooze a card" || !strings.Contains(q.Get("body"), "It'd let me rest.") || q.Get("labels") != "enhancement" {
		t.Errorf("opened %s", (*to)[0])
	}
	s.Press("y")
	if ts := s.Toasts(); !strings.Contains(strings.Join(ts, "|"), "copied the error") {
		t.Errorf("toasts %q", ts)
	}
	s.Press("enter")
	s.Contains("💡 Submit an idea", "Snooze a card", "What would it let you do?")
}

// An error on screen is a bug to report: ! opens the box on it, with the
// error in what's sent.
func TestReportAnError(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P")
	s.Press(ui.K.App.GoTo.Press()...)
	s.Type("acme/web#233")
	s.Press("enter", "M")
	s.World.Refuse = "Merging is blocked: the base branch requires signed commits"
	s.Press("ctrl+s")
	s.Contains("That didn't work", "report it")
	s.Press(ui.K.App.Feedback.Press()...)
	if s.App.Overlay() != "feedback" {
		t.Fatalf("! didn't open the box: %s", s.App.Overlay())
	}
	s.Contains("🐛 Submit a bug", "☑ the last error") // straight to it, no cards
	s.Lacks("What would you like to tell us?")
	s.Type("Can't merge")
	pastTitle(s)
	s.Type("It said no.")
	s.Press("tab")
	s.Type("It merges.")
	s.Press(ui.K.Write.Send.Press()...)
	if strings.Contains(box(s), "requires signed commits") {
		t.Error("what goes with it isn't folded away")
	}
	click(t, s, "About gh-review and where it was")
	if b := box(s); !strings.Contains(b, "Last error") || !strings.Contains(b, "requires signed commits") {
		t.Errorf("the error isn't in what's sent:\n%s", b)
	}
}

// After a crash, the next time it starts it offers to tell us, with what
// it panicked with and where.
func TestOfferAfterACrash(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GH_REVIEW_STATE_DIR", dir)
	func() {
		defer func() { _ = recover() }()
		defer feedback.Catch(func() []string { return []string{"acme/api"} })
		panic("index out of range [7] with length 3 on acme/api")
	}()
	s := Start(t, dir)
	s.Contains("gh-review stopped working last time")
	s.Press("y")
	s.Contains("🐛 Submit a bug", "It crashed: index out of range [7]", "☑ the crash")
	s.Type("I opened a pull request.") // the title's there: it starts on what happened
	s.Press("tab")
	s.Type("It opens.")
	s.Press(ui.K.Write.Send.Press()...)
	s.Contains("This is what will be posted")
	s.Press(ui.K.Write.Send.Press()...)
	is := s.World.IssueNumbered(home, 48)
	if is == nil || !strings.Contains(is.Body, "**Crash**") || !strings.Contains(is.Body, "panic: index out of range [7] with length 3 on ‹hidden›") ||
		!strings.Contains(is.Body, "e2e.TestOfferAfterACrash") || strings.Contains(is.Body, "acme") {
		t.Errorf("filed %+v", is)
	}

	again := Start(t, dir)
	again.Lacks("stopped working last time")
}

// The keys you press go with a bug, but never what you type.
func TestKeysNotText(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "/")
	s.Type("secret words")
	s.Press("esc", "j", "j")
	s.Press(ui.K.App.Feedback.Press()...)
	if got := strings.Join(s.App.Box().Draft().About.Keys, " "); got != "P / j j" {
		t.Errorf("keys %q", got)
	}
}

// What happens on what you've filed shows in Updates, like the rest: a
// reply, a label, closing it. ⏎ reads it on GitHub.
func TestHearBack(t *testing.T) {
	s := Start(t, t.TempDir())
	to := browsed(t)
	write(s, "Refresh loses my place", "It jumped.", "It stays.")
	s.Press(ui.K.Write.Send.Press()...)
	s.Press(ui.K.Write.Send.Press()...)
	s.Press("esc")
	s.Lacks("YOUR FEEDBACK")

	s.World.Happen(home, 48, "tristanMatthias", "IssueComment", "Thanks! Fixed in the next one.\nMore here.")
	s.Press(ui.K.List.Refresh.Press()...)
	s.Contains("YOUR FEEDBACK", "Refresh loses my place", home+"#48", "tristanMatthias replied", "Thanks! Fixed in the next one.")
	s.Lacks("More here.")
	s.Press("enter")
	if len(*to) != 1 || !strings.HasPrefix((*to)[0], "https://github.com/"+home+"/issues/48") {
		t.Errorf("opened %v", *to)
	}

	s.World.Happen(home, 48, "alex", "IssueComment", "It does, thanks.") // you answered: dealt with
	s.Press(ui.K.List.Refresh.Press()...)
	s.Lacks("YOUR FEEDBACK")

	s.World.Happen(home, 48, "tristanMatthias", "ClosedEvent", "COMPLETED")
	s.Press(ui.K.List.Refresh.Press()...)
	s.Contains("tristanMatthias closed it: done")
}

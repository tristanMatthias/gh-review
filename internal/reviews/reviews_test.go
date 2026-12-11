package reviews

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/github/githubtest"
	"github.com/tristanmatthias/gh-review/internal/store"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/ui/uitest"
)

func open(t *testing.T) (*uitest.Driver, *githubtest.Server) {
	t.Helper()
	c, f := githubtest.New(t)
	return uitest.New(t, hosted(c), 140, 30), f
}

func TestInboxMineTab(t *testing.T) {
	d, _ := open(t)
	d.Contains("Mine 2", "Review requested 1", "Involved 1", "All 3",
		"PR 1", "✓ passing", "PR 2", "· no checks", "● 1/2", "+10 -2")
	d.Lacks("PR 3") // not authored by the viewer
}

func TestInboxTabs(t *testing.T) {
	d, _ := open(t)
	d.Press("2")
	d.Contains("PR 3")
	d.Lacks("PR 1")

	d.Press("5")
	d.Contains("PR 1", "PR 2", "PR 3")

	d.Press("tab") // wraps around to Mine
	d.Lacks("PR 3")
	d.Press("shift+tab")
	d.Contains("PR 3")

	d.Send(ui.ClickMsg{Kind: "tab", Index: 2}) // Involved
	d.Contains("PR 2")
	d.Lacks("PR 1", "PR 3")
}

func TestInboxFilter(t *testing.T) {
	d, _ := open(t)
	d.Press("5", "/")
	if !d.Screen.Typing() {
		t.Fatal("/ should focus the filter")
	}
	d.Type("PR 3")
	d.Contains("PR 3")
	d.Lacks("PR 1", "PR 2")

	d.Press("enter")
	if d.Screen.Typing() {
		t.Fatal("enter should leave the filter")
	}
	d.Contains("PR 3") // still applied

	d.Press("esc")
	d.Contains("PR 1", "PR 2", "PR 3")
}

func TestInboxFilterNoMatch(t *testing.T) {
	d, _ := open(t)
	d.Press("/")
	d.Type("zzz")
	d.Contains("nothing here")
}

func TestInboxOpenPushesPR(t *testing.T) {
	d, _ := open(t)
	d.Press("j", "enter")
	s := d.Pushed()
	if s == nil {
		t.Fatal("enter should push the pull request screen")
	}
	if !strings.Contains(s.Crumb(), "2") {
		t.Errorf("opened %q, want PR 2 (the second row)", s.Crumb())
	}
}

func TestInboxQuit(t *testing.T) {
	d, _ := open(t)
	d.Press("q")
	if len(d.Emitted) == 0 {
		t.Fatal("q should quit")
	}
	if _, ok := d.Emitted[len(d.Emitted)-1].(tea.QuitMsg); !ok {
		t.Errorf("last message = %T, want tea.QuitMsg", d.Emitted[len(d.Emitted)-1])
	}
}

func TestInboxError(t *testing.T) {
	c, f := githubtest.New(t)
	for _, r := range []string{"author", "review-requested", "involves"} {
		f.Fail[r] = 500
	}
	d := uitest.New(t, hosted(c), 140, 30)
	d.Contains("✗")

	clear(f.Fail) // the next refresh succeeds
	d.Press("R")
	d.Contains("PR 1")
	d.Lacks("✗")
}

func TestInboxHelp(t *testing.T) {
	d, _ := open(t)
	var keys []string
	for _, s := range d.Screen.Help() {
		for _, it := range s.Items {
			keys = append(keys, it.Key)
		}
	}
	if got := strings.Join(keys, " "); !strings.Contains(got, "⏎") || !strings.Contains(got, "/") {
		t.Errorf("help keys = %s", got)
	}
}

func hosted(c *gh.Client) ui.Screen {
	st := store.New(c)
	return store.Host{Screen: New(st), Store: st}
}

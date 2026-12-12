package feedback

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// where is somewhere private: a pull request on a repository nobody else
// should hear of, with its name in the error and all over the screen.
func where() Snapshot {
	home, _ := os.UserHomeDir()
	return Snapshot{
		Version: "v0.13.3", Newer: "v0.14.0", OS: "darwin", Arch: "arm64",
		Terminal: "Ghostty", Width: 120, Height: 40, Colors: "TrueColor",
		Route: "pullrequest/diff", Background: "ocean",
		PR:     &PR{Repo: "megacorp/stealth", Number: 412, Title: "Launch Project Falcon", URL: "https://github.com/megacorp/stealth/pull/412"},
		Screen: "megacorp/stealth#412 Launch Project Falcon\n  falcon-launch → main",
		Error: "could not resolve megacorp/stealth#412 (Launch Project Falcon) at https://github.com/megacorp/stealth/pull/412\n" +
			"  at " + filepath.Join(home, "work", "falcon", "secret.go") + ":12",
		Keys:    []string{"j", "j", "enter", "M"},
		Private: []string{"megacorp/stealth", "Launch Project Falcon", "falcon-launch"},
	}
}

// secrets are what mustn't be in an issue unless they're ticked.
var secrets = []string{"megacorp", "stealth", "Falcon", "falcon", "412", "work"}

func draft(kind string) Draft {
	return Draft{Kind: kind, Title: "It went wrong", Answers: map[string]string{"happened": "This.", "expected": "That.", "lets": "Go faster."}, About: where()}
}

// With nothing ticked, nothing of yours is sent, whatever the kind and
// whatever's unticked of what goes by itself.
func TestNothingOfYoursUnlessTicked(t *testing.T) {
	for _, k := range Kinds {
		d := draft(k.ID)
		var usually []string
		for _, f := range d.Choosable() {
			if f.Share == Usually {
				usually = append(usually, f.ID)
			}
		}
		for mask := range 1 << len(usually) { // every way of ticking them
			d.Shared = map[string]bool{}
			for i, id := range usually {
				d.Shared[id] = mask&(1<<i) != 0
			}
			in := d.Issue()
			for _, s := range secrets {
				if strings.Contains(in.Title+in.Body, s) {
					t.Fatalf("%s %v: %q is in it:\n%s", k.ID, d.Shared, s, in.Body)
				}
			}
		}
	}
}

func TestWhatsSent(t *testing.T) {
	d := draft(Bug)
	body := d.Issue().Body
	for _, want := range []string{
		"### What happened?\n\nThis.", "### What did you expect?\n\nThat.",
		"<details>", "| Version | v0.13.3 (v0.14.0 is out) |", "| System | darwin/arm64 |",
		"| Terminal | Ghostty, 120×40, TrueColor |", "| Screen | pullrequest/diff |", "| Background | ocean |",
		"| Last keys | `j` `j` `enter` `M` |", "**Last error**", "could not resolve " + Hidden + " (" + Hidden + ")", "at …/secret.go:12", "</details>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q:\n%s", want, body)
		}
	}
	for _, not := range []string{"Pull request", "What was on screen"} {
		if strings.Contains(body, not) {
			t.Errorf("%q is sent without being ticked", not)
		}
	}

	idea := draft("idea").Issue()
	if strings.Contains(idea.Body, "Last error") || strings.Contains(idea.Body, "Last keys") {
		t.Errorf("an idea comes with a bug's facts:\n%s", idea.Body)
	}
	if idea.Title != "💡 It went wrong" || len(idea.Labels) != 1 || idea.Labels[0] != "enhancement" {
		t.Errorf("idea: %q %v", idea.Title, idea.Labels)
	}
	if other := draft("other").Issue(); len(other.Labels) != 0 || other.Title != "💬 It went wrong" {
		t.Errorf("other: %q %v", other.Title, other.Labels)
	}

	d.Shared = map[string]bool{"pr": true, "screen": true, "error": false, "keys": false}
	body = d.Issue().Body
	for _, want := range []string{"| Pull request | [megacorp/stealth#412](https://github.com/megacorp/stealth/pull/412) Launch Project Falcon |",
		"**What was on screen**\n\n```text\nmegacorp/stealth#412 Launch Project Falcon"} {
		if !strings.Contains(body, want) {
			t.Errorf("ticked, but missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Last error") || strings.Contains(body, "Last keys") {
		t.Errorf("unticked, but sent:\n%s", body)
	}
}

func TestRedact(t *testing.T) {
	home, _ := os.UserHomeDir()
	for in, want := range map[string]string{
		"failed on acme/api#12":                                                       "failed on " + Hidden,
		"see https://github.com/acme/api/pull/3, it's broken":                         "see " + Hidden + ", it's broken",
		"as in https://github.com/tristanMatthias/gh-review/issues/9":                 "as in https://github.com/tristanMatthias/gh-review/issues/9",
		"open " + home + "/code/acme/x.go: denied":                                    "open …/x.go: denied",
		"\t/Users/someone/go/pkg/mod/charm.land/bubbletea/v2@v2.2.0/tea.go:800 +0x1d": "\t…/tea.go:800 +0x1d",
		"github.com/tristanmatthias/gh-review/internal/app.(*Model).Update(...)":      "github.com/tristanmatthias/gh-review/internal/app.(*Model).Update(...)",
		"index out of range [3] with length 3":                                        "index out of range [3] with length 3",
		"the ACME/Rocket repo said no to Big Launch":                                  "the " + Hidden + " repo said no to " + Hidden,
		"no such file /a/b": "no such file /a/b",
	} {
		if got := Redact(in, []string{"acme/rocket", "Big Launch", "ab"}); got != want {
			t.Errorf("Redact(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestFenceAndCell(t *testing.T) {
	if got := fence("a ``` b"); !strings.HasPrefix(got, "````text\n") || !strings.HasSuffix(got, "\n````") {
		t.Errorf("fence %q", got)
	}
	if got := cell("a | b\nc"); got != `a \| b c` {
		t.Errorf("cell %q", got)
	}
}

func TestMissing(t *testing.T) {
	d := Draft{Kind: "idea"}
	if err := d.Missing(); err == nil || !strings.Contains(err.Error(), "title") {
		t.Errorf("no title: %v", err)
	}
	d.Title = "Snooze"
	if err := d.Missing(); err == nil || !strings.Contains(err.Error(), "What would it let you do?") {
		t.Errorf("no answer: %v", err)
	}
	d.Answers = map[string]string{"lets": "Rest."}
	if err := d.Missing(); err != nil { // "how" is optional
		t.Errorf("ready, but %v", err)
	}
}

func TestNewIssueURL(t *testing.T) {
	short := draft(Bug).Issue()
	link, cut := NewIssueURL(short)
	u, err := url.Parse(link)
	if err != nil || cut || u.Host != "github.com" || u.Path != "/"+Repo+"/issues/new" {
		t.Fatalf("%v %v %s", err, cut, link)
	}
	if q := u.Query(); q.Get("title") != short.Title || q.Get("body") != short.Body || q.Get("labels") != "bug" {
		t.Errorf("filled in wrong: %v", q)
	}

	long := short
	long.Body = strings.Repeat("ünïcødé & spaces ", 2000)
	link, cut = NewIssueURL(long)
	u, _ = url.Parse(link)
	body := u.Query().Get("body")
	switch {
	case !cut || len(link) > longestURL:
		t.Errorf("cut %v, %d long", cut, len(link))
	case !strings.HasSuffix(body, cutShort) || !strings.HasPrefix(long.Body, strings.TrimSuffix(body, cutShort)):
		t.Errorf("not the start of it: %q", body[:40])
	case !utf8.ValidString(body):
		t.Error("cut in the middle of a letter")
	case len(link) < longestURL-200:
		t.Errorf("only %d of %d used", len(link), longestURL)
	}
}

func TestDraftsAreKept(t *testing.T) {
	t.Setenv("GH_REVIEW_STATE_DIR", t.TempDir())
	if _, ok := Saved(); ok {
		t.Fatal("a draft from nowhere")
	}
	d := draft("idea")
	d.Shared = map[string]bool{"pr": true}
	d.Save()
	got, ok := Saved()
	if !ok || got.Title != d.Title || got.Answers["lets"] != "Go faster." || !got.Shared["pr"] || got.About.PR.Number != 412 {
		t.Fatalf("kept %+v", got)
	}
	Draft{Kind: "idea", About: where()}.Save()
	if _, ok := Saved(); ok {
		t.Fatal("an empty draft is kept")
	}
}

// A panic is noted down, with nothing of yours in it, and carries on; it's
// offered once.
func TestCatch(t *testing.T) {
	t.Setenv("GH_REVIEW_STATE_DIR", t.TempDir())
	func() {
		defer func() {
			if r := recover(); r == nil || r.(error).Error() != "boom on acme/rocket" {
				t.Errorf("the panic didn't carry on: %v", r)
			}
		}()
		defer Catch(func() []string { return []string{"acme/rocket"} })
		panic(errors.New("boom on acme/rocket"))
	}()
	c, ok := LastCrash()
	if !ok || c.Value != "boom on "+Hidden || !strings.Contains(c.Stack, "TestCatch") || strings.Contains(c.Stack, "acme") {
		t.Fatalf("noted %+v", c)
	}
	if _, again := LastCrash(); again {
		t.Error("offered twice")
	}
}

// A crash anywhere in the program, a command it started included, is noted.
func TestGuard(t *testing.T) {
	t.Setenv("GH_REVIEW_STATE_DIR", t.TempDir())
	g := Guard(boom{}, nil)
	_, cmd := g.Update(nil)
	batch := cmd().(tea.BatchMsg)
	func() {
		defer func() { _ = recover() }()
		batch[0]()
	}()
	if c, ok := LastCrash(); !ok || c.Value != "in a command" {
		t.Fatalf("noted %+v", c)
	}
}

type boom struct{}

func (boom) Init() tea.Cmd { return nil }
func (boom) Update(tea.Msg) (tea.Model, tea.Cmd) {
	return boom{}, tea.Batch(func() tea.Msg { panic("in a command") }, func() tea.Msg { return nil })
}
func (boom) View() tea.View { return tea.NewView("") }

// Every kind says what it's for and what the box is called while you write
// one, and they're all different.
func TestKindsSayWhatTheyAre(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range Kinds {
		for _, s := range []string{k.ID, k.Icon, k.Name, k.For, k.Heading, k.Title} {
			if strings.TrimSpace(s) == "" || seen[s] {
				t.Errorf("%s: %q is empty, or another kind's", k.ID, s)
			}
			seen[s] = true
		}
	}
}

// The cards go four across where there's room, two on 80 columns; they
// lose their padding before they go off a short screen; and a click on one
// picks it, anywhere on it but nowhere between.
func TestCards(t *testing.T) {
	t.Setenv("GH_REVIEW_STATE_DIR", t.TempDir())
	for _, c := range []struct{ w, h, cols, pad int }{{150, 40, 4, 1}, {80, 24, 2, 1}, {80, 20, 2, 0}, {50, 40, 1, 1}} {
		b := New(nil)
		b.SetSize(c.w, c.h)
		b.Show(Snapshot{})
		g := b.grid()
		if g.cols != c.cols || g.pad != c.pad {
			t.Errorf("%d×%d: %d across, padded %d", c.w, c.h, g.cols, g.pad)
		}
		if h := strings.Count(b.View(), "\n") + 1; h > c.h-1 {
			t.Errorf("%d×%d: %d lines high", c.w, c.h, h)
		}
	}

	b := New(nil)
	b.SetSize(80, 24)
	b.Show(Snapshot{})
	g := b.grid()
	if b.Click(cardsLeft+g.w, cardsTop) != nil || b.step != choosing { // the gap between
		t.Fatal("a click between the cards picked one")
	}
	b.Click(cardsLeft+g.w+cardGapX+g.w-1, cardsTop+g.h+cardGapY+g.h-1) // the far corner of the last
	if b.step != writing || b.draft.Kind != Kinds[3].ID {
		t.Errorf("picked %q at step %d", b.draft.Kind, b.step)
	}
}

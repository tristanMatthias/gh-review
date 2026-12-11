package ui

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const testRepo = "https://github.com/acme/api"

// plain is lines as they read, without styles or padding.
func plain(lines []string) string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimRight(ansi.Strip(l), " ")
	}
	return strings.Join(out, "\n")
}

// What people write in pull requests, as it should read in the terminal.
func TestMarkdown(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"headings", "# One\n## Two\n### Three", "One ━━━━━━━━━━━━━━━━━━━━━━━━━━\n\nTwo ──────────────────────────\n\nThree"},
		{"code", "## Why\n\n**so**\n\n```go\nx := 1\n```", "Why ──────────────────────────\n\nso\n\n x := 1                    go"},
		{"code with no language", "```\nx\n```", " x"},
		{"long code carries on", "```\n" + strings.Repeat("a", 30) + "\n```", " " + strings.Repeat("a", 28) + "\n aa"},
		{"Windows line endings", "a\r\n\r\n- b\r\n- c\r\n", "a\n\n• b\n• c"},
		{"a new line is a new line", "a\nb", "a\nb"},
		{"wraps between words", "one two three four five six seven", "one two three four five six\nseven"},
		{"breaks a long word", strings.Repeat("a", 40), strings.Repeat("a", 30) + "\n" + strings.Repeat("a", 10)},
		{"wide characters", strings.Repeat("語", 20), strings.Repeat("語", 15) + "\n" + strings.Repeat("語", 5)},
		{"tabs in code line up", "```\n\tx\n```", "     x"},
		{"nested lists", "- a\n  - b\n    - c\n1. x\n2. y", "• a\n  ◦ b\n    ▪ c\n\n1. x\n2. y"},
		{"tasks, and how many are done", "- [x] a\n- [ ] b", "████████░░░░░░░░  1 of 2 done\n☑ a\n☐ b"},
		{"one task has no bar", "- [ ] b", "☐ b"},
		{"hidden comments", "<!-- fill me in -->\nhi", "hi"},
		{"nothing to see", "<!-- fill me in -->", ""},
		{"HTML breaks", "a<br>b<br/>", "a\nb"},
		{"HTML in code stays", "`<br>` and\n```\n<br>\n```", "<br> and\n\n <br>"},
		{"HTML blocks", "<p align=\"center\">\n  <b>Hi</b> &amp;\n  <a href=\"https://e.com\">there</a>\n</p>\n<ul><li>a</li><li>b</li></ul>", "Hi & there\n\n• a\n• b"},
		{"details", "<details>\n<summary>Log</summary>\n\nhi\n\n</details>\n\nbye", "▾ Log\n\n  hi\n\nbye"},
		{"details in code stays", "```\n<details>\n```", " <details>"},
		{"alerts", "> [!WARNING]\n> Careful", "▌ ⚠ Warning\n▌ Careful"},
		{"quotes", "> a\n> b", "│ a\n│ b"},
		{"images", `<img width="9" alt="Shot" src="https://e.com/a" />`, "🖼 Shot"},
		{"emoji", ":tada:", "🎉"},
		{"escapes and entities", `\*a\* &lt;b&gt;`, "*a* <b>"},
		{"links read as their text", "[docs](https://e.com/x) https://e.com/y", "docs e.com/y"},
		{"GitHub's links are short", testRepo + "/pull/12 https://github.com/o/r/issues/3#issuecomment-1", "#12 o/r#3 (comment)"},
		{"a link defined in another section", "[a]\n\n<details>\n\nx\n\n</details>\n\n[a]: https://e.com", "a\n\n▾ Details\n\n  x"},
		{"tables", "|a|b|\n|-|-:|\n|x<br>y|2|", "a │ b\n──┼──\nx │ 2\ny │"},
		{"a suggestion", "```suggestion\nnew()\n```", " ± Suggested change\n - old()\n + new()"},
		{"nobody moves the cursor", "a\x1b[2Jb &#27;[2J", "a[2Jb [2J"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := Markdown{Repo: testRepo, Path: "a.go", Was: []string{"old()"}}.Lines(tc.src, 30)
			for i, l := range lines {
				if w := ansi.StringWidth(l); w != 30 {
					t.Errorf("line %d is %d wide", i, w)
				}
			}
			if got := plain(lines); got != tc.want {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// Links go where GitHub's would, and nowhere else.
func TestMarkdownLinks(t *testing.T) {
	for src, want := range map[string]string{
		"see #12.":                         testRepo + "/issues/12",
		"o/r#3":                            "https://github.com/o/r/issues/3",
		"thanks @mira!":                    "https://github.com/mira",
		"@acme/core":                       "https://github.com/orgs/acme/teams/core",
		"fixed in 8bb2196":                 testRepo + "/commit/8bb2196",
		"[guide](docs/a.md)":               testRepo + "/blob/HEAD/docs/a.md",
		"mail bob@example.com":             "mailto:bob@example.com",
		"<a href='https://e.com/'>x</a>":   "https://e.com/",
		"[x](javascript:alert)":            "",
		"[x](file:///etc/passwd)":          "",
		"`#12`":                            "",
		"1234567 and defaced and a#1 in x": "",
	} {
		got := ""
		out := strings.Join(Markdown{Repo: testRepo}.Lines(src, 60), "\n")
		if _, after, ok := strings.Cut(out, "\x1b]8;;"); ok {
			got = after[:strings.IndexAny(after, "\x07\x1b")]
		}
		if got != want {
			t.Errorf("%q links to %q, want %q", src, got, want)
		}
	}
}

// Code is coloured by its language, under any of the names it goes by.
func TestMarkdownHighlightsCode(t *testing.T) {
	keyword := strings.Split(FgS(Magenta).Background(BgRaised).Render("@"), "@")[0]
	for name, code := range map[string]string{
		"go": "func f() {}", "ts": "const a = 1", "tsx": "const a = 1", "js": "const a = 1", "python": "def f(): pass", "py": "def f(): pass",
		"rust": "fn f() {}", "rs": "fn f() {}", "java": "class A {}", "sql": "SELECT 1", "bash": "if true; then x; fi", "sh": "if true; then x; fi", "Go": "func f() {}",
	} {
		out := strings.Join(Markdown{}.Lines("```"+name+"\n"+code+"\n```", 60), "\n")
		if !strings.Contains(out, keyword) {
			t.Errorf("%s: no keyword coloured: %q", name, out)
		}
	}
}

func TestSetTask(t *testing.T) {
	src := "Hi\r\n- [ ] one\r\n- [x] two\r\n> 1. [ ] three\r\n\r\n```\r\n- [ ] one\r\n```"
	tick := func(src string, p MarkdownPart, on bool) string { s, _ := SetTask(src, p, on); return s }
	parts := Markdown{Folds: Folds{}}.Render(src, 60).Parts
	if len(parts) != 3 || parts[2].Label != "three" || !parts[1].On {
		t.Fatalf("parts = %+v", parts)
	}
	if got, want := tick(src, parts[0], true), strings.Replace(src, "[ ] one", "[x] one", 1); got != want {
		t.Errorf("got %q", got)
	}
	if got, want := tick(src, parts[1], false), strings.Replace(src, "[x] two", "[ ] two", 1); got != want {
		t.Errorf("got %q", got)
	}
	// someone added a line above it since
	if got, want := tick("New\n"+src, parts[2], true), "New\n"+strings.Replace(src, "[ ] three", "[x] three", 1); got != want {
		t.Errorf("got %q", got)
	}
	if _, ok := SetTask("- [ ] four", parts[0], true); ok {
		t.Error("ticked another task")
	}
}

// Sections fold, tasks tick, wherever they're nested.
func TestMarkdownView(t *testing.T) {
	var ticked string
	v := &MarkdownView{Text: "- [ ] a\n\n<details><summary>More <b>on</b> it</summary>\n\n- [ ] b\n\n</details>",
		Tick: func(p MarkdownPart, on bool) tea.Cmd { ticked = p.Label; return nil }}
	var p MarkdownPager
	p.Resize(20)
	draw := func() string { l := v.Lines(40); p.SetTexts(l, []PlacedText{{View: v}}); return plain(l) }
	if got := draw(); strings.Contains(got, "☐ b") || !strings.Contains(got, "▸ More on it") {
		t.Fatalf("should start folded:\n%s", got)
	}
	p.Step(1)
	p.Step(1)
	p.Act()
	if got := draw(); !strings.Contains(got, "▾ More on it") || !strings.Contains(got, "☐ b") {
		t.Fatalf("didn't open:\n%s", got)
	}
	p.Step(1)
	p.Act()
	if ticked != "b" {
		t.Errorf("ticked %q", ticked)
	}
	v.Tick = nil
	draw()
	if n := len(v.Parts()); n != 1 {
		t.Errorf("%d parts when tasks can't be ticked, want the section alone", n)
	}
}

// A comment can be 64k of anything, and mustn't hold up the app.
func TestMarkdownIsQuick(t *testing.T) {
	for name, src := range map[string]string{
		"a word": strings.Repeat("a", 65000), "quotes": strings.Repeat(">", 5000) + "a", "lists": strings.Repeat("- ", 3000) + "a",
		"details": strings.Repeat("<details>\n", 5000), "a cell": "|a|\n|-|\n|" + strings.Repeat("ab ", 20000) + "|",
	} {
		start := time.Now()
		Markdown{}.Render(src, 80)
		// about 0.1s, but CI's machines with -race and coverage take 40 times
		// that; something that grows with the square of the length takes minutes
		if d := time.Since(start); d > 15*time.Second {
			t.Errorf("%s took %s", name, d)
		}
	}
}

// Whatever it's given, it draws something that fits.
func FuzzMarkdown(f *testing.F) {
	for _, s := range []string{"# a\n- [ ] b\n> c", "<details>\n<summary>a", "</details><details><details>", "|a|\n|-|\n|b|c|", "[a]: b\n[a][a]", "```\n~~~\n```", "[^1]\n\n[^1]: x", "> [!NOTE]"} {
		f.Add(s, 20)
	}
	if b, err := os.ReadFile("../../README.md"); err == nil {
		f.Add(string(b), 80)
	}
	f.Fuzz(func(t *testing.T, src string, w int) {
		w = 12 + max(0, w)%100
		r := Markdown{Repo: testRepo, Folds: Folds{}}.Render(src, w)
		for _, l := range r.Lines {
			if strings.Contains(l, "\n") || ansi.StringWidth(l) != w {
				t.Fatalf("%q at %d: %q is %d wide", src, w, l, ansi.StringWidth(l))
			}
		}
		for _, p := range r.Parts {
			if _, ok := SetTask(src, p, true); p.Task && !ok {
				t.Fatalf("%q: can't set %+v", src, p)
			}
		}
	})
}

package ui

import (
	"strings"
	"testing"

	xansi "github.com/charmbracelet/x/ansi"
)

// What people write in pull requests, as it should read in the terminal.
func TestMarkdownLines(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"a code block doesn't leave the rest raw", "## Why\n\n**so**\n\n```go\nx := 1\n```", "## Why\n\nso\n\n  x := 1"},
		{"Windows line endings", "a\r\n\r\n- b\r\n- c\r\n", "a\n\n• b\n• c"},
		{"a new line is a new line", "a\nb", "a\nb"},
		{"tabs in code line up", "```\n\tx\n```", "      x"},
		{"hidden comments", "<!-- fill me in -->\nhi", "hi"},
		{"nothing to see", "<!-- fill me in -->", ""},
		{"HTML breaks", "a<br>b<br/>", "a\nb"},
		{"HTML in code stays", "`<br>` and\n```\n<br>\n```", "<br> and\n\n  <br>"},
		{"details", "<details>\n<summary>Log</summary>\n\nhi\n\n</details>", "▾ Log\n\nhi"},
		{"alerts", "> [!WARNING]\n> Careful", "│ ⚠ Warning\n│ Careful"},
		{"images", `<img width="9" alt="Shot" src="https://e.com/a" />`, "🖼 Shot → https://e.com/a"},
		{"emoji", ":tada:", "🎉"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := MarkdownLines(tc.src, 60)
			for i, l := range lines {
				if w := xansi.StringWidth(l); w > 60 {
					t.Errorf("line %d is %d wide", i, w)
				}
				lines[i] = strings.TrimRight(xansi.Strip(l), " ")
			}
			if got := strings.Join(lines, "\n"); strings.TrimSpace(got) != strings.TrimSpace(tc.want) {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

func TestMarkdownTableKeepsItsRows(t *testing.T) {
	out := xansi.Strip(Markdown("|a|b|\n|-|-|\n|x<br>y|2|", 60))
	if !strings.Contains(out, "x y") {
		t.Errorf("a <br> in a cell broke the table:\n%s", out)
	}
}

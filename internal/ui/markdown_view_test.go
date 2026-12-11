package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// What's selected and open stays so when someone adds lines above it.
func TestMarkdownViewFollowsItsLines(t *testing.T) {
	v := &MarkdownView{Text: "one\n- [ ] a\n- [ ] b\n\n<details><summary>More</summary>\n\ninside\n\n</details>", Tick: func(MarkdownPart, bool) tea.Cmd { return nil }}
	v.Lines(60)
	v.Focus = v.Parts()[1].Src
	v.Act(v.Parts()[2])
	if got := strings.Join(v.Lines(60), "\n"); !strings.Contains(got, "inside") {
		t.Fatalf("not open:\n%s", got)
	}
	v.Text = "new\n- [ ] z\n" + v.Text
	got := strings.Join(v.Lines(60), "\n")
	if p := v.Parts()[2]; p.Label != "b" || v.Focus != p.Src {
		t.Errorf("selected line %d, want b's: %+v", v.Focus, v.Parts())
	}
	if !strings.Contains(got, "inside") {
		t.Errorf("the section closed:\n%s", got)
	}
}

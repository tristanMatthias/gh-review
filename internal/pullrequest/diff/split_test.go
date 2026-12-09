package diff

import (
	"testing"

	"github.com/bluekeyes/go-gitdiff/gitdiff"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

func TestPairs(t *testing.T) {
	frag := &gitdiff.TextFragment{Lines: []gitdiff.Line{
		{Op: gitdiff.OpContext, Line: "a"},
		{Op: gitdiff.OpDelete, Line: "b"},
		{Op: gitdiff.OpDelete, Line: "c"},
		{Op: gitdiff.OpAdd, Line: "B"},
		{Op: gitdiff.OpContext, Line: "d"},
		{Op: gitdiff.OpAdd, Line: "e"},
	}}
	code := make([]ui.Line, len(frag.Lines))
	for i, l := range frag.Lines {
		code[i] = ui.L(ui.S(l.Line, ui.Plain))
	}
	got := pairs(frag, code, 10, 20)
	want := []struct {
		old, new int
		l, r     string
	}{
		{10, 20, "a", "a"}, {11, 21, "b", "B"}, {12, 0, "c", ""}, {13, 22, "d", "d"}, {0, 23, "", "e"},
	}
	if len(got) != len(want) {
		t.Fatalf("%d rows, want %d", len(got), len(want))
	}
	for i, w := range want {
		g := got[i]
		if g.old != w.old || g.new != w.new || g.lcode.Text() != w.l || g.code.Text() != w.r {
			t.Errorf("row %d = %d|%d %q|%q, want %+v", i, g.old, g.new, g.lcode.Text(), g.code.Text(), w)
		}
	}
	if !got[1].changed() || got[0].changed() || !got[4].changed() {
		t.Error("changed() wrong for pairs")
	}
}

package whatsnew

import (
	"testing"

	"github.com/tristanmatthias/gh-review/internal/update"
)

func TestRest(t *testing.T) {
	notes := ClipsStart + "\n## Reviewers\n![](x.gif)\n" + ClipsEnd + "\n\n### 🚀 Features\n\n- **pullrequest:** Reviewers (#48)\n\n### 🐛 Fixes\n\n- One (#4)\n- Two (#480)\n"
	got := rest(notes, []Feature{{PR: 48}})
	if want := "### 🐛 Fixes\n\n- One (#4)\n- Two (#480)"; got != want {
		t.Errorf("%q", got)
	}
	if rest("### 🚀 Features\n\n- Reviewers (#48)", []Feature{{PR: 48}}) != "" {
		t.Error("a heading with nothing under it")
	}
	if got := rest("- Updates (#2) (#2)", nil); got != "- Updates (#2)" {
		t.Errorf("%q", got)
	}
}

// One kind of change is the page's title, not a heading under another.
func TestReleaseOfOneKind(t *testing.T) {
	n := Rehearse(nil, nil)
	s := n.release(update.Release{Tag: "v0.6.1", Notes: "### 🐛 Fixes\n\n- One (#4)\n"}, 70)
	if len(s) != 1 || s[0].Title != "Fixes" || s[0].Icon != "🐛" || s[0].Text != "- One (#4)" {
		t.Errorf("%+v", s)
	}
	s = n.release(update.Release{Tag: "v0.6.1", Notes: "### 🐛 Fixes\n\n- One (#4)\n\n### 📚 Docs\n\n- Two (#5)\n"}, 70)
	if len(s) != 1 || s[0].Title != "What changed" {
		t.Errorf("%+v", s)
	}
}

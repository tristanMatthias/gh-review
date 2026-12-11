package whatsnew

import "testing"

func TestRest(t *testing.T) {
	notes := ClipsStart + "\n## Reviewers\n![](x.gif)\n" + ClipsEnd + "\n\n### 🚀 Features\n\n- **pullrequest:** Reviewers (#48)\n\n### 🐛 Fixes\n\n- One (#4)\n- Two (#480)\n"
	got := rest(notes, []Feature{{PR: 48}})
	if want := "### 🐛 Fixes\n\n- One (#4)\n- Two (#480)"; got != want {
		t.Errorf("%q", got)
	}
	if rest("### 🚀 Features\n\n- Reviewers (#48)", []Feature{{PR: 48}}) != "" {
		t.Error("a heading with nothing under it")
	}
}

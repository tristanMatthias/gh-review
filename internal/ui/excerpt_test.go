package ui

import "testing"

func TestExcerpt(t *testing.T) {
	for in, want := range map[string]string{
		"> [!IMPORTANT]\n> ## Review skipped\n> Bot user detected.":    "Review skipped Bot user detected.",
		"_⚠️ Potential issue_ | **Major**\n\nUse `x` [here](http://a)": "⚠️ Potential issue | Major Use x here",
		"<!-- hidden -->\n- one\n- two":                                "one two",
		"see\n```go\nfoo()\n```\nok":                                   "see ⟨code⟩ ok",
		"#5914 merged\n-1 bug":                                         "#5914 merged -1 bug",
	} {
		if got := Excerpt(in); got != want {
			t.Errorf("Excerpt(%q) = %q, want %q", in, got, want)
		}
	}
}

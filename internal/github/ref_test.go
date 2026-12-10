package github

import (
	"strings"
	"testing"
)

func TestParseRef(t *testing.T) {
	for text, want := range map[string]string{
		"https://github.com/acme/api/pull/412":                              "acme/api#412",
		"https://github.com/acme/api/pull/412/files#diff-abcR10":            "acme/api#412",
		"https://github.example.com/acme/my.repo/pull/7?w=1":                "acme/my.repo#7",
		"hey can someone look at <https://github.com/acme/api/pull/9|this>": "acme/api#9",
		"https://app.graphite.dev/github/pr/acme/api/33/Some-title":         "acme/api#33",
		"github.com/acme/api/pull/5":                                        "acme/api#5",
		" acme/api#12\n":                                                    "acme/api#12",
		"https://github.com/acme/api/issues/4":                              "",
		"https://github.com/acme/api":                                       "",
		"https://github.com/acme/api/pull/0":                                "",
		"https://github.com/acme/api/pull/4294967297":                       "", // not #1
		"#12": "",
		"":    "",
	} {
		r, ok := ParseRef(text)
		if got := map[bool]string{true: r.String()}[ok]; got != want {
			t.Errorf("ParseRef(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestParseRefPlace(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	sha := strings.Repeat("c", 40)
	for link, want := range map[string]Ref{
		"/pull/4#issuecomment-123":                       {"a/b", 4, Place{Tab: TabConversation, Anchor: "issuecomment-123"}},
		"/pull/4#discussion_r55":                         {"a/b", 4, Place{Tab: TabConversation, Anchor: "discussion_r55"}},
		"/pull/4/files#r55":                              {"a/b", 4, Place{Tab: TabConversation, Anchor: "discussion_r55"}},
		"/pull/4#pullrequestreview-9":                    {"a/b", 4, Place{Tab: TabConversation, Anchor: "pullrequestreview-9"}},
		"/pull/4/files":                                  {"a/b", 4, Place{Tab: TabFiles}},
		"/pull/4/changes#diff-" + sum:                    {"a/b", 4, Place{Tab: TabFiles, Sum: sum, Side: SideRight}},
		"/pull/4/files#diff-" + sum + "L3-R9":            {"a/b", 4, Place{Tab: TabFiles, Sum: sum, Side: SideLeft, Line: 3}},
		"/pull/4/checks?check_run_id=8":                  {"a/b", 4, Place{Tab: TabChecks, Job: 8}},
		"/actions/runs/7":                                {"a/b", 0, Place{Tab: TabChecks, Run: 7}},
		"/actions/runs/7/attempts/2?pr=4":                {"a/b", 4, Place{Tab: TabChecks, Run: 7}},
		"/actions/runs/7/job/8?pr=4#step:3:12":           {"a/b", 4, Place{Tab: TabChecks, Run: 7, Job: 8, Step: 3, Line: 12}},
		"/runs/8":                                        {"a/b", 0, Place{Tab: TabChecks, Job: 8}},
		"/blob/" + sha + "/src/a%20b.go?plain=1#L10-L12": {"a/b", 0, Place{Tab: TabFiles, Commit: sha, File: "src/a b.go", Side: SideRight, Line: 10}},
	} {
		if got, ok := ParseRef("look: https://github.com/a/b" + link + " !"); !ok || got != want {
			t.Errorf("%s: %+v, %v; want %+v", link, got, ok, want)
		}
	}
}

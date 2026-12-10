package github

import "testing"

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

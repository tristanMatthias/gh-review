package github

import (
	"slices"
	"testing"
)

func TestSearchWords(t *testing.T) {
	for title, want := range map[string][]string{
		"The diff jumps to the top when I refresh it":  {"diff", "jumps", "top", "refresh"},
		"🐛 Crash: index out of range [3]":              {"crash", "index", "range"},
		"a b c":                                        nil,
		"log log LOG logs":                             {"log", "logs"},
		"one two three four five six seven eight nine": {"three", "four", "five", "six", "seven", "eight"},
	} {
		if got := SearchWords(title); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", title, got, want)
		}
	}
	if q := similarSearch("o/r", "Diff jumps"); q != "repo:o/r is:issue is:open in:title (diff OR jumps)" {
		t.Errorf("search %q", q)
	}
	if q := similarSearch("o/r", "it is"); q != "" {
		t.Errorf("nothing to search for, but %q", q)
	}
}

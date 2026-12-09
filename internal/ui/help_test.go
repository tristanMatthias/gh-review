package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

type thing struct{ onThread bool }

var testKeys = Keymap[*thing]{
	{Keys: []string{"j", "down"}, Label: "j/k", Help: "move", Do: func(*thing) tea.Cmd { return nil }},
	{Keys: []string{"k", "up"}, Do: func(*thing) tea.Cmd { return nil }}, // alias: undocumented
	{Keys: []string{"g"}, Label: "g/G", Help: "top / bottom", Hidden: true, Do: func(*thing) tea.Cmd { return nil }},
	{Keys: []string{"x"}, Help: "resolve", When: func(t *thing) bool { return t.onThread }, Do: func(*thing) tea.Cmd { return nil }},
	{Keys: []string{"1"}, Label: "1-5", Help: "jump to tab"}, // doc-only
}

func TestSectionDerivesOverlayAndBar(t *testing.T) {
	s := testKeys.Section(&thing{}, "Test")
	want := []HelpItem{
		{Key: "j/k", Desc: "move", Bar: true},
		{Key: "g/G", Desc: "top / bottom"},
		{Key: "x", Desc: "resolve", Bar: true, Off: true},
		{Key: "1-5", Desc: "jump to tab", Bar: true},
	}
	if len(s.Items) != len(want) {
		t.Fatalf("items = %+v", s.Items)
	}
	for i := range want {
		if s.Items[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, s.Items[i], want[i])
		}
	}
	bar := Bar([]HelpSection{s})
	if len(bar) != 2 || bar[0].Key != "j/k" || bar[1].Key != "1-5" {
		t.Errorf("bar = %+v: want only enabled, non-hidden items", bar)
	}
}

func TestDocOnlyBindingsDontDispatch(t *testing.T) {
	if _, ok := testKeys.Handle(&thing{}, tea.KeyPressMsg{Code: '1', Text: "1"}); ok {
		t.Error("a binding with no Do must not swallow the key")
	}
}

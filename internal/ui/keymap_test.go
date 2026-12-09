package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func press(s string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}

func TestHandleSeq(t *testing.T) {
	var log []string
	km := Keymap[*[]string]{
		{Keys: []string{"j"}, Count: true, Do: func(l *[]string) tea.Cmd { *l = append(*l, "j"); return nil }},
		{Keys: []string{"G"}, Do: func(l *[]string) tea.Cmd { *l = append(*l, "G"); return nil }},
		{Keys: []string{"] c"}, Count: true, Do: func(l *[]string) tea.Cmd { *l = append(*l, "]c"); return nil }},
	}
	var st KeyState
	feed := func(counts bool, keys ...string) (handled []bool) {
		for _, k := range keys {
			_, ok := km.HandleSeq(&log, &st, press(k), counts)
			handled = append(handled, ok)
		}
		return handled
	}

	feed(true, "1", "2", "j")
	if len(log) != 12 {
		t.Fatalf("12j ran j %d times", len(log))
	}
	log = nil
	feed(true, "3", "]", "c")
	if len(log) != 3 || log[0] != "]c" {
		t.Fatalf("3]c ran %v", log)
	}
	log = nil
	feed(true, "]", "x", "j") // a sequence that goes nowhere is dropped
	if len(log) != 1 || log[0] != "j" || st.Pending() != "" {
		t.Fatalf("]x then j ran %v, pending %q", log, st.Pending())
	}
	if h := feed(false, "2"); h[0] { // without counts, digits are left to the parent (tab keys)
		t.Fatal("2 handled without counts")
	}
	log = nil
	var got int
	km[1].Do = func(l *[]string) tea.Cmd { got = st.N; return nil }
	feed(true, "4", "2", "G")
	if got != 42 {
		t.Fatalf("42G saw count %d", got)
	}
}

func TestMark(t *testing.T) {
	l := L(S("hello ", Plain), S("World", Dim))
	m := l.Mark("o w", true, func(s lipgloss.Style) lipgloss.Style { return s.Reverse(true) })
	if m.Text() != l.Text() || len(m) != 4 {
		t.Fatalf("marked %q into %d segs", m.Text(), len(m))
	}
}

package ui

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// compose opens what cmd asks for, types, and sends it.
func compose(t *testing.T, cmd tea.Cmd, typed string) (*Composer, tea.Cmd) {
	t.Helper()
	msg, ok := cmd().(ComposeMsg)
	if !ok {
		t.Fatalf("not a composer: %T", msg)
	}
	c := &Composer{}
	c.Start(ComposeRequest(msg), 100, 40)
	for _, r := range typed {
		c.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return c, c.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
}

// Editing changes what you typed and nothing else: Windows line endings
// don't become blank lines, and tabs in code stay tabs.
func TestEditKeepsTheRest(t *testing.T) {
	var got string
	r := EditRequest{Text: "a\r\n\r\n```go\r\n\tx()\r\n```\r\nend", Save: func(s string) error { got = s; return nil }, Saved: func(string) tea.Msg { return nil }}
	_, cmd := compose(t, Edit(r), "!")
	cmd()
	if want := "a\n\n```go\n\tx()\n```\nend!"; got != want {
		t.Errorf("saved %q, want %q", got, want)
	}
}

func TestEditUnchangedIsNotSent(t *testing.T) {
	r := EditRequest{Text: "a\r\n\tb\r\n", Save: func(string) error { t.Error("sent"); return nil }, Saved: func(string) tea.Msg { return nil }}
	_, cmd := compose(t, Edit(r), "")
	cmd()
}

// When it can't be saved, the composer comes back with what you wrote.
func TestEditFailureKeepsYourText(t *testing.T) {
	r := EditRequest{Text: "a", Save: func(string) error { return errors.New("offline") }, Saved: func(string) tea.Msg { return nil }}
	_, cmd := compose(t, Edit(r), "b")
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatal("nothing came back")
	}
	for _, c := range batch {
		if msg, ok := c().(ComposeMsg); ok && msg.Initial == "ab" {
			return
		}
	}
	t.Error("the text was lost")
}

func TestEditTitleIsOneLine(t *testing.T) {
	var got string
	r := EditRequest{Text: "a", OneLine: true, Save: func(s string) error { got = s; return nil }, Saved: func(string) tea.Msg { return nil }}
	r.save("a\n b ")()
	if got != "a b" {
		t.Errorf("saved %q", got)
	}
}

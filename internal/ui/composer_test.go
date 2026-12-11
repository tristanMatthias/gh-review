package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Every word of an error is there to read, however long it is.
func TestComposerShowsAllOfAnError(t *testing.T) {
	var words []string
	for i := range 400 {
		words = append(words, fmt.Sprintf("word%03d", i))
	}
	var c Composer
	c.Start(ComposeRequest{Title: "Merge", Actions: []ComposeAction{{Key: K.Write.Send, AllowEmpty: true, Busy: "merging",
		Run: func(string) (string, tea.Cmd, error) { return "", nil, errors.New(strings.Join(words, " ")) }}}}, 80, 30)
	run := c.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if !strings.Contains(ansi.Strip(c.View(80)), "merging") {
		t.Fatal("it doesn't say it's working")
	}
	c.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if c.Open || !c.Waiting() {
		t.Fatal("esc should close it and let it carry on")
	}
	c.Update(run())
	if !c.Open {
		t.Fatal("a failure should bring it back")
	}
	seen := ""
	for range 100 {
		v := ansi.Strip(c.View(80))
		if n := strings.Count(v, "\n") + 1; n > 30 {
			t.Fatalf("%d lines on a screen of 30", n)
		}
		seen += v
		c.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	}
	for _, w := range words {
		if !strings.Contains(seen, w) {
			t.Fatalf("%s is missing", w)
		}
	}
}

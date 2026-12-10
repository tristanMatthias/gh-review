package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/tristanmatthias/gh-review/internal/update"
)

func prompt() *Model {
	m := &Model{w: 100, h: 40}
	m.update = updatePrompt{rel: update.Release{Tag: "v9.0.0", Notes: "## Features\n- a thing"}, open: true}
	return m
}

func TestUpdateLater(t *testing.T) {
	m := prompt()
	m.updateKey(key("esc"))
	if m.update.open {
		t.Error("esc should close the prompt")
	}
}

func TestUpdateSkip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("AppData", dir)
	m := prompt()
	if m.updateKey(key("s")) == nil {
		t.Error("skip should toast")
	}
	if m.update.open {
		t.Error("skip should close the prompt")
	}
}

func TestUpdateUpgradeIsBusy(t *testing.T) {
	m := prompt()
	if m.updateKey(key("u")) == nil {
		t.Fatal("upgrade should start a command")
	}
	if !m.update.busy || m.updateKey(key("esc")) != nil || !m.update.open {
		t.Error("keys are ignored while installing")
	}
}

func TestUpdateView(t *testing.T) {
	m := prompt()
	out := ansi.Strip(updateView(&m.update, m.w, m.h))
	for _, want := range []string{"v9.0.0 is available", "a thing", "skip this version"} {
		if !strings.Contains(out, want) {
			t.Errorf("view missing %q", want)
		}
	}
}

func key(s string) tea.KeyPressMsg {
	switch s {
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	}
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}

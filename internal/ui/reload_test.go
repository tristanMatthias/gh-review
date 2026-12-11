package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestReload(t *testing.T) {
	load := func() tea.Msg { return "loaded" }
	r := Reload{Loading: true}
	if r.Start(load) == nil {
		t.Fatal("didn't load to start with")
	}
	for range 2 {
		if r.Start(load) != nil {
			t.Fatal("two loads at once")
		}
	}
	if cmd := r.Done(load); cmd == nil || !r.Loading || cmd() != "loaded" {
		t.Fatal("what changed during a load wasn't loaded")
	}
	r.Done(load)
	if r.Loading {
		t.Fatal("still loading")
	}
	old := ReloadMsg{&r, r.n}
	if !r.Due(old) || (&Reload{}).Due(old) {
		t.Fatal("not due, or someone else's is")
	}
	r.Start(load)
	r.Done(load)
	if r.Due(old) {
		t.Error("a timer from before the last load counts: they'd pile up")
	}
}

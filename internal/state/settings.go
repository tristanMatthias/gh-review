package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Setting is a UI preference (a tab, a filter, a layout) remembered across
// runs in settings.json. Declare one next to what it controls:
//
//	var treeMode = state.Setting[int]{Key: "diff.treeMode"}
//
// Get returns def until it's first Set.
type Setting[T any] struct{ Key string }

var settings sync.Mutex

func (s Setting[T]) Get(def T) T {
	if !enabled() {
		return def
	}
	settings.Lock()
	defer settings.Unlock()
	if raw, ok := readSettings()[s.Key]; ok {
		var v T
		if json.Unmarshal(raw, &v) == nil {
			return v
		}
	}
	return def
}

// Set saves v. Failing to save a preference isn't worth interrupting
// anyone over, so errors are dropped.
func (s Setting[T]) Set(v T) {
	if !enabled() {
		return
	}
	settings.Lock()
	defer settings.Unlock()
	all := readSettings()
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	all[s.Key] = b
	out, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return
	}
	p := Path("settings.json")
	if os.MkdirAll(filepath.Dir(p), 0o755) == nil {
		_ = os.WriteFile(p, out, 0o644)
	}
}

// enabled is false in tests that haven't chosen a state directory: they
// get the defaults, and never write to the real config.
func enabled() bool { return !testing.Testing() || os.Getenv("GH_REVIEW_STATE_DIR") != "" }

func readSettings() map[string]json.RawMessage {
	all := map[string]json.RawMessage{}
	if b, err := os.ReadFile(Path("settings.json")); err == nil {
		_ = json.Unmarshal(b, &all)
	}
	return all
}

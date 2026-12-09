package activity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/tristanmatthias/gh-review/internal/ui"

	statedir "github.com/tristanmatthias/gh-review/internal/state"
)

// The feed remembers when you last looked, so new activity can be marked.

type state struct {
	ActivitySeen time.Time `json:"activitySeen"`
}

func statePath() string { return statedir.Path("state.json") }

func loadSeen() time.Time {
	var s state
	if b, err := os.ReadFile(statePath()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	if s.ActivitySeen.IsZero() {
		return ui.Now().Add(-24 * time.Hour) // first run: the last day counts as new
	}
	return s.ActivitySeen
}

func saveSeen(t time.Time) {
	p := statePath()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	b, _ := json.Marshal(state{ActivitySeen: t})
	_ = os.WriteFile(p, b, 0o644)
}

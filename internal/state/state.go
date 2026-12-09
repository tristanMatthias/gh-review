// Package state locates gh-review's own files (read markers, skipped
// updates). GH_REVIEW_STATE_DIR overrides the location; the demo uses it so
// it never touches your real state.
package state

import (
	"os"
	"path/filepath"
)

// Path is name inside the state directory.
func Path(name string) string {
	if dir := os.Getenv("GH_REVIEW_STATE_DIR"); dir != "" {
		return filepath.Join(dir, name)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "gh-review", name)
}

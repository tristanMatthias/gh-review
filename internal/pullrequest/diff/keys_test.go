package diff

import (
	"slices"
	"testing"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// Either panel's keys come first, then the shared ones.
func TestNoDeadKeys(t *testing.T) {
	for name, k := range map[string]ui.Keymap[*Model]{"diff": diffKeys, "file list": treeKeys} {
		for _, d := range slices.Concat(k, sharedKeys).Dead(ui.Global()...) {
			t.Errorf("%s: never runs: %s", name, d)
		}
	}
}

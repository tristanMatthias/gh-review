package conversation

import (
	"testing"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

func TestNoDeadKeys(t *testing.T) {
	for name, k := range map[string]ui.Keymap[*Model]{"list": listKeys, "reader": readerKeys} {
		for _, d := range k.Dead(ui.Global()...) {
			t.Errorf("%s: never runs: %s", name, d)
		}
	}
}

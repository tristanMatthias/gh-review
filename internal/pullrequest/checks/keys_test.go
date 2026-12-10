package checks

import (
	"testing"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

func TestNoDeadKeys(t *testing.T) {
	for name, k := range map[string]ui.Keymap[*Model]{"list": keys, "log": logKeys} {
		for _, d := range k.Dead(ui.Global()...) {
			t.Errorf("%s: never runs: %s", name, d)
		}
	}
}

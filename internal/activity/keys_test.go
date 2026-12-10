package activity

import (
	"testing"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

func TestNoDeadKeys(t *testing.T) {
	for _, d := range keys.Dead(ui.Global()...) {
		t.Error("never runs:", d)
	}
}

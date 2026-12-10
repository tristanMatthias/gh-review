package pullrequest

import (
	"slices"
	"testing"

	"github.com/tristanmatthias/gh-review/internal/pullrequest/checks"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/conversation"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/diff"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// The open tab sees keys first. A tab may take one of the page's keys in
// one of its modes (esc closes the reader rather than going back), but
// every key of the page's must get through somewhere.
func TestNoDeadKeys(t *testing.T) {
	panes := slices.Concat(conversation.Claims(), diff.Claims(), checks.Claims())
	count := map[string]int{}
	for _, pane := range panes {
		for _, d := range keys.Dead(append(ui.Global(), pane...)...) {
			count[d]++
		}
	}
	for d, n := range count {
		if n == len(panes) {
			t.Error("never runs:", d)
		}
	}
}

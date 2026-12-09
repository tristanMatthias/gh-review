package state

import "testing"

func TestSetting(t *testing.T) {
	t.Setenv("GH_REVIEW_STATE_DIR", t.TempDir())
	mode := Setting[int]{Key: "diff.treeMode"}
	hide := Setting[bool]{Key: "diff.hideViewed"}
	if got := mode.Get(2); got != 2 {
		t.Fatalf("unset: got %d, want the default 2", got)
	}
	mode.Set(1)
	hide.Set(true)
	if mode.Get(0) != 1 || !hide.Get(false) {
		t.Fatalf("got %d %v, want 1 true", mode.Get(0), hide.Get(false))
	}
}

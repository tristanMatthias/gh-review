package github

import (
	"os"
	"testing"
)

// TestLiveCompare only reads: two of Bubble Tea's releases, compared.
func TestLiveCompare(t *testing.T) {
	if os.Getenv("GH_LIVE") == "" {
		t.Skip("set GH_LIVE=1")
	}
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Compare("charmbracelet/bubbletea", "v1.0.0", "v1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if got.Base == "" || got.MergeBase == "" || len(got.Files) == 0 {
		t.Fatalf("%+v", got)
	}
	for _, f := range got.Files[:min(5, len(got.Files))] {
		t.Logf("%s %s was=%q blob=%s binary=%v", f.Status, f.Path, f.Was, f.Blob, f.Binary)
	}
	if _, err := c.File("charmbracelet/bubbletea", got.MergeBase, got.Files[0].From()); err != nil && got.Files[0].Status != ChangeAdded {
		t.Error(err)
	}
}

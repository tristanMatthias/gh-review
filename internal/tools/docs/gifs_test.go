package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tristanmatthias/gh-review/internal/whatsnew"
	"github.com/tristanmatthias/gh-review/internal/whatsnew/record"
)

// TestMain lets the test record a clip by running itself, as the tool does.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == record.Command {
		record.Main(os.Args[2:])
		return
	}
	os.Exit(m.Run())
}

// Without what makes GIFs, a release still has its notes, with the words.
func TestReleaseGIFsWithoutTools(t *testing.T) {
	t.Setenv("PATH", "")
	notes := filepath.Join(t.TempDir(), "NOTES.md")
	if err := os.WriteFile(notes, []byte("### Fixes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkReleases("v0.0.1"); err == nil {
		t.Error("released features that say they're in a later one")
	}
	if err := releaseGIFs(whatsnew.Features[0].In, notes, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(notes)
	if got := string(b); !strings.Contains(got, whatsnew.Features[0].Title) || strings.Contains(got, ".gif") || whatsnew.Words(got) != "### Fixes" {
		t.Error(got)
	}
}

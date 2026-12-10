package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Pages are built from this package's components (see doc.go): they don't
// draw their own boxes, spinners or text fields, or style plain text, and
// their keys come from K, never strings.
func TestPagesUseComponents(t *testing.T) {
	custom := regexp.MustCompile(`S\("@" ?\+|fmt\.Sprintf\("\+%d|\] = !m\.|strings\.Repeat\("(─|  )"|ui\.Scroll|\.String\(\) ==|switch (msg|k|key)\.String\(\)|HelpItem\{\{?Key: "[^cdw‹]|Keys: \[\]string\{"|lipgloss\.NewStyle\(\)|RoundedBorder|NormalBorder|bubbles/v2/spinner|bubbles/v2/textinput|bubbles/v2/textarea`)
	root := "../.."
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() && (rel == "internal/ui" || strings.HasPrefix(rel, "internal/tools") || strings.HasPrefix(rel, "internal/github") || strings.HasPrefix(rel, ".") && rel != ".") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			if custom.MatchString(line) {
				t.Errorf("%s:%d builds its own component; use one from internal/ui: %s", rel, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

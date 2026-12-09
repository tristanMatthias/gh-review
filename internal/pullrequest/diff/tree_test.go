package diff

import (
	"slices"
	"strings"
	"testing"
)

// render draws a layout the way treeEntries does, as plain text.
func render(lay treeLayout, paths []string) string {
	slices.SortStableFunc(paths, lay.Less)
	dirs := lay.Dirs(paths)
	var b strings.Builder
	var prev []string
	for _, p := range paths {
		segs := dirs[p]
		same := 0
		for same < min(len(prev), len(segs)) && prev[same] == segs[same] {
			same++
		}
		for d := same; d < len(segs); d++ {
			b.WriteString(strings.Repeat("  ", d) + segs[d] + "/\n")
		}
		prev = segs
		b.WriteString(strings.Repeat("  ", len(segs)) + "·" + p[strings.LastIndex(p, "/")+1:] + "\n")
	}
	return b.String()
}

func TestTreeLayoutCompactsAndNests(t *testing.T) {
	paths := []string{"README.md", "web/app/src/a/x.go", "web/app/src/a-b/y.go", "web/app/src/a/z/w.go", "web/app/src/a/z/v.go", "web/app/src/a/q/deep/k.go"}
	want := `web/app/src/
  a/
    q/deep/
      ·k.go
    z/
      ·v.go
      ·w.go
    ·x.go
  a-b/
    ·y.go
·README.md
`
	if got := render(layouts[1], paths); got != want {
		t.Errorf("tree:\n%s\nwant:\n%s", got, want)
	}
}

func TestGroupedLayout(t *testing.T) {
	want := "·top.go\na/b/\n  ·x.go\n  ·y.go\n"
	if got := render(layouts[0], []string{"top.go", "a/b/y.go", "a/b/x.go"}); got != want {
		t.Errorf("grouped:\n%s\nwant:\n%s", got, want)
	}
}

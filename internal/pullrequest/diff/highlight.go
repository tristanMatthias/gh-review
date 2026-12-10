package diff

import (
	"strings"

	"github.com/bluekeyes/go-gitdiff/gitdiff"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

// highlightFragment tokenises the old and new sides of a hunk as continuous
// source (so multi-line strings/comments colour correctly) and returns one
// styled line per diff line, in diff order.
func highlightFragment(lang ui.Language, frag *gitdiff.TextFragment) []ui.Line {
	var oldSrc, newSrc []string
	for _, l := range frag.Lines {
		text := strings.TrimRight(l.Line, "\r\n")
		if l.Op != gitdiff.OpAdd {
			oldSrc = append(oldSrc, text)
		}
		if l.Op != gitdiff.OpDelete {
			newSrc = append(newSrc, text)
		}
	}
	oldLines, newLines := lang.Lines(oldSrc), lang.Lines(newSrc)
	out := make([]ui.Line, 0, len(frag.Lines))
	oi, ni := 0, 0
	for _, l := range frag.Lines {
		switch l.Op {
		case gitdiff.OpAdd:
			out = append(out, newLines[ni])
			ni++
		case gitdiff.OpDelete:
			out = append(out, oldLines[oi])
			oi++
		default:
			out = append(out, newLines[ni])
			ni++
			oi++
		}
	}
	return out
}

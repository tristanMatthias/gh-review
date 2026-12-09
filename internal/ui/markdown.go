package ui

import (
	"strings"
	"sync"

	"charm.land/glamour/v2"
)

var md = struct {
	sync.Mutex
	renderers map[int]*glamour.TermRenderer
	cache     map[[2]any]string
}{renderers: map[int]*glamour.TermRenderer{}, cache: map[[2]any]string{}}

// Markdown renders GitHub-flavoured markdown to width, memoised.
func Markdown(src string, width int) string {
	width = max(width, 20)
	md.Lock()
	defer md.Unlock()
	key := [2]any{src, width}
	if out, ok := md.cache[key]; ok {
		return out
	}
	r, ok := md.renderers[width]
	if !ok {
		var err error
		r, err = glamour.NewTermRenderer(glamour.WithStandardStyle("tokyo-night"), glamour.WithWordWrap(width))
		if err != nil {
			return src
		}
		md.renderers[width] = r
	}
	out, err := r.Render(src)
	if err != nil {
		out = src
	}
	out = strings.Trim(out, "\n")
	md.cache[key] = out
	return out
}

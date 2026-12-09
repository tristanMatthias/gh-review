package ui

import (
	"strings"
	"sync"

	"charm.land/glamour/v2"
)

var md = struct {
	sync.Mutex
	renderers map[[2]any]*glamour.TermRenderer
	cache     map[[3]any]string
}{renderers: map[[2]any]*glamour.TermRenderer{}, cache: map[[3]any]string{}}

// Markdown renders GitHub-flavoured markdown to width, memoised, in
// glamour's dark or light style to suit the terminal.
func Markdown(src string, width int) string {
	width = max(width, 20)
	md.Lock()
	defer md.Unlock()
	style := map[bool]string{true: "dark", false: "light"}[Dark()]
	key := [3]any{src, width, style}
	if out, ok := md.cache[key]; ok {
		return out
	}
	r, ok := md.renderers[[2]any{width, style}]
	if !ok {
		var err error
		r, err = glamour.NewTermRenderer(glamour.WithStandardStyle(style), glamour.WithWordWrap(width))
		if err != nil {
			return src
		}
		md.renderers[[2]any{width, style}] = r
	}
	out, err := r.Render(src)
	if err != nil {
		out = src
	}
	out = strings.Trim(out, "\n")
	md.cache[key] = out
	return out
}

package ui

import (
	"reflect"
	"strconv"
	"strings"
	"sync"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
)

var md = struct {
	sync.Mutex
	renderers map[[2]int64]*glamour.TermRenderer
	cache     map[[3]any]string
}{renderers: map[[2]int64]*glamour.TermRenderer{}, cache: map[[3]any]string{}}

// Markdown renders GitHub-flavoured markdown to width, memoised, in the
// terminal's own colours (see markdownStyle).
func Markdown(src string, width int) string {
	width = max(width, 20)
	theme := ThemeVersion.Load()
	md.Lock()
	defer md.Unlock()
	key := [3]any{src, width, theme}
	if out, ok := md.cache[key]; ok {
		return out
	}
	r, ok := md.renderers[[2]int64{int64(width), theme}]
	if !ok {
		var err error
		r, err = glamour.NewTermRenderer(glamour.WithStyles(markdownStyle()), glamour.WithWordWrap(width))
		if err != nil {
			return src
		}
		md.renderers[[2]int64{int64(width), theme}] = r
	}
	out, err := r.Render(src)
	if err != nil {
		out = src
	}
	out = strings.Trim(out, "\n")
	md.cache[key] = out
	return out
}

// markdownStyle is glamour's layout with every colour taken out and the
// palette's put in: ANSI colours by number, greys mixed from the terminal.
func markdownStyle() ansi.StyleConfig {
	s := styles.DarkStyleConfig
	noColours(reflect.ValueOf(&s).Elem())
	c := func(i int) *string { v := strconv.Itoa(i); return &v }
	muted := "#" + strings.TrimPrefix(Muted.Color().Hex(), "#")
	t := true

	s.Heading.Color, s.H1.Color = c(4), c(4)
	s.H1.Prefix, s.H1.Suffix = "", ""
	s.H6.Color = &muted
	s.HorizontalRule.Color, s.ImageText.Color, s.CodeBlock.Color = &muted, &muted, &muted
	s.BlockQuote.Color = &muted
	s.Link.Color, s.Link.Underline = c(4), &t
	s.LinkText.Color = c(6)
	s.Image.Color = c(5)
	s.Code.Color = c(6)
	ch := *s.CodeBlock.Chroma // the same token colours as the diff's
	ch.Comment.Color, ch.Comment.Italic = &muted, &t
	ch.CommentPreproc.Color = c(5)
	ch.Keyword.Color, ch.KeywordReserved.Color, ch.KeywordNamespace.Color = c(5), c(5), c(5)
	ch.KeywordType.Color, ch.NameBuiltin.Color, ch.NameClass.Color, ch.Operator.Color = c(6), c(6), c(6), c(6)
	ch.NameFunction.Color = c(4)
	ch.NameTag.Color = c(1)
	ch.NameAttribute.Color, ch.NameDecorator.Color, ch.LiteralNumber.Color = c(3), c(3), c(3)
	ch.LiteralString.Color, ch.LiteralStringEscape.Color, ch.GenericInserted.Color = c(2), c(6), c(2)
	ch.GenericDeleted.Color, ch.Error.Color = c(1), c(1)
	s.CodeBlock.Chroma = &ch
	return s
}

// noColours clears every Color and BackgroundColor in a glamour style,
// leaving the terminal's defaults.
func noColours(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() && v.Elem().Kind() == reflect.Struct {
			cp := reflect.New(v.Elem().Type()) // don't touch glamour's shared copy
			cp.Elem().Set(v.Elem())
			v.Set(cp)
			noColours(cp.Elem())
		}
	case reflect.Struct:
		for i := range v.NumField() {
			f, name := v.Field(i), v.Type().Field(i).Name
			if (name == "Color" || name == "BackgroundColor") && f.Kind() == reflect.Pointer {
				f.Set(reflect.Zero(f.Type()))
				continue
			}
			if f.CanSet() {
				noColours(f)
			}
		}
	}
}

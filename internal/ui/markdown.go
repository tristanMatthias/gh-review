package ui

import (
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	xansi "github.com/charmbracelet/x/ansi"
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
		r, err = glamour.NewTermRenderer(glamour.WithStyles(markdownStyle()), glamour.WithWordWrap(width), glamour.WithEmoji(),
			glamour.WithPreservedNewLines()) // in a comment a new line is a new line, as on github.com
		if err != nil {
			return src
		}
		md.renderers[[2]int64{int64(width), theme}] = r
	}
	out, err := r.Render(tidy(src))
	if err != nil {
		out = src
	}
	out = trimBlank(out)
	md.cache[key] = out
	return out
}

// trimBlank drops the blank lines around text, and all but one of each run
// of them inside it.
func trimBlank(s string) string {
	var out []string
	blank := true
	for l := range strings.SplitSeq(s, "\n") {
		was := blank
		if blank = strings.TrimSpace(xansi.Strip(l)) == ""; blank && was {
			continue
		}
		out = append(out, l)
	}
	if blank && len(out) > 0 {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// mdMargin is the space glamour leaves at the left of every line.
const mdMargin = 2

// MarkdownLines is Markdown without its left margin, for text that lines
// up with what's around it: nothing for a body with nothing to see.
func MarkdownLines(src string, width int) []string {
	out := Markdown(src, width+mdMargin)
	if strings.TrimSpace(xansi.Strip(out)) == "" {
		return nil
	}
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		if strings.TrimSpace(xansi.Strip(xansi.Truncate(l, mdMargin, ""))) == "" {
			l = xansi.TruncateLeft(l, mdMargin, "")
		}
		lines[i] = xansi.Truncate(l, width, "…")
	}
	return lines
}

// tidyRules turn the HTML that GitHub renders, and people write, into
// markdown, which is all glamour draws. They apply outside code.
var tidyRules = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`(?i)<br\s*/?>[ \t]*$`), ""}, // the line ends anyway
	{regexp.MustCompile(`(?i)<br\s*/?>`), "\n"},
	{regexp.MustCompile(`(?i)<kbd>([^<]*)</kbd>`), "`$1`"},
	{regexp.MustCompile(`(?i)<summary>\s*(.*?)\s*</summary>`), "\n**▾ $1**\n"},
	{regexp.MustCompile(`(?i)<img\b[^>]*?\balt="([^"]*)"[^>]*?\bsrc="([^"]*)"[^>]*>`), "![$1]($2)"},
	{regexp.MustCompile(`(?i)<img\b[^>]*?\bsrc="([^"]*)"[^>]*?\balt="([^"]*)"[^>]*>`), "![$2]($1)"},
	{regexp.MustCompile(`(?i)<img\b[^>]*?\bsrc="([^"]*)"[^>]*>`), "![image]($1)"},
	{regexp.MustCompile(`^(\s*>\s*)\[!NOTE\]\s*$`), `$1**ℹ Note**`}, // GitHub's alerts
	{regexp.MustCompile(`^(\s*>\s*)\[!TIP\]\s*$`), `$1**✦ Tip**`},
	{regexp.MustCompile(`^(\s*>\s*)\[!IMPORTANT\]\s*$`), `$1**! Important**`},
	{regexp.MustCompile(`^(\s*>\s*)\[!WARNING\]\s*$`), `$1**⚠ Warning**`},
	{regexp.MustCompile(`^(\s*>\s*)\[!CAUTION\]\s*$`), `$1**⚠ Caution**`},
}

var (
	fence      = regexp.MustCompile("^\\s*(?:>\\s*)*(```+|~~~+)")
	tableBreak = regexp.MustCompile(`(?i)<br\s*/?>`)
	codeSpan   = regexp.MustCompile("`+[^`]+`+")
)

// tidy prepares GitHub's markdown for glamour: plain line endings (its
// editor saves Windows ones) and the HTML it can't draw as markdown. Code,
// fenced or in backticks, is left exactly as it is.
func tidy(src string) string {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	open := "" // the fence we're inside
	for i, l := range lines {
		if m := fence.FindStringSubmatch(l); m != nil {
			switch {
			case open == "":
				open = m[1]
				continue
			case m[1][0] == open[0] && len(m[1]) >= len(open):
				open = ""
				continue
			}
		}
		if open != "" {
			lines[i] = strings.ReplaceAll(l, "\t", "    ") // a tab's width is the terminal's business; code has to line up
			continue
		}
		if !strings.ContainsAny(l, "<[") {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(l), "|") { // a table's row has to stay on its line
			l = tableBreak.ReplaceAllString(l, " ")
		}
		var code []string
		l = codeSpan.ReplaceAllStringFunc(l, func(c string) string { code = append(code, c); return "\x00" })
		for _, r := range tidyRules {
			l = r.re.ReplaceAllString(l, r.with)
		}
		for _, c := range code {
			l = strings.Replace(l, "\x00", c, 1)
		}
		lines[i] = l
	}
	return strings.Join(lines, "\n")
}

// markdownStyle is glamour's layout with every colour taken out and the
// palette's put in: ANSI colours by number, greys mixed from the terminal.
func markdownStyle() ansi.StyleConfig {
	s := styles.DarkStyleConfig
	noColours(reflect.ValueOf(&s).Elem())
	c := func(i int) *string { v := strconv.Itoa(i); return &v }
	// code goes through chroma, which only takes hex: a number there is an
	// error, and the whole text came out unrendered
	hex := func(i int) *string { v := palette.Load().ansi[i].Clamped().Hex(); return &v }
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
	s.ImageText.Format = "🖼 {{.text}} →"
	s.Code.Color = c(6)
	s.Code.Prefix, s.Code.Suffix = "", "" // room for a background, which it has none of
	ch := *s.CodeBlock.Chroma             // the same token colours as the diff's
	ch.Comment.Color, ch.Comment.Italic = &muted, &t
	ch.CommentPreproc.Color = hex(5)
	ch.Keyword.Color, ch.KeywordReserved.Color, ch.KeywordNamespace.Color = hex(5), hex(5), hex(5)
	ch.KeywordType.Color, ch.NameBuiltin.Color, ch.NameClass.Color, ch.Operator.Color = hex(6), hex(6), hex(6), hex(6)
	ch.NameFunction.Color = hex(4)
	ch.NameTag.Color = hex(1)
	ch.NameAttribute.Color, ch.NameDecorator.Color, ch.LiteralNumber.Color = hex(3), hex(3), hex(3)
	ch.LiteralString.Color, ch.LiteralStringEscape.Color, ch.GenericInserted.Color = hex(2), hex(6), hex(2)
	ch.GenericDeleted.Color, ch.Error.Color = hex(1), hex(1)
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

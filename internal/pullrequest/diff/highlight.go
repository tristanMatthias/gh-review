package diff

import (
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/bluekeyes/go-gitdiff/gitdiff"

	"github.com/tristanmatthias/gh-review/internal/ui"
)

var (
	theme      = styles.Get(ui.SyntaxTheme)
	tokenStyle sync.Map // chroma.TokenType → lipgloss.Style
)

// styleFor maps a chroma token onto a lipgloss style (foreground only — the
// diff supplies the background).
func styleFor(t chroma.TokenType) lipgloss.Style {
	if st, ok := tokenStyle.Load(t); ok {
		return st.(lipgloss.Style)
	}
	e := theme.Get(t)
	st := ui.Plain
	if e.Colour.IsSet() {
		st = st.Foreground(lipgloss.Color(e.Colour.String()))
	}
	st = st.Bold(e.Bold == chroma.Yes).Italic(e.Italic == chroma.Yes)
	tokenStyle.Store(t, st)
	return st
}

func lexerFor(path, sample string) chroma.Lexer {
	l := lexers.Match(path)
	if l == nil {
		l = lexers.Analyse(sample)
	}
	if l == nil {
		l = lexers.Fallback
	}
	return chroma.Coalesce(l)
}

func expandTabs(s string) string { return strings.ReplaceAll(s, "\t", "    ") }

// highlightFragment tokenises the old and new sides of a hunk as continuous
// source (so multi-line strings/comments colour correctly) and returns one
// styled line per diff line, in diff order.
func highlightFragment(lexer chroma.Lexer, frag *gitdiff.TextFragment) []ui.Line {
	var oldSrc, newSrc []string
	for _, l := range frag.Lines {
		text := expandTabs(strings.TrimRight(l.Line, "\r\n"))
		if l.Op != gitdiff.OpAdd {
			oldSrc = append(oldSrc, text)
		}
		if l.Op != gitdiff.OpDelete {
			newSrc = append(newSrc, text)
		}
	}
	oldLines, newLines := tokenise(lexer, oldSrc), tokenise(lexer, newSrc)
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

func tokenise(lexer chroma.Lexer, src []string) []ui.Line {
	lines := make([]ui.Line, len(src))
	if len(src) == 0 {
		return lines
	}
	it, err := lexer.Tokenise(nil, strings.Join(src, "\n")+"\n")
	if err != nil {
		for i, s := range src {
			lines[i] = ui.L(ui.S(s, ui.Plain))
		}
		return lines
	}
	i := 0
	for _, tok := range it.Tokens() {
		parts := strings.Split(tok.Value, "\n")
		for j, p := range parts {
			if j > 0 {
				i++
			}
			if i >= len(lines) {
				return lines
			}
			if p != "" {
				lines[i] = append(lines[i], ui.S(p, styleFor(tok.Type)))
			}
		}
	}
	return lines
}

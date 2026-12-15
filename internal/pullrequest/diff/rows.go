package diff

import (
	"fmt"
	"image/color"
	"path"
	"strconv"
	"strings"

	"github.com/bluekeyes/go-gitdiff/gitdiff"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// opStyle describes how each kind of diff line is painted.
type opStyle struct {
	Marker       string
	Bg, Gutter   color.Color
	MarkerColour color.Color
}

var ops = map[gitdiff.LineOp]opStyle{
	gitdiff.OpContext: {" ", nil, nil, ui.Muted},
	gitdiff.OpAdd:     {"+", ui.AddBg, ui.AddGutter, ui.Green},
	gitdiff.OpDelete:  {"-", ui.DelBg, ui.DelGutter, ui.Red},
}

// fileKinds classifies a changed file; first match wins.
var fileKinds = []struct {
	Is    func(*gitdiff.File) bool
	Badge ui.Badge
}{
	{func(f *gitdiff.File) bool { return f.IsNew }, ui.Badge{Glyph: "A", Label: "added", Color: ui.Green}},
	{func(f *gitdiff.File) bool { return f.IsDelete }, ui.Badge{Glyph: "D", Label: "deleted", Color: ui.Red}},
	{func(f *gitdiff.File) bool { return f.IsRename }, ui.Badge{Glyph: "R", Label: "renamed", Color: ui.Blue}},
	{func(f *gitdiff.File) bool { return f.IsBinary }, ui.Badge{Glyph: "B", Label: "binary", Color: ui.Muted}},
	{func(*gitdiff.File) bool { return true }, ui.Badge{Glyph: "M", Label: "modified", Color: ui.Yellow}},
}

func kindOf(f *gitdiff.File) ui.Badge {
	for _, k := range fileKinds {
		if k.Is(f) {
			return k.Badge
		}
	}
	return ui.FallbackBadge
}

func pathOf(f *gitdiff.File) string {
	if f.IsDelete {
		return f.OldName
	}
	return f.NewName
}

func stats(f *gitdiff.File) (add, del int) {
	for _, fr := range f.TextFragments {
		add += int(fr.LinesAdded)
		del += int(fr.LinesDeleted)
	}
	return
}

type rowKind int

const (
	rowHunk rowKind = iota
	rowCode
	rowBlock // a line of a rendered thread / draft / notice card
)

// A code row is one line of the unified diff, or, side by side, a pair:
// the old line on the left and the new on the right, either of which can
// be missing (old 0 or new 0).
type row struct {
	kind     rowKind
	op       gitdiff.LineOp
	old, new int
	code     ui.Line
	split    bool           // a side-by-side pair
	lop, rop gitdiff.LineOp // side by side: each side's kind of line
	lcode    ui.Line        // side by side: the old line (code is the new)
	text     string
	head     bool // selectable
	block    int  // index of the block's head row
	thread   *gh.Thread
	draft    int // index into session drafts, -1 if none
	marks    ui.Line
}

// anchor is where a comment on this row lands, in GitHub's coordinates:
// the new side when there is one.
func (r row) anchor() (gh.Side, int) {
	if r.op == gitdiff.OpDelete || r.new == 0 {
		return gh.SideLeft, r.old
	}
	return gh.SideRight, r.new
}

// at reports whether the row shows the given line.
func (r row) at(side gh.Side, line int) bool {
	if side == gh.SideLeft {
		return r.old == line && (r.op != gitdiff.OpAdd || r.split)
	}
	return r.new == line && r.op != gitdiff.OpDelete
}

// codeText is the row's code without styles, for search; both sides of a pair.
func (r row) codeText() string {
	if r.split {
		return r.lcode.Text() + "\n" + r.code.Text()
	}
	return r.code.Text()
}

// unified is the anchored side of a pair, as a row of the unified diff.
func (r row) unified() row {
	if !r.split {
		return r
	}
	u := row{kind: rowCode, op: r.rop, old: r.old, new: r.new, code: r.code, draft: -1}
	if side, _ := r.anchor(); side == gh.SideLeft {
		u.op, u.new, u.code = r.lop, 0, r.lcode
	} else if r.lop != gitdiff.OpContext {
		u.old = 0
	}
	return u
}

func (r row) selectable() bool { return r.kind == rowCode || (r.kind == rowBlock && r.head) }

type location struct {
	side gh.Side
	line int
}

// build lays a file out as rows: hunks, code, and comment cards placed under
// the line they're anchored to.
func (m *Model) build(f *gitdiff.File, width int, split bool) []row {
	var rows []row
	p := pathOf(f)
	threads := map[location][]gh.Thread{}
	var orphans []gh.Thread
	for _, t := range m.threads(p) {
		if t.Line == 0 {
			orphans = append(orphans, t)
			continue
		}
		k := location{t.Side, t.Line}
		threads[k] = append(threads[k], t)
	}
	drafts := map[location][]int{}
	for i, d := range m.s.Drafts {
		if d.Path == p && !m.clash.on {
			k := location{d.Side, d.Line}
			drafts[k] = append(drafts[k], i)
		}
	}

	gw := m.gutterWidth(f)
	addBlock := func(lines []string, t *gh.Thread, draft int) {
		head := len(rows)
		for i, l := range lines {
			rows = append(rows, row{kind: rowBlock, text: l, head: i == 0, block: head, thread: t, draft: draft})
		}
	}

	indent := min(gw, max(2, width/12)) // cards sit under the code, but don't waste narrow panes
	for i := range orphans {
		addBlock(m.threadCard(orphans[i], width, indent), &orphans[i], -1)
	}
	if f.IsBinary || len(f.TextFragments) == 0 {
		msg := map[bool]string{true: "binary file not shown", false: "no textual changes (mode or rename only)"}[f.IsBinary]
		if c, ok := m.clashOf(f); ok {
			msg = "⚠ " + c.Kind.Why(m.s.Conflicts.Ours, m.s.Conflicts.Theirs)
		}
		addBlock([]string{"", ui.L(ui.Gap(gw), ui.S(msg, ui.Dim.Italic(true))).Render(width, nil)}, nil, -1)
		return rows
	}

	lang := ui.LanguageOf(p)
	frags, all := f.TextFragments, m.wholeHunk(f)
	if all != nil {
		frags = []*gitdiff.TextFragment{all}
	}
	for _, frag := range frags {
		code := m.highlighted(lang, frag)
		header := fmt.Sprintf("@@ -%d,%d +%d,%d @@ %s", frag.OldPosition, frag.OldLines, frag.NewPosition, frag.NewLines, strings.TrimSpace(frag.Comment))
		if m.clash.on {
			header = frag.Comment
		}
		if all == nil {
			rows = append(rows, row{kind: rowHunk, text: header, draft: -1})
		}
		under := func(r row, locs ...location) { // a code row, then the cards anchored to it
			var ts []gh.Thread
			var ds []int
			for _, l := range locs {
				ts, ds = append(ts, threads[l]...), append(ds, drafts[l]...)
			}
			r.marks = marks(ts, ds)
			rows = append(rows, r)
			for i := range ts {
				addBlock(m.threadCard(ts[i], width, indent), &ts[i], -1)
			}
			for _, di := range ds {
				addBlock(m.draftCard(m.s.Drafts[di], width, indent), nil, di)
			}
		}
		old, nw := int(frag.OldPosition), int(frag.NewPosition)
		if split {
			for _, r := range pairs(frag, code, old, nw) {
				var locs []location
				if r.old > 0 {
					locs = append(locs, location{gh.SideLeft, r.old})
				}
				if r.new > 0 {
					locs = append(locs, location{gh.SideRight, r.new})
				}
				under(r, locs...)
			}
			continue
		}
		for i, l := range frag.Lines {
			r := row{kind: rowCode, op: l.Op, code: code[i], draft: -1}
			switch l.Op {
			case gitdiff.OpAdd:
				r.new = nw
				nw++
			case gitdiff.OpDelete:
				r.old = old
				old++
			default:
				r.old, r.new = old, nw
				old++
				nw++
			}
			side, line := r.anchor()
			under(r, location{side, line})
		}
	}
	return rows
}

// pairs lines a hunk up side by side: context with itself, and each run
// of deleted lines with the added lines that follow it.
func pairs(frag *gitdiff.TextFragment, code []ui.Line, old, nw int) []row {
	var out []row
	var dels, adds []int // line indices of the pending run
	flush := func() {
		for k := range max(len(dels), len(adds)) {
			r := row{kind: rowCode, split: true, draft: -1}
			if k < len(dels) {
				r.lop, r.lcode, r.old = gitdiff.OpDelete, code[dels[k]], old
				old++
			}
			if k < len(adds) {
				r.rop, r.code, r.new = gitdiff.OpAdd, code[adds[k]], nw
				nw++
			}
			r.op = map[bool]gitdiff.LineOp{true: gitdiff.OpAdd, false: gitdiff.OpDelete}[r.new > 0]
			out = append(out, r)
		}
		dels, adds = nil, nil
	}
	for i, l := range frag.Lines {
		switch l.Op {
		case gitdiff.OpDelete:
			if len(adds) > 0 {
				flush()
			}
			dels = append(dels, i)
		case gitdiff.OpAdd:
			adds = append(adds, i)
		default:
			flush()
			out = append(out, row{kind: rowCode, split: true, op: gitdiff.OpContext, lop: gitdiff.OpContext, rop: gitdiff.OpContext,
				old: old, new: nw, code: code[i], lcode: code[i], draft: -1})
			old++
			nw++
		}
	}
	flush()
	return out
}

// threads are the review threads on the file at p, as the tab shows it:
// none on the conflicts.
func (m *Model) threads(p string) []gh.Thread {
	if m.clash.on {
		return nil
	}
	return m.s.Threads(p)
}

func marks(ts []gh.Thread, ds []int) ui.Line {
	switch {
	case len(ds) > 0:
		return ui.L(ui.PendingBadge.Seg())
	case len(ts) == 0:
		return nil
	}
	for _, t := range ts {
		if !t.IsResolved {
			return ui.L(ui.OpenThread.Seg())
		}
	}
	return ui.L(ui.ResolvedBadge.Seg())
}

func (m *Model) highlighted(lang ui.Language, frag *gitdiff.TextFragment) []ui.Line {
	if c, ok := m.hl[frag]; ok {
		return c
	}
	c := highlightFragment(lang, frag)
	m.hl[frag] = c
	return c
}

func (m *Model) gutterWidth(f *gitdiff.File) int {
	maxLine := int64(1)
	for _, fr := range f.TextFragments {
		maxLine = max(maxLine, fr.OldPosition+fr.OldLines, fr.NewPosition+fr.NewLines)
	}
	if all := m.wholeHunk(f); all != nil {
		maxLine = max(all.OldLines, all.NewLines)
	}
	m.numW = len(strconv.FormatInt(maxLine, 10))
	if m.zen.on {
		return 1 + m.numW + 3
	}
	return 1 + m.numW + 1 + m.numW + 3 // mark, old, sp, new, " ± "
}

// ---- cards ----

func card(colour color.Color, width, indent int, body []string) []string {
	inner := max(20, width-indent-4)
	box := ui.Panel{Edge: colour, PadX: 1}.Render(body, inner+4)
	lines := strings.Split(box, "\n")
	for i, l := range lines {
		lines[i] = strings.Repeat(" ", indent) + l
	}
	return lines
}

func (m *Model) cardInner(width, gw int) int { return max(20, width-gw-4) }

func (m *Model) threadCard(t gh.Thread, width, gw int) []string {
	inner := m.cardInner(width, gw)
	badge := ui.OpenThread
	switch {
	case t.IsResolved:
		badge = ui.ResolvedBadge
	case t.IsOutdated:
		badge = ui.OutdatedBadge
	}
	where := fmt.Sprintf("L%d", t.Line)
	if t.StartLine > 0 && t.StartLine != t.Line {
		where = fmt.Sprintf("L%d–%d", t.StartLine, t.Line)
	}
	if t.Line == 0 {
		where = "outdated · no longer in diff"
	}
	head := ui.L(badge.Long(), ui.S("  "+where, ui.Dim), ui.S("  "+ui.Plural(len(t.Comments), "comment"), ui.Dim))
	expanded := m.expanded[t.ID] || (!t.IsResolved && !m.collapsed[t.ID])
	if m.zen.on {
		expanded = m.zen.opened[t.ID]
	}
	if !expanded {
		first := ""
		if len(t.Comments) > 0 {
			c := t.Comments[0]
			first = "@" + c.Author + ": " + strings.Join(strings.Fields(c.Body), " ")
		}
		l := ui.L(ui.Gap(gw), badge.Seg(), ui.S(" "+first, ui.Dim.Italic(true)), ui.S(fmt.Sprintf("  (%d)", len(t.Comments)), ui.Dim))
		return []string{l.Render(width, nil)}
	}
	body := []string{head.Render(inner, nil)}
	for _, c := range t.Comments {
		body = append(body, "", ui.Byline(c.Author, c.CreatedAt).Render(inner, nil))
		body = append(body, m.markdown(t).Lines(c.Body, inner)...)
	}
	help := []ui.HelpItem{{Key: ui.K.Write.Reply.Label(), Desc: "reply"}}
	if _, ok := t.Latest(); ok {
		help = append(help, ui.HelpItem{Key: ui.K.Write.Edit.Label(), Desc: "edit yours"})
	}
	help = append(help, ui.HelpItem{Key: ui.K.Mark.Done.Label(), Desc: map[bool]string{true: "reopen", false: "resolve"}[t.IsResolved]}, ui.HelpItem{Key: ui.K.Diff.FoldThread.Label(), Desc: "collapse"})
	body = append(body, "", ui.HelpLine(help, inner).Render(inner, nil))
	return card(badge.Color, width, gw, body)
}

func (m *Model) draftCard(d gh.DraftThread, width, gw int) []string {
	inner := m.cardInner(width, gw)
	body := []string{ui.L(ui.PendingBadge.Long(), ui.S("  submitted with your review (S)", ui.Dim)).Render(inner, nil)}
	body = append(body, ui.Markdown{Repo: m.s.PR.RepoURL(), Path: d.Path, Was: m.newLines(d)}.Lines(d.Body, inner)...)
	body = append(body, ui.HelpLine([]ui.HelpItem{{Key: ui.K.Write.Edit.Label(), Desc: "edit"}, {Key: ui.K.Write.Discard.Label(), Desc: "discard"}}, inner).Render(inner, nil))
	return card(ui.Yellow, width, gw, body)
}

// markdown draws a thread's comments.
func (m *Model) markdown(t gh.Thread) ui.Markdown {
	return ui.Markdown{Repo: m.s.PR.RepoURL(), Path: t.Path, Was: t.Was()}
}

// newLines is the lines a pending comment is on, for a suggested change in
// it to replace. None for lines that were deleted.
func (m *Model) newLines(d gh.DraftThread) []string {
	if d.Side == gh.SideLeft {
		return nil
	}
	from := d.Line
	if d.StartLine > 0 {
		from = d.StartLine
	}
	var out []string
	for _, f := range m.s.Files {
		if f.NewName != d.Path {
			continue
		}
		for _, frag := range f.TextFragments {
			n := int(frag.NewPosition)
			for _, l := range frag.Lines {
				if l.Op == gitdiff.OpDelete {
					continue
				}
				if n >= from && n <= d.Line {
					out = append(out, strings.TrimRight(l.Line, "\r\n"))
				}
				n++
			}
		}
	}
	return out
}

func dirOf(p string) string {
	d := path.Dir(p)
	if d == "." {
		return ""
	}
	return d
}

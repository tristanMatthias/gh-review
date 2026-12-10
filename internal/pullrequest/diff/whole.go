package diff

import (
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/bluekeyes/go-gitdiff/gitdiff"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/session"
	"github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// The whole file around its changes: the file as it is on the branch is
// fetched when it's first shown, and laid out as one long hunk. Until it's
// here, and if it can't be had, the diff shows as usual.

var wholeSetting = state.Setting[bool]{Key: "diff.wholeFile"}

// whole is the files fetched, and the hunks made of them.
type whole struct {
	on    bool
	text  map[string]*contents // by commit and path
	hunks map[*gitdiff.File]*gitdiff.TextFragment
}

type contents struct {
	lines   []string
	err     error
	loading bool
}

// WholeMsg is a file's contents, for the diff of S.
type WholeMsg struct {
	S    *session.Session
	key  string
	text string
	err  error
}

func (m *Model) toggleWhole() tea.Cmd {
	m.whole.on = !m.whole.on
	wholeSetting.Set(m.whole.on)
	return ui.Toast(map[bool]string{true: "whole file", false: "changes only"}[m.whole.on])
}

// partial is whether there's more of the file than its diff: not if it's
// new or deleted, when the diff has every line.
func partial(f *gitdiff.File) bool {
	return !f.IsNew && !f.IsDelete && !f.IsBinary && len(f.TextFragments) > 0
}

func (m *Model) wholeKey(f *gitdiff.File) string { return m.s.PR.HeadSHA + ":" + f.NewName }

// Fetch gets the contents of the file on screen, if they're wanted and
// aren't here.
func (m *Model) Fetch() tea.Cmd {
	m.ensure()
	if !m.whole.on || len(m.s.Files) == 0 || m.s.PR.HeadSHA == "" {
		return nil
	}
	f := m.s.Files[m.file]
	key := m.wholeKey(f)
	if !partial(f) || m.whole.text[key] != nil {
		return nil
	}
	m.whole.text[key] = &contents{loading: true}
	s, repo, sha, path := m.s, m.s.PR.Repo, m.s.PR.HeadSHA, f.NewName
	return func() tea.Msg {
		text, err := s.GH.File(repo, sha, path)
		return WholeMsg{s, key, text, err}
	}
}

func (m *Model) fetched(msg WholeMsg) tea.Cmd {
	c := &contents{err: msg.err, lines: strings.Split(strings.TrimSuffix(msg.text, "\n"), "\n")}
	m.whole.text[msg.key] = c
	if c.err == nil && len(m.s.Files) > 0 {
		if f := m.s.Files[m.file]; m.wholeKey(f) == msg.key && m.wholeHunk(f) == nil {
			c.err = errors.New("it has changed since the diff: R to refresh")
		}
	}
	if c.err != nil {
		return ui.Fail(fmt.Errorf("couldn't show the whole file: %w", c.err))
	}
	return nil
}

// wholeHunk is all of f as one hunk, or nil if it isn't to be shown, isn't
// here yet, or doesn't match the diff.
func (m *Model) wholeHunk(f *gitdiff.File) *gitdiff.TextFragment {
	if !m.whole.on || !partial(f) {
		return nil
	}
	if h, ok := m.whole.hunks[f]; ok {
		return h
	}
	c := m.whole.text[m.wholeKey(f)]
	if c == nil || c.loading || c.err != nil {
		return nil
	}
	h := wholeFragment(f, c.lines)
	m.whole.hunks[f] = h
	return h
}

// wholeFragment is f's hunks joined up by the lines between them; nil if
// the lines aren't the file the hunks are of.
func wholeFragment(f *gitdiff.File, lines []string) *gitdiff.TextFragment {
	out := &gitdiff.TextFragment{OldPosition: 1, NewPosition: 1}
	at := 0 // lines of the file taken
	add := func(l gitdiff.Line) {
		out.Lines = append(out.Lines, l)
		if l.Op != gitdiff.OpAdd {
			out.OldLines++
		}
		if l.Op != gitdiff.OpDelete {
			out.NewLines++
		}
	}
	upTo := func(n int) bool {
		for ; at < n && at < len(lines); at++ {
			add(gitdiff.Line{Op: gitdiff.OpContext, Line: lines[at] + "\n"})
		}
		return at == n
	}
	for _, frag := range f.TextFragments {
		from := int(frag.NewPosition) - 1
		if frag.NewLines == 0 { // only deletions: they come after that line
			from++
		}
		if !upTo(from) {
			return nil
		}
		for _, l := range frag.Lines {
			if l.Op != gitdiff.OpDelete {
				if at >= len(lines) || strings.TrimRight(l.Line, "\r\n") != strings.TrimRight(lines[at], "\r") {
					return nil
				}
				at++
			}
			add(l)
		}
	}
	upTo(len(lines))
	return out
}

// inDiff is whether a line is in one of f's hunks: GitHub only takes
// comments on those.
func inDiff(f *gitdiff.File, side gh.Side, line int) bool {
	for _, frag := range f.TextFragments {
		from, n := frag.NewPosition, frag.NewLines
		if side == gh.SideLeft {
			from, n = frag.OldPosition, frag.OldLines
		}
		if int64(line) >= from && int64(line) < from+n {
			return true
		}
	}
	return false
}

// commentable is whether row i takes a comment.
func (m *Model) commentable(i int) bool {
	side, line := m.rows[i].anchor()
	return m.rows[i].kind != rowCode || inDiff(m.s.Files[m.file], side, line)
}

// stayOn keeps the cursor on the line it was on, at the same height, when
// the rows around it have changed.
func (m *Model) stayOn(was row, up int) {
	if was.kind != rowCode {
		return
	}
	side, line := was.anchor()
	best, off := -1, 0
	for i, r := range m.rows {
		if r.kind != rowCode {
			continue
		}
		if r.at(side, line) {
			best = i
			break
		}
		if s, l := r.anchor(); s == side && (best < 0 || abs(l-line) < off) {
			best, off = i, abs(l-line)
		}
	}
	if best >= 0 {
		m.code().Set(best)
		m.code().ScrollTo(best - up)
	}
}

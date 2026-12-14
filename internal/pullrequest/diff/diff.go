// Package diff is the "Files changed" tab: a file tree and a syntax-highlighted
// diff where you can comment on lines and ranges, and reply to and resolve
// threads in place.
package diff

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/bluekeyes/go-gitdiff/gitdiff"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/session"
	"github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

type Model struct {
	s          *session.Session
	file       int
	rows       []row
	scroll     ui.List // the code view
	tree       ui.List // the sidebar; its cursor follows m.file
	built      [9]int  // file, width, session version, fold version, theme version, split, whole file, conflicts, their view
	hl         map[*gitdiff.TextFragment][]ui.Line
	expanded   ui.Folds // resolved threads opened by the user
	collapsed  ui.Folds // unresolved threads folded by the user
	folds      int
	visual     int // anchor row of a range selection, -1 when off
	xoff       int
	hideTree   bool
	hideViewed bool // files marked viewed are left out of the list
	treeMode   int  // index into layouts
	picked     bool // a file has been chosen (else ensure picks the first unviewed)
	numW       int
	w, h       int

	inTree bool // keys go to the file list, not the diff
	split  bool // old and new side by side
	vim    bool // digits are counts ("10j"), not tab numbers

	keys       ui.KeyState
	prompt     ui.Input
	promptKind string // "/" or "?" (search), ":" (command), "filter" (file list); "" when closed
	search     string // the last search, for n/N
	searchBack bool   // it was a ? search
	filter     string // narrows the file list

	whole    whole
	zen      zen
	clash    clash
	read     map[string]*readFile // by path; loaded when first needed
	numbered map[*gitdiff.File]*fileLines
	unsaved  bool // read something since it was last saved
	saved    time.Time
	// the progress bar's last move: when, and from how many lines if a
	// file was marked
	moved  time.Time
	marked bool
	from   int
}

// Remembered across PRs and runs.
var (
	hideTreeSetting   = state.Setting[bool]{Key: "diff.hideTree"}
	hideViewedSetting = state.Setting[bool]{Key: "diff.hideViewed"}
	treeModeSetting   = state.Setting[int]{Key: "diff.treeMode"}
	splitSetting      = state.Setting[bool]{Key: "diff.split"}
	vimSetting        = state.Setting[bool]{Key: "diff.vim"}
)

func (m *Model) toggleHideViewed() tea.Cmd {
	m.hideViewed = !m.hideViewed
	hideViewedSetting.Set(m.hideViewed)
	m.tree.Top()
	m.revealFile()
	return ui.Toast(map[bool]string{true: "viewed files hidden", false: "showing all files"}[m.hideViewed])
}

func (m *Model) toggleSplit() tea.Cmd {
	if m.clash.on {
		m.clash.unified = !m.clash.unified
		return ui.Toast(map[bool]string{false: "side by side", true: "one above the other"}[m.clash.unified])
	}
	m.split = !m.split
	splitSetting.Set(m.split)
	if m.split && m.diffW() < splitMinW {
		return ui.Toast("side by side needs a wider window; showing it when there's room")
	}
	return ui.Toast(map[bool]string{true: "side by side", false: "unified"}[m.split])
}

func New(s *session.Session) *Model {
	p := ui.TextInput()
	p.Prompt = ""
	return &Model{s: s, numbered: map[*gitdiff.File]*fileLines{}, visual: -1, built: [9]int{-1}, prompt: p,
		whole:    whole{on: wholeSetting.Get(false), text: map[string]*contents{}, hunks: map[*gitdiff.File]*gitdiff.TextFragment{}},
		hideTree: hideTreeSetting.Get(false), hideViewed: hideViewedSetting.Get(false), treeMode: treeModeSetting.Get(0) % len(layouts),
		split: splitSetting.Get(false), vim: vimSetting.Get(false),
		hl: map[*gitdiff.TextFragment][]ui.Line{}, expanded: ui.Folds{}, collapsed: ui.Folds{}}
}

// The file list and the diff are panels with keys of their own, so the
// same keys (j/k, /, g/G) move within whichever has focus. h and l move
// between them, as do ctrl+h and ctrl+l, and ctrl+w swaps.
//
// The diff's motions follow vim: counts ("10j", "3]c", "42G" in vim
// mode), {/} for blocks, ]c/[c for changes, ]]/[[ for hunks, / and ? to
// search, : for commands.
var diffKeys = ui.Keymap[*Model]{
	{Key: ui.K.Nav.Down, Count: true, Label: "j/k", Help: "move", Icon: "↕️", Doc: "Moves line by line through the diff, stopping on threads too. In [vim mode](#diff-command), a count moves that many lines: `10j`.", Do: func(m *Model) tea.Cmd { m.step(1); return nil }},
	{Key: ui.K.Nav.Up, Count: true, Hidden: true, Do: func(m *Model) tea.Cmd { m.step(-1); return nil }},
	{Key: ui.K.Nav.HalfDown, Count: true, Label: "^d/^u", Help: "half page", Icon: "⏬", Doc: "Moves half a screen at a time; `ctrl+u` goes back up. `ctrl+f` and `ctrl+b` move a whole screen, and `ctrl+e` and `ctrl+y` scroll a line without moving the cursor.", Hidden: true, Do: func(m *Model) tea.Cmd { m.jump(m.paneH() / 2); return nil }},
	{Key: ui.K.Nav.HalfUp, Count: true, Hidden: true, Do: func(m *Model) tea.Cmd { m.jump(-m.paneH() / 2); return nil }},
	{Key: ui.K.Diff.PageDown, Count: true, Hidden: true, Do: func(m *Model) tea.Cmd { m.jump(m.paneH()); return nil }},
	{Key: ui.K.Diff.PageUp, Count: true, Hidden: true, Do: func(m *Model) tea.Cmd { m.jump(-m.paneH()); return nil }},
	{Key: ui.K.Diff.LineDown, Count: true, Hidden: true, Do: func(m *Model) tea.Cmd { m.scrollBy(1); return nil }},
	{Key: ui.K.Diff.LineUp, Count: true, Hidden: true, Do: func(m *Model) tea.Cmd { m.scrollBy(-1); return nil }},
	{Key: ui.K.Nav.Top, Label: "g/G", Help: "top / bottom", Icon: "⏫", Doc: "Jumps to the top or the end of the file (`gg` works too). With a count, `G` goes to that line of the file: `42G`, or `:42`.", Hidden: true, Do: func(m *Model) tea.Cmd { m.jump(-1 << 20); return nil }},
	{Key: ui.K.Nav.Bottom, Hidden: true, Do: func(m *Model) tea.Cmd {
		if m.keys.N > 0 {
			return m.gotoLine(m.keys.N)
		}
		m.jump(1 << 20)
		return nil
	}},
	{Key: ui.K.Diff.BlockDown, Count: true, Label: "{/}", Help: "block", Icon: "🧱", Doc: "Jumps to the next blank line, like vim's paragraph motion: through code a block at a time. `{` jumps back.", Do: func(m *Model) tea.Cmd { m.paragraph(1); return nil }},
	{Key: ui.K.Diff.BlockUp, Count: true, Hidden: true, Do: func(m *Model) tea.Cmd { m.paragraph(-1); return nil }},
	{Key: ui.K.Diff.NextChange, Count: true, Label: "]c/[c", Help: "change", Icon: "🎯", Doc: "Jumps to the next run of added or deleted lines, as in vim's diff mode. `[c` jumps back.", Do: func(m *Model) tea.Cmd { return m.nextChange(1) }},
	{Key: ui.K.Diff.PrevChange, Count: true, Hidden: true, Do: func(m *Model) tea.Cmd { return m.nextChange(-1) }},
	{Key: ui.K.Diff.NextHunk, Count: true, Label: "]]/[[", Help: "hunk", Icon: "🧩", Doc: "Jumps to the next hunk, the `@@` sections of the diff. `[[` jumps back.", Do: func(m *Model) tea.Cmd { return m.nextHunk(1) }},
	{Key: ui.K.Diff.PrevHunk, Count: true, Hidden: true, Do: func(m *Model) tea.Cmd { return m.nextHunk(-1) }},
	{Key: ui.K.Diff.Center, Label: "zz/zt/zb", Help: "scroll to cursor", Icon: "🎚️", Hidden: true, Doc: "Scrolls so the cursor's line is in the middle of the screen (`zz`), at the top (`zt`) or at the bottom (`zb`).", Do: func(m *Model) tea.Cmd { m.place(2); return nil }},
	{Key: ui.K.Diff.ScrollTop, Hidden: true, Do: func(m *Model) tea.Cmd { m.place(0); return nil }},
	{Key: ui.K.Diff.ScrollBottom, Hidden: true, Do: func(m *Model) tea.Cmd { m.place(1); return nil }},
	{Key: ui.K.Nav.Left, Label: "h/l", Help: "scroll sideways", Icon: "↔️", Doc: "Scrolls long lines left and right; `0` and `$` go to the start and the end. At the left edge, `h` moves to the file list.", Hidden: true, Do: func(m *Model) tea.Cmd {
		if m.xoff == 0 && m.hasList() {
			m.inTree = true
			return nil
		}
		m.xoff = max(0, m.xoff-8)
		return nil
	}},
	{Key: ui.K.Nav.Right, Hidden: true, Do: func(m *Model) tea.Cmd { m.xoff += 8; return nil }},
	{Key: ui.K.Diff.LineStart, Hidden: true, Do: func(m *Model) tea.Cmd { m.xoff = 0; return nil }},
	{Key: ui.K.Diff.LineEnd, Hidden: true, Do: func(m *Model) tea.Cmd { m.xoff = max(0, m.longest()-m.codeW()+1); return nil }},
	{Key: ui.K.List.Search, Help: "search", Icon: "🔎", ShotType: "limit", Doc: "Searches the file as you type; `enter` keeps the search. `n` goes to the next match and `N` to the one before.", Do: func(m *Model) tea.Cmd { return m.openPrompt("/") }},
	{Key: ui.K.Find.Next, Count: true, Hidden: true, When: func(m *Model) bool { return m.search != "" }, Do: func(m *Model) tea.Cmd { return m.findNext(!m.searchBack) }},
	{Key: ui.K.Find.Prev, Count: true, Hidden: true, When: func(m *Model) bool { return m.search != "" }, Do: func(m *Model) tea.Cmd { return m.findNext(m.searchBack) }},
	{Key: ui.K.Write.Comment, Help: "comment", Icon: "💬", When: (*Model).commenting, Do: (*Model).commentLine, Shot: "pr-line-comment", ShotType: "Can we read this from the environment instead?", Doc: "Comments on the selected line. **add to review** (`ctrl+s`) queues it as a pending comment that goes out when you [submit your review](@pullrequest); **post now** (`ctrl+p`) sends it straight away. Use `v` first to comment on a range."},
	{Key: ui.K.Diff.Range, Help: "select range", Icon: "📏", ShotThen: []string{"j", "j", "c"}, When: (*Model).commenting, Do: func(m *Model) tea.Cmd {
		m.visual = map[bool]int{true: -1, false: m.scroll.Cursor}[m.visual >= 0]
		return nil
	}, Shot: "pr-select-range", Featured: "Select a few lines and comment on all of them, like on github.com.", ShotType: "These three lines could be one strings.Cut call.", Doc: "Starts a line range at the cursor: move with `j`/`k` to extend it, then `c` to comment on the whole range. `esc` cancels."},
	{Key: ui.K.Write.Reply, Help: "reply", Icon: "↩️", When: (*Model).onThread, Do: (*Model).reply, Shot: "pr-diff-reply", Doc: "Replies to the thread under the cursor, right in the diff."},
	{Key: ui.K.Write.Edit, Help: "edit", Icon: "✏️", When: (*Model).canEdit, Do: (*Model).edit, ShotSetup: []string{"j", "c", "N", "i", "t", "ctrl+s"},
		Doc: "Edits your latest comment in the thread under the cursor, or a pending comment you haven't submitted yet. `ctrl+s` saves, `esc` cancels."},
	{Key: ui.K.Mark.Viewed, Help: "viewed", Icon: "👀", Doc: "On a thread: marks its latest reply viewed with a 👀, as in [Inbox](@inbox). Press again to undo.", When: func(m *Model) bool { return !m.onCode() && m.onThread() }, Do: func(m *Model) tea.Cmd {
		t := m.cur().thread
		last := t.Comments[len(t.Comments)-1]
		return m.s.React(last.ID, gh.ReactEyes, !last.Mine.Has(gh.ReactEyes))
	}},
	{Key: ui.K.Mark.Done, Help: "resolve", Icon: "✅", Doc: "Resolves the thread under the cursor, or reopens it. Resolved threads fold to one line.", When: (*Model).onThread, Do: func(m *Model) tea.Cmd { return m.s.ToggleResolved(*m.cur().thread) }},
	{Key: ui.K.Diff.FoldThread, Help: "fold", Icon: "📁", Doc: "Folds the thread under the cursor to one line, or unfolds it.", When: (*Model).onThread, Do: (*Model).toggleFold},
	{Key: ui.K.Write.Discard, Help: "discard draft", Icon: "🗑️", Doc: "Deletes a pending comment you added to your review but haven't submitted.", ShotSetup: []string{"j", "c", "N", "i", "t", "ctrl+s"}, When: func(m *Model) bool { return m.cur() != nil && m.cur().draft >= 0 },
		Do: func(m *Model) tea.Cmd { return m.s.DropDraft(m.cur().draft) }},
	{Key: ui.K.Nav.Cancel, Help: "cancel range", Icon: "✖️", Doc: "Drops the range you're selecting.", ShotSetup: []string{"j", "v", "j", "j"}, When: func(m *Model) bool { return m.visual >= 0 }, Do: func(m *Model) tea.Cmd { m.visual = -1; return nil }},
	{Key: ui.K.Nav.Cancel, Hidden: true, When: func(m *Model) bool { return m.search != "" }, Do: func(m *Model) tea.Cmd { m.search = ""; return nil }},
}

// treeKeys work in the file list.
var treeKeys = ui.Keymap[*Model]{
	{Key: ui.K.Nav.Down, Count: true, Label: "j/k", Help: "pick a file", Icon: "👆", Doc: "In the file list, moves from file to file, showing each in the diff as you go.", Do: func(m *Model) tea.Cmd { m.stepList(1); return nil }},
	{Key: ui.K.Nav.Up, Count: true, Hidden: true, Do: func(m *Model) tea.Cmd { m.stepList(-1); return nil }},
	{Key: ui.K.Nav.Top, Hidden: true, Do: func(m *Model) tea.Cmd { m.stepList(-1 << 20); return nil }},
	{Key: ui.K.Nav.Bottom, Hidden: true, Do: func(m *Model) tea.Cmd { m.stepList(1 << 20); return nil }},
	{Key: ui.K.Nav.Into, Label: "⏎/l", Help: "open file", Icon: "📂", Doc: "Moves into the diff of the file you picked, so `j`/`k` move through its lines. `h` comes back to the list.", Do: func(m *Model) tea.Cmd { m.inTree = false; return nil }},
	{Key: ui.K.List.Search, Help: "find file", Icon: "🔍", ShotType: "lim", Doc: "Narrows the file list to paths containing what you type. `enter` keeps the filter; `esc` clears it.", Do: func(m *Model) tea.Cmd { return m.openPrompt("filter") }},
	{Key: ui.K.Nav.Cancel, Help: "clear filter", Icon: "🧹", ShotSetup: []string{"/", "l", "i", "m", "enter"}, Doc: "Clears the file list's filter.", When: func(m *Model) bool { return m.filter != "" }, Do: func(m *Model) tea.Cmd { m.filter = ""; m.revealFile(); return nil }},
	{Key: ui.K.Nav.Cancel, Hidden: true, When: func(m *Model) bool { return m.zen.on }, Do: func(m *Model) tea.Cmd { m.inTree = false; return nil }},
}

// sharedKeys work in either panel.
var sharedKeys = ui.Keymap[*Model]{
	{Key: ui.K.Panes.Switch, Label: "^w", Help: "switch panel", Icon: "🪟", Doc: "Moves between the file list and the diff. `ctrl+h` goes to the list and `ctrl+l` to the diff, as do `h` at the diff's left edge and `l` in the list.", When: (*Model).hasList, Do: func(m *Model) tea.Cmd { m.inTree = !m.inTree; return nil }},
	{Key: ui.K.Panes.Left, Hidden: true, When: (*Model).hasList, Do: func(m *Model) tea.Cmd { m.inTree = true; return nil }},
	{Key: ui.K.Panes.Right, Hidden: true, Do: func(m *Model) tea.Cmd { m.inTree = false; return nil }},
	{Key: ui.K.Diff.NextUnviewed, Help: "next unviewed", Icon: "⏭️", Doc: "Moves to the next file you haven't marked viewed. `p` goes to the previous one. (After a [search](#diff-search), `n` goes to the next match instead, until `esc`.)", Label: "n/p", Do: func(m *Model) tea.Cmd { return m.stepFile(1, true) }},
	{Key: ui.K.Diff.PrevUnviewed, Hidden: true, Do: func(m *Model) tea.Cmd { return m.stepFile(-1, true) }},
	{Key: ui.K.Diff.NextFile, Help: "any file", Icon: "🗂️", Doc: "Moves to the next file, viewed or not. `K` goes to the previous one.", Label: "J/K", Do: func(m *Model) tea.Cmd { return m.stepFile(1, false) }},
	{Key: ui.K.Diff.PrevFile, Hidden: true, Do: func(m *Model) tea.Cmd { return m.stepFile(-1, false) }},
	{Key: ui.K.Diff.FileViewed, Help: "viewed", Icon: "☑️", When: func(m *Model) bool { return len(m.files()) > 0 && m.s.Detail != nil && !m.clash.on }, Do: (*Model).toggleViewed, Shot: "pr-file-viewed", Featured: "Tick off files as you go. It's GitHub's own checkbox, so the web stays in sync.", Doc: "Marks the current file viewed, the same checkbox as on github.com, so it stays in sync with the web. Viewed files are ticked in the file list, and `n`/`p` skip them."},
	{Key: ui.K.Diff.Split, Help: "side by side", Icon: "🪞", Do: (*Model).toggleSplit, Shot: "pr-files-split", Featured: "Read a change side by side, old on the left and new on the right.", Doc: "Shows the old and new file side by side instead of one above the other. Press `s` again to go back. gh-review remembers this choice; on a narrow window it shows the unified diff until there's room."},
	{Key: ui.K.Diff.WholeFile, Help: "whole file", Icon: "🔭", When: func(m *Model) bool { return !m.clash.on }, Do: (*Model).toggleWhole, Shot: "pr-files-whole", ShotSetup: []string{"J", "J"}, Featured: "See the whole file around a change, not just the few lines GitHub shows.",
		Doc: "Shows the whole file, with its changes in place, instead of only the lines around each change. The line you're on stays put. `]c` and `[c` jump between the changes, and `/` searches all of it. Press `f` again to go back; gh-review remembers this choice. GitHub only takes comments on lines that are in the diff."},
	{Key: ui.K.Diff.Layout, Help: "tree view", Icon: "🌲", When: (*Model).listing, Do: (*Model).cycleLayout, Shot: "pr-files-tree-view", Doc: "Cycles the file list between a directory tree and a flat list of paths."},
	{Key: ui.K.Diff.HideViewed, Help: "hide viewed", Icon: "🙈", When: (*Model).listing, Do: (*Model).toggleHideViewed, ShotSetup: []string{"m"},
		Doc: "Hides the files you've marked viewed from the file list, so only what's left to review is there. Press `H` again to show them all. gh-review remembers this choice."},
	{Key: ui.K.Diff.Tree, Help: "tree", Icon: "🫥", Do: func(m *Model) tea.Cmd {
		if m.zen.on { // a drawer there, open while you're in it
			m.inTree = !m.inTree
			m.revealFile()
			return nil
		}
		m.hideTree = !m.hideTree
		hideTreeSetting.Set(m.hideTree)
		m.inTree = m.inTree && !m.hideTree
		return nil
	}, Shot: "pr-files-no-tree", Doc: "Hides the file list to give the diff the full width. Press `t` again to bring it back."},
	{Key: ui.K.Diff.Conflicts, Help: "conflicts", Icon: "⚠️", When: (*Model).conflicting, Do: (*Model).toggleConflicts, Shot: "pr-files-conflicts", ShotSetup: onConflicts,
		Featured: "See where a pull request conflicts with its branch, side by side, before you merge.",
		Doc:      "When GitHub says the pull request has conflicts with its base branch, shows only the files that conflict, and in each, every conflict: the base branch on the left and the pull request on the right, named by their branches. `]]` and `[[` jump from one conflict to the next, `J` and `K` from file to file, and `b` compares each side with the base, the commit the branch was made from. Files deleted on one side, moved apart or binary are listed with why. Press `C` again, or `esc`, to go back to the files.\n\ngh-review works the conflicts out from GitHub alone, with no clone: it merges each file changed on both sides, as git would. It checks the first 20 such files; conflicting files are marked `⚠` in the file list."},
	{Key: ui.K.Diff.ConflictBase, Help: "compare with base", Icon: "🧬", When: func(m *Model) bool { return m.clash.on && m.s.Conflicts != nil }, Do: (*Model).cycleClashView, ShotSetup: append(slices.Clone(onConflicts), ui.K.Diff.Conflicts.Press()...),
		Doc: "In the [conflicts](#pr-files-conflicts), changes what's compared: the base branch against the pull request, then each of them against the base, the commit the pull request's branch was made from, to see what each side did."},
	{Key: ui.K.Nav.Cancel, Hidden: true, When: func(m *Model) bool { return m.clash.on }, Do: func(m *Model) tea.Cmd { m.ShowConflicts(false); return nil }},
	{Key: ui.K.Diff.Command, Help: "command", Icon: "⌨️", ShotType: "set vim", Doc: "Runs a command, as in vim:\n\n- `:42` goes to line 42\n- `:set vim` turns on **vim mode**, where digits are counts: `10j`, `3]c`, `42G`. (Without it, `1` and `2` switch tabs.) `:set novim` turns it off.\n- `:set split` and `:set nosplit` switch [side by side](#pr-files-split)\n\ngh-review remembers vim mode.", Do: func(m *Model) tea.Cmd { return m.openPrompt(":") }},
}

// onConflicts goes to a pull request that conflicts, for screenshots.
var onConflicts = slices.Concat(ui.K.App.GoTo.Press(), strings.Split("acme/infra#88", ""), ui.K.Nav.Enter.Press(), []string{"2"})

// ---- lifecycle ----

func (m *Model) SetSize(w, h int) { m.w, m.h = w, h; m.prompt.SetWidth(max(10, w-4)) }

// Shots are the tagged keys. The file list's start from the list.
func (m *Model) Shots() []ui.Shot {
	out := append(diffKeys.Shots(m), sharedKeys.Shots(m)...)
	for _, s := range treeKeys.Shots(m) {
		s.Before = append([]string{"ctrl+h"}, s.Before...)
		out = append(out, s)
	}
	return out
}

func (m *Model) Help() []ui.HelpSection {
	m.ensure()
	list, diff := treeKeys.Section(m, "File list"), diffKeys.Section(m, "Diff")
	shared := sharedKeys.Section(m, "Files changed")
	if m.inTree {
		return []ui.HelpSection{list, shared, diff}
	}
	return []ui.HelpSection{diff, shared, list}
}

// Typing is true while a search or command is being typed.
func (m *Model) Typing() bool { return m.promptKind != "" }

// Handles reports whether the diff wants this key (so the parent can fall
// back to its own bindings otherwise).
func (m *Model) Update(msg tea.Msg) (tea.Cmd, bool) {
	m.ensure()
	m.inTree = m.inTree && m.hasList()
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if m.promptKind != "" {
			return m.updatePrompt(msg), true
		}
		m.zen.finish = false                   // any key puts the end card away
		if len(m.files()) > 0 && !m.clash.on { // reading the conflicts isn't reading the changes
			defer m.track(m.file, m.scroll.Cursor, msg)
		}
		km := diffKeys
		if m.inTree {
			km = treeKeys
		}
		counts := m.vim && !m.inTree
		if cmd, ok := km.HandleSeq(m, &m.keys, msg, counts); ok {
			return cmd, true
		}
		return sharedKeys.Handle(m, msg)
	case tea.PasteMsg:
		if m.promptKind != "" {
			return m.updatePrompt(msg), true
		}
	case ui.ClickMsg:
		switch msg.Kind {
		case "tree":
			m.inTree = true
			if i := m.tree.At(msg.Y); i < len(m.treeEntries()) && m.treeEntries()[i].file >= 0 {
				e := m.treeEntries()[i]
				if gx := ui.L(e.label[0]).Width(); msg.X >= gx && msg.X < gx+2 && m.s.Detail != nil {
					return m.mark(e.file), true // clicked the ✓/kind glyph
				}
				m.selectFile(e.file)
			}
		case ui.DrawerShade: // beside the file list, in zen mode
			m.inTree = false
		case "diff":
			m.inTree = false
			i := m.scroll.Offset() + msg.Y
			if i >= len(m.rows) {
				return nil, true
			}
			if !m.rows[i].selectable() {
				i = m.rows[i].block
			}
			m.code().Set(i)
			if msg.Double {
				switch {
				case m.onCode():
					return m.commentLine(), true
				case m.onThread():
					return m.toggleFold(), true
				}
			}
		}
		return nil, true
	case ui.WheelMsg:
		if msg.Kind == "tree" {
			m.tree.ScrollBy(msg.Delta)
			return nil, true
		}
		before := m.scroll.Cursor
		if m.code().Wheel(msg.Delta); m.scroll.Cursor != before {
			m.snap(1)
		}
		return nil, true
	}
	return nil, false
}

// Focus shows a file (and optionally a line) — used when jumping from the
// conversation.
func (m *Model) Focus(path string, line int, side gh.Side) {
	m.ShowConflicts(false)
	for i, f := range m.files() {
		if pathOf(f) == path {
			m.selectFile(i)
			break
		}
	}
	m.land(side, line)
}

// land puts the cursor on a line of the file on screen, if it's there.
func (m *Model) land(side gh.Side, line int) bool {
	m.inTree = false
	m.ensure()
	for i, r := range m.rows {
		if r.kind == rowCode && r.at(side, line) {
			m.code().Set(i)
			m.code().ScrollTo(max(0, i-m.paneH()/3))
			return true
		}
	}
	return false
}

// Goto shows the line a link goes to. One outside the diff needs the whole
// file, so that's shown.
func (m *Model) Goto(p gh.Place) (tea.Cmd, bool) {
	if len(m.files()) == 0 {
		return nil, false
	}
	if p.File == "" && p.Sum == "" {
		return nil, true // the tab will do
	}
	m.ShowConflicts(false)
	i := slices.IndexFunc(m.files(), func(f *gitdiff.File) bool { return pathOf(f) == p.File || pathSum(pathOf(f)) == p.Sum })
	if i < 0 {
		return ui.Toast("that file isn't in this pull request any more"), true
	}
	m.selectFile(i)
	if p.Line == 0 || m.land(p.Side, p.Line) {
		return nil, true
	}
	f := m.files()[i]
	if c := m.whole.text[m.wholeKey(f)]; partial(f) && (!m.whole.on || c == nil || c.loading) {
		m.whole.on = true // for now: what you chose with f is kept
		cmd := m.Fetch()
		if c := m.whole.text[m.wholeKey(f)]; c == nil || c.loading {
			return cmd, false
		}
		if m.land(p.Side, p.Line) { // it was here already
			return cmd, true
		}
	}
	return ui.Toast("that line isn't in the file any more"), true
}

// ---- state ----

func (m *Model) ensure() {
	if len(m.files()) == 0 {
		m.rows = nil
		return
	}
	if !m.picked { // open on the first file you haven't viewed yet
		m.picked = true
		o := m.order()
		m.file = o[0]
		if i := slices.IndexFunc(o, func(i int) bool { return !m.viewed(i) }); i >= 0 {
			m.file = o[i]
		}
	}
	m.file = max(0, min(m.file, len(m.files())-1))
	key := [9]int{m.file, m.diffW(), m.s.Version, m.folds, int(ui.ThemeVersion.Load()), b2i(m.splitOn()), b2i(m.wholeHunk(m.files()[m.file]) != nil), b2i(m.clash.on), m.clash.view}
	if key == m.built {
		return
	}
	var was row
	up := m.scroll.Cursor - m.scroll.Offset()
	if r := m.cur(); r != nil && key[0] == m.built[0] && key[6] != m.built[6] {
		was = *r
	} else {
		was.kind = rowHunk // nothing to stay on
	}
	if key[6] != m.built[6] {
		m.visual = -1 // its rows have moved
	}
	m.built = key
	m.rows = m.build(m.files()[m.file], m.diffW(), m.splitOn())
	m.code().Set(m.scroll.Cursor)
	m.snap(1)
	m.stayOn(was, up)
}

func (m *Model) selectFile(i int) {
	if len(m.files()) == 0 {
		return
	}
	i = max(0, min(i, len(m.files())-1))
	if i == m.file && m.built[0] == i {
		return
	}
	m.file, m.scroll, m.visual, m.xoff, m.picked = i, ui.List{}, -1, 0, true
	m.ensure()
	m.snap(1)
	if m.built[6] == 1 && !m.cur().changed() { // a whole file opens on its first change
		m.nextChange(1)
	}
	m.revealFile()
}

func (m *Model) viewed(i int) bool { return !m.clash.on && m.s.Viewed(pathOf(m.files()[i])) }

// toggleViewed marks the file viewed (and moves on to the next unviewed
// one, like GitHub) or unmarks it.
func (m *Model) toggleViewed() tea.Cmd {
	cmd := m.mark(m.file)
	switch {
	case !m.viewed(m.file):
	case !m.zen.on:
		m.stepFile(1, true)
	case !m.nextLeft():
		m.zen.finish, m.inTree = true, false
	}
	return cmd
}

func (m *Model) cur() *row {
	if m.scroll.Cursor < len(m.rows) {
		return &m.rows[m.scroll.Cursor]
	}
	return nil
}

func (m *Model) onCode() bool { r := m.cur(); return r != nil && r.kind == rowCode }

// commenting is whether the cursor is on a line that can be commented on:
// not in conflicts mode, whose lines aren't the diff's.
func (m *Model) commenting() bool { return m.onCode() && !m.clash.on }
func (m *Model) onThread() bool   { r := m.cur(); return r != nil && r.thread != nil }

func (m *Model) toggleFold() tea.Cmd {
	t := m.cur().thread
	if m.zen.on {
		m.zen.opened.Toggle(t.ID)
	} else if t.IsResolved {
		m.expanded.Toggle(t.ID)
	} else {
		m.collapsed.Toggle(t.ID)
	}
	m.folds++
	return nil
}

// ---- actions ----

func (m *Model) commentLine() tea.Cmd {
	end := m.scroll.Cursor
	start := end
	if m.visual >= 0 {
		start, end = min(m.visual, end), max(m.visual, end)
	}
	if !m.commentable(start) || !m.commentable(end) {
		return ui.Toast("GitHub only takes comments on lines in the diff")
	}
	last := m.rows[end]
	side, line := last.anchor()
	draft := gh.DraftThread{Path: pathOf(m.files()[m.file]), Line: line, Side: side}
	var ctx []string
	cw := ui.ComposerInner(m.w)
	for i := start; i <= end; i++ {
		r := m.rows[i]
		if r.kind != rowCode {
			continue
		}
		if s, l := r.anchor(); s == side && draft.StartLine == 0 {
			draft.StartLine = l
		}
		if len(ctx) < 6 {
			ctx = append(ctx, m.renderCode(r.unified(), cw, false))
		}
	}
	m.visual = -1
	where := fmt.Sprintf("%s:%d", draft.Path, draft.Line)
	if draft.StartLine != draft.Line {
		where = fmt.Sprintf("%s:%d-%d", draft.Path, draft.StartLine, draft.Line)
	}
	return ui.Compose(ui.ComposeRequest{
		Title:   "Comment on " + where,
		Context: ctx,
		Actions: []ui.ComposeAction{
			{Key: ui.K.Write.Send, Label: "add to review", Do: func(b string) tea.Cmd { draft.Body = b; m.zen.note(); return m.s.AddDraft(draft) }},
			{Key: ui.K.Write.PostNow, Label: "post now", Do: func(b string) tea.Cmd { draft.Body = b; m.zen.note(); return m.s.PostLine(draft) }},
		},
	})
}

// canEdit is whether the cursor is on a pending comment, or a thread with
// one of yours in it.
func (m *Model) canEdit() bool {
	r := m.cur()
	if r == nil {
		return false
	}
	if r.thread != nil {
		_, ok := r.thread.Latest()
		return ok
	}
	return r.draft >= 0
}

func (m *Model) edit() tea.Cmd {
	r := m.cur()
	if r.thread == nil {
		return m.s.EditDraft(r.draft)
	}
	c, _ := r.thread.Latest()
	return m.s.EditThreadComment(*r.thread, c)
}

func (m *Model) reply() tea.Cmd {
	t := *m.cur().thread
	var ctx []string
	if n := len(t.Comments); n > 0 {
		c := t.Comments[n-1]
		cw := ui.ComposerInner(m.w)
		ctx = append(ctx, ui.Byline(c.Author, c.CreatedAt).Render(cw, nil))
		for _, l := range m.markdown(t).Lines(c.Body, cw-2) {
			ctx = append(ctx, ui.Dim.Render("│ ")+l)
		}
	}
	return ui.Compose(ui.ComposeRequest{
		Title:   fmt.Sprintf("Reply on %s:%d", t.Path, t.Line),
		Context: ctx,
		Actions: []ui.ComposeAction{
			{Key: ui.K.Write.Send, Label: "reply", Do: func(b string) tea.Cmd { m.zen.note(); return m.s.Reply(t.ID, b) }},
		},
	})
}

// ---- layout ----

func (m *Model) treeW() int {
	if m.hideTree || m.zen.on || m.w < 80 {
		return 0
	}
	return max(24, min(44, m.w/4))
}
func (m *Model) diffW() int {
	if m.zen.on {
		return min(m.w, map[bool]int{true: zenWidthSplit, false: zenWidth}[m.split])
	}
	return m.w - m.treeW() - (min(1, m.treeW()))
}

// hasList is whether there's a file list to go to: beside the diff, or
// in zen mode a drawer that's open while you're in it.
func (m *Model) hasList() bool { return m.zen.on || m.treeW() > 0 }

// listing is whether the file list can be rearranged: not while it's shut.
func (m *Model) listing() bool { return !m.zen.on || m.inTree }

// treeH is the file list's height.
func (m *Model) treeH() int {
	if m.zen.on {
		return ui.Drawer{}.BodyH(m.h)
	}
	return m.h
}

// paneH is the diff's height: the screen less its header, and less the
// prompt line while one is open.
// code is the code view's list, laid out for the current rows and pane.
func (m *Model) code() *ui.List { return m.scroll.Sync(len(m.rows), m.paneH()) }

func (m *Model) paneH() int {
	if m.zen.on {
		return max(1, m.h-zenChrome)
	}
	return max(1, m.h-1-b2i(m.statusShown()))
}

// splitMinW is the narrowest diff that's shown side by side.
const splitMinW = 100

func (m *Model) splitOn() bool {
	split := m.split
	if m.clash.on {
		split = !m.clash.unified // conflicts are side by side, unless you say
	}
	return split && m.diffW() >= splitMinW
}

func sign(d int) int {
	if d < 0 {
		return -1
	}
	return 1
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ---- view ----

func (m *Model) View() *lipgloss.Layer {
	m.ensure()
	root := ui.Canvas(m.h)
	if m.clash.on && len(m.files()) == 0 {
		return root.AddLayers(lipgloss.NewLayer(m.clashEmpty().Render(m.w, nil)).Y(1))
	}
	if len(m.files()) == 0 {
		if m.s.Loading() { // the file tree beside the code, still to come
			tw := min(32, m.w/4)
			var code []string
			for y := 1; y < m.h-1; y += 5 {
				code = append(append(code, ""), ui.SkelLines(min(m.w-tw-4, 80), 4, y)...)
			}
			l, div, r := ui.Split(ui.FitLines(append([]string{""}, ui.SkelTree(tw-1, min(m.h-2, 14), 1)...), tw, m.h), tw, ui.FitLines(code, m.w-tw-2, m.h), m.h)
			return root.AddLayers(l, div, r.X(tw+2))
		}
		return root.AddLayers(lipgloss.NewLayer(ui.Dim.Render("  no changes")).Y(1))
	}
	if m.zen.on {
		return m.zenView()
	}
	x := 0
	if tw := m.treeW(); tw > 0 {
		tree, div, _ := ui.Split(m.renderTree(tw), tw, "", m.h)
		root.AddLayers(tree.ID(ui.Zone("tree", 0)), div)
		x = tw + 1
	}
	dw := m.diffW()
	root.AddLayers(lipgloss.NewLayer(m.fileHeader(dw)).X(x))
	var lines []string
	code := m.code()
	from, to := code.Visible()
	for i := from; i < to; i++ {
		lines = append(lines, m.renderRow(i, code.Inner(dw)))
	}
	root.AddLayers(lipgloss.NewLayer(code.Bar(ui.FitLines(lines, dw, m.paneH()), dw)).X(x).Y(1).ID(ui.Zone("diff", 0)))
	if m.statusShown() {
		root.AddLayers(lipgloss.NewLayer(m.promptLine(dw)).X(x).Y(1 + m.paneH()))
	}
	return root
}

func (m *Model) fileHeader(w int) string {
	f := m.files()[m.file]
	add, del := stats(f)
	name := pathOf(f)
	if f.IsRename {
		name = f.OldName + " → " + f.NewName
	}
	if m.clash.on {
		l := append(ui.L(ui.Gap(1), ui.ConflictBadge.Seg(), ui.S(" "+name+" ", ui.Title)), m.clashSummary(f)...)
		l = append(l, ui.S(fmt.Sprintf("   file %d/%d", slices.Index(m.order(), m.file)+1, len(m.files())), ui.Dim))
		return l.Render(w, ui.BgRaised)
	}
	l := append(ui.L(ui.Gap(1), kindOf(f).Seg(), ui.S(" "+name+" ", ui.Title)), ui.Diffstat(add, del)...)
	l = append(l, ui.S(fmt.Sprintf("   file %d/%d", slices.Index(m.order(), m.file)+1, len(m.files())), ui.Dim))
	if _, ok := m.conflictsIn(name); ok {
		l = append(l, ui.S("   ⚠ conflicts · "+ui.K.Diff.Conflicts.Label()+" to see", ui.FgS(ui.Orange)))
	}
	if m.whole.on && partial(f) {
		if c := m.whole.text[m.wholeKey(f)]; c != nil && c.loading {
			l = append(append(l, ui.Gap(3)), ui.Busy("loading the whole file")...)
		} else if m.built[6] == 1 {
			l = append(l, ui.S("   whole file", ui.FgS(ui.Blue)))
		}
	}
	if m.viewed(m.file) {
		l = append(l, ui.S("   ✓ viewed", ui.FgS(ui.Green)))
	}
	if n := m.viewedCount(); n > 0 {
		l = append(l, ui.S(fmt.Sprintf("   %d/%d viewed", n, len(m.files())), ui.Dim))
	}
	if m.visual >= 0 {
		l = append(l, ui.S("   ▌VISUAL", ui.FgS(ui.Magenta).Bold(true)))
	}
	if n := len(m.s.Drafts); n > 0 {
		l = append(l, ui.S(fmt.Sprintf("   ✎ %d pending", n), ui.FgS(ui.Yellow)))
	}
	return l.Render(w, ui.BgRaised)
}

func (m *Model) inRange(i int) bool {
	if m.visual < 0 {
		return false
	}
	return i >= min(m.visual, m.scroll.Cursor) && i <= max(m.visual, m.scroll.Cursor)
}

func (m *Model) renderRow(i, w int) string {
	r := m.rows[i]
	cursor := i == m.scroll.Cursor
	switch r.kind {
	case rowHunk:
		if m.clash.on {
			return m.clashHeader(r, w)
		}
		if m.zen.on { // just where it is, not the numbers
			name := hunkName(r.text)
			if i == 0 && name == "" {
				return ""
			}
			return ui.L(ui.S(" ⋯ "+name, ui.Dim)).Render(w, nil)
		}
		return ui.L(ui.S(" "+r.text, ui.FgS(ui.Cyan).Italic(true))).Render(w, ui.HunkBg)
	case rowCode:
		return m.renderCode(r, w, cursor || m.inRange(i))
	default:
		line := r.text
		if m.cur() != nil && m.cur().block == r.block && m.cur().kind == rowBlock {
			line = ui.FgS(ui.Blue).Render("▌") + strings.TrimPrefix(line, " ")
		}
		return line
	}
}

// hunkName is what a hunk's in, from its header: "@@ … @@ func main() {".
func hunkName(header string) string {
	_, name, _ := strings.Cut(strings.TrimPrefix(header, "@@"), "@@")
	return strings.TrimSpace(name)
}

func (m *Model) renderCode(r row, w int, hot bool) string {
	num := func(n int) string {
		if n == 0 {
			return strings.Repeat(" ", m.numW)
		}
		return fmt.Sprintf("%*d", m.numW, n)
	}
	numStyle := ui.Dim
	mark := r.marks
	if mark == nil {
		mark = ui.L(ui.Gap(1))
	}
	if hot && m.inTree { // the diff isn't focused: a quieter cursor
		mark, hot = ui.L(ui.S("▏", ui.Dim)), false
		if r.marks != nil {
			mark = r.marks
		}
	}
	if hot {
		numStyle = ui.FgS(ui.Blue).Bold(true)
		if r.marks == nil {
			mark = ui.L(ui.Mark(ui.Blue))
		}
	}
	// half is one side: its number, its +/- and its code, painted as its
	// kind of line (or blank, where the other side has no partner).
	half := func(lead ui.Line, n int, op gitdiff.LineOp, code ui.Line, present bool, w int) string {
		st := ops[op]
		gutterBg, codeBg := st.Gutter, st.Bg
		if hot {
			gutterBg = ui.BgCursor
			if codeBg == nil {
				codeBg = ui.BgRaised
			}
		}
		if m.zen.on && op != gitdiff.OpContext && m.readLine(op, n) {
			st.MarkerColour = ui.Border // read: only what's left stands out
		}
		if !present {
			gutterBg, codeBg, st.Marker = ui.BgDark, ui.BgDark, " "
		}
		gutter := append(lead, ui.S(num(n), numStyle), ui.S(" "+st.Marker+" ", ui.FgS(st.MarkerColour).Bold(true)))
		gw := gutter.Width()
		return gutter.Render(gw, gutterBg) + code.Drop(m.xoff).Render(max(0, w-gw), codeBg)
	}
	if q, fold := m.query(); q != "" {
		hl := func(st lipgloss.Style) lipgloss.Style { return st.Reverse(true) }
		r.code, r.lcode = r.code.Mark(q, fold, hl), r.lcode.Mark(q, fold, hl)
	}
	if !r.split && m.zen.on { // one number: the line's own
		n := r.new
		if r.op == gitdiff.OpDelete {
			n = r.old
		}
		return half(mark, n, r.op, r.code, true, w)
	}
	if !r.split {
		lead := append(mark, ui.S(num(r.old), numStyle), ui.S(" ", numStyle))
		return half(lead, r.new, r.op, r.code, true, w)
	}
	lw := (w - 1) / 2
	sep := ui.FgS(ui.Border).Render("│")
	return half(mark, r.old, r.lop, r.lcode, r.old > 0, lw) + sep + half(nil, r.new, r.rop, r.code, r.new > 0, w-lw-1)
}

// codeW is how much code shows on a line (one side, side by side).
func (m *Model) codeW() int {
	w := m.diffW() - (1 + m.numW + 1 + m.numW + 3)
	if m.zen.on {
		w = m.diffW() - (1 + m.numW + 3)
	}
	if m.splitOn() {
		w = (m.diffW()-1)/2 - (1 + m.numW + 3)
	}
	return max(1, w)
}

// longest is the widest line of code in the file.
func (m *Model) longest() int {
	n := 0
	for _, r := range m.rows {
		if r.kind == rowCode {
			n = max(n, r.code.Width(), r.lcode.Width())
		}
	}
	return n
}

// pathSum is how GitHub names a file in a link to its diff.
func pathSum(path string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(path))) }

// Link is the selected thread's, or the selected line's on github.com's
// Files changed page, for y.
func (m *Model) Link() (string, string) {
	r := m.cur()
	switch {
	case m.clash.on:
		return m.s.PR.URL + "/conflicts", "conflicts"
	case r == nil || len(m.files()) == 0:
		return "", ""
	case r.thread != nil && len(r.thread.Comments) > 0:
		return r.thread.Comments[0].URL, "thread"
	case r.kind == rowCode:
		side, line := r.anchor()
		if !m.commentable(m.scroll.Cursor) { // not on that page: the file's own
			return fmt.Sprintf("%s/blob/%s/%s#L%d", m.s.PR.RepoURL(), m.s.PR.HeadSHA, pathOf(m.files()[m.file]), line), "line"
		}
		return fmt.Sprintf("%s/files#diff-%s%s%d", m.s.PR.URL, pathSum(pathOf(m.files()[m.file])), map[gh.Side]string{gh.SideLeft: "L", gh.SideRight: "R"}[side], line), "line"
	}
	return "", ""
}

// Claims is the keys this tab always takes, with either panel focused, so
// the page around it can check none of its own are hidden.
func Claims() [][]ui.Key {
	return [][]ui.Key{append(diffKeys.Claims(), sharedKeys.Claims()...), append(treeKeys.Claims(), sharedKeys.Claims()...)}
}

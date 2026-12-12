package feedback

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/store"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// SearchAfter is how long after you stop typing a title it looks for issues
// like it. Tests make it 0, to look at once.
var SearchAfter = 450 * time.Millisecond

type (
	searchMsg struct{ n int } // the title has been still for a moment
	// filedMsg is how filing it went: what it is on GitHub, and what to do
	// next, or why it isn't.
	filedMsg struct {
		is   gh.Issue
		then tea.Cmd
		err  error
	}
)

// step is how far you've got.
type step int

const (
	choosing step = iota // what kind it is: see cards.go
	writing
	reading // what will be posted, to look over
	sending // to GitHub, with a spinner
	failed  // GitHub said no: all of why, and the browser instead
	sent
)

// Box is the feedback box, in front of everything. Open it with Open, give
// it every message while it's open (and the rest too: what it's sending
// answers whenever it does), and draw it with View.
type Box struct {
	store   *store.Store
	draft   Draft
	open    bool
	step    step
	card    int    // the kind picked among the cards
	focus   string // the part with the keys: see parts
	title   ui.Input
	fields  map[string]*ui.Area // by Prompt.ID
	row     map[string]int      // the row picked in the parts that are lists
	asked   int                 // searches asked for: only the last one's looked at
	found   *store.Query[[]gh.Issue]
	preview *ui.MarkdownView // what will be posted, as GitHub will show it
	page    ui.MarkdownPager
	posting string   // the title of what's being sent
	err     string   // all of why it couldn't be
	errPage ui.Pager // of err
	filed   gh.Issue
	w, h    int
}

// New is a box that files feedback through st, with the draft there was.
func New(st *store.Store) *Box {
	b := &Box{store: st, fields: map[string]*ui.Area{}, row: map[string]int{}}
	b.draft, _ = Saved()
	return b
}

// Open is whether it's showing; Busy whether it's sending, shown or not.
func (b *Box) Open() bool { return b.open }
func (b *Box) Busy() bool { return b.step == sending }

// Draft is what's written so far.
func (b *Box) Draft() Draft { b.sync(); return b.draft }

// Keep saves the draft for next time.
func (b *Box) Keep() {
	if b.step != sent {
		b.Draft().Save()
	}
}

// SetSize is the screen's.
func (b *Box) SetSize(w, h int) { b.w, b.h = w, h }

// Show opens the box on the draft there is, or on the kinds to pick from
// for a new one about where you are.
func (b *Box) Show(about Snapshot) tea.Cmd {
	b.sync()
	if !b.draft.Empty() || b.Busy() {
		return b.start("")
	}
	b.draft = Draft{Kind: b.draft.Kind, About: about}
	b.choose()
	return nil
}

// Report opens it to report a bug: what you've written stays, and it's about
// where you are now, the error or crash in it.
func (b *Box) Report(about Snapshot) tea.Cmd {
	b.sync()
	b.draft.Kind, b.draft.About, b.draft.Shared = Bug, about, nil
	if c := about.Crash; c != nil && strings.TrimSpace(b.draft.Title) == "" {
		b.draft.Title = "It crashed: " + ui.Truncate(firstLine(c.Value), 60)
	}
	return b.start(cmp.Or(b.firstEmpty(), "title"))
}

// choose shows the kinds, the draft's picked.
func (b *Box) choose() {
	b.open, b.step = true, choosing
	b.card = max(0, slices.IndexFunc(Kinds, func(k Kind) bool { return k.ID == b.draft.Of().ID }))
}

// pick writes one of the kind Kinds[i], keeping what's written.
func (b *Box) pick(i int) tea.Cmd {
	if i < 0 || i >= len(Kinds) {
		return nil
	}
	b.draft.Kind = Kinds[i].ID
	return b.start("")
}

// back goes from the form to the kinds, keeping what's written.
func (b *Box) back() tea.Cmd {
	b.Keep()
	b.choose()
	return nil
}

// start shows the draft, with focus on a part ("" for the first empty one).
func (b *Box) start(focus string) tea.Cmd {
	if b.step == sending { // what's on its way shows
		b.open = true
		return nil
	}
	b.open, b.step = true, writing
	b.title = ui.TextInput()
	b.title.Prompt = ""
	b.title.CharLimit = 200
	b.title.SetValue(b.draft.Title)
	b.title.Placeholder = b.draft.Of().Title
	clear(b.fields)
	b.row = map[string]int{}
	cmd := b.focusOn(cmp.Or(focus, b.firstEmpty(), "title"))
	return tea.Batch(cmd, b.search())
}

// firstEmpty is the first part you've still to write, if any.
func (b *Box) firstEmpty() string {
	if strings.TrimSpace(b.draft.Title) == "" {
		return "title"
	}
	for _, p := range b.draft.Of().Prompts {
		if strings.TrimSpace(b.draft.Answer(p)) == "" {
			return "prompt:" + p.ID
		}
	}
	return ""
}

// field is the text box for a prompt, made the first time it's needed.
func (b *Box) field(p Prompt) *ui.Area {
	if ta, ok := b.fields[p.ID]; ok {
		return ta
	}
	ta := ui.TextArea()
	ta.ShowLineNumbers, ta.Prompt, ta.MaxHeight = false, "", 0
	ta.Placeholder = p.Hint
	ta.SetValue(b.draft.Answer(p))
	b.fields[p.ID] = &ta
	return &ta
}

// sync puts what's in the fields into the draft.
func (b *Box) sync() {
	if !b.open || b.step != writing {
		return
	}
	b.draft.Title = b.title.Value()
	for id, ta := range b.fields {
		if b.draft.Answers == nil {
			b.draft.Answers = map[string]string{}
		}
		b.draft.Answers[id] = ta.Value()
	}
}

// ---- parts ----

// part is a piece of the box that can have the keys, in the order tab goes
// through them.
type part struct {
	id     string
	typing bool            // keys are text
	keys   ui.Keymap[*Box] // its own, when it isn't typing
	hints  []ui.HelpItem
}

var matchKeys = ui.Keymap[*Box]{
	{Key: ui.K.Nav.Down, Do: func(b *Box) tea.Cmd { b.move("matches", 1, len(b.matches())); return nil }},
	{Key: ui.K.Nav.Up, Do: func(b *Box) tea.Cmd { b.move("matches", -1, len(b.matches())); return nil }},
	{Key: ui.K.Feedback.Upvote, Do: (*Box).upvote},
	{Key: ui.K.Nav.Enter, Do: (*Box).openMatch},
	{Key: ui.K.App.Open, Do: (*Box).openMatch},
}

var factKeys = ui.Keymap[*Box]{
	{Key: ui.K.Nav.Down, Do: func(b *Box) tea.Cmd { b.move("facts", 1, len(b.draft.Choosable())); return nil }},
	{Key: ui.K.Nav.Right, Do: func(b *Box) tea.Cmd { b.move("facts", 1, len(b.draft.Choosable())); return nil }},
	{Key: ui.K.Nav.Up, Do: func(b *Box) tea.Cmd { b.move("facts", -1, len(b.draft.Choosable())); return nil }},
	{Key: ui.K.Nav.Left, Do: func(b *Box) tea.Cmd { b.move("facts", -1, len(b.draft.Choosable())); return nil }},
	{Key: ui.K.Feedback.Tick, Do: (*Box).tick},
	{Key: ui.K.Nav.Enter, Do: (*Box).tick},
}

var sideways = ui.K.Nav.Left.Label() + "/" + ui.K.Nav.Right.Label()

// parts is what there is to fill in for the kind it is, in order.
func (b *Box) parts() []part {
	out := []part{{id: "title", typing: true}}
	if len(b.matches()) > 0 {
		out = append(out, part{id: "matches", keys: matchKeys,
			hints: []ui.HelpItem{{Key: ui.K.Feedback.Upvote.Label(), Desc: "👍 it"}, {Key: ui.K.App.Open.Label(), Desc: "open it"}}})
	}
	for _, p := range b.draft.Of().Prompts {
		out = append(out, part{id: "prompt:" + p.ID, typing: true})
	}
	if len(b.draft.Choosable()) > 0 {
		out = append(out, part{id: "facts", keys: factKeys,
			hints: []ui.HelpItem{{Key: sideways, Desc: "move"}, {Key: ui.K.Feedback.Tick.Label(), Desc: "send it or not"}}})
	}
	return out
}

func (b *Box) cur() part {
	ps := b.parts()
	if i := slices.IndexFunc(ps, func(p part) bool { return p.id == b.focus }); i >= 0 {
		return ps[i]
	}
	return ps[0]
}

// focusOn gives a part the keys.
func (b *Box) focusOn(id string) tea.Cmd {
	b.focus = id
	b.title.Blur()
	for _, ta := range b.fields {
		ta.Blur()
	}
	switch {
	case id == "title":
		return b.title.Focus()
	case strings.HasPrefix(id, "prompt:"):
		for _, p := range b.draft.Of().Prompts {
			if "prompt:"+p.ID == id {
				return b.field(p).Focus()
			}
		}
	}
	return nil
}

// next moves the keys on to the part d along, round to the start.
func (b *Box) next(d int) tea.Cmd {
	ps := b.parts()
	i := slices.IndexFunc(ps, func(p part) bool { return p.id == b.cur().id })
	return b.focusOn(ps[(i+d+len(ps))%len(ps)].id)
}

func (b *Box) move(list string, d, n int) { b.row[list] = max(0, min(n-1, b.row[list]+d)) }

// ---- what the keys do ----

// boxKeys work while you're writing, whatever has the keys.
var boxKeys = ui.Keymap[*Box]{
	{Key: ui.K.Feedback.Next, Do: func(b *Box) tea.Cmd { return b.next(1) }},
	{Key: ui.K.Feedback.Prev, Do: func(b *Box) tea.Cmd { return b.next(-1) }},
	{Key: ui.K.Write.Send, Do: (*Box).read},
	{Key: ui.K.Feedback.Discard, Do: (*Box).discard},
	{Key: ui.K.Nav.Cancel, Do: (*Box).back},
}

// readKeys are the preview's: a markdown text's, to open what goes with
// it and scroll, then send or go back.
var readKeys = slices.Concat(
	ui.MarkdownKeys(func(b *Box) *ui.MarkdownPager { return &b.page }, func(*Box) {}),
	ui.PagerKeys(func(b *Box) *ui.Pager { return &b.page.Pager }),
	ui.Keymap[*Box]{
		{Key: ui.K.Write.Send, Do: (*Box).post},
		{Key: ui.K.Nav.Cancel, Do: func(b *Box) tea.Cmd { b.step = writing; return b.focusOn(b.focus) }},
	})

var sendingKeys = ui.Keymap[*Box]{
	{Key: ui.K.Nav.Cancel, Do: func(b *Box) tea.Cmd { b.open = false; return nil }}, // it carries on
}

var failedKeys = slices.Concat(ui.Keymap[*Box]{
	{Key: ui.K.Nav.Enter, Do: func(b *Box) tea.Cmd { return b.start(b.focus) }},
	{Key: ui.K.Feedback.Browser, Do: (*Box).browser},
	{Key: ui.K.App.CopyLink, Do: func(b *Box) tea.Cmd { return ui.Copy(b.err, "📋 copied the error") }},
	{Key: ui.K.Nav.Cancel, Do: (*Box).close},
}, ui.PagerKeys(func(b *Box) *ui.Pager { return &b.errPage }))

var sentKeys = ui.Keymap[*Box]{
	{Key: ui.K.App.CopyLink, Do: func(b *Box) tea.Cmd { return ui.CopyLink(b.filed.URL, fmt.Sprintf("#%d", b.filed.Number)) }},
	{Key: ui.K.App.Open, Do: func(b *Box) tea.Cmd { return ui.OpenLink(b.filed.URL, fmt.Sprintf("#%d", b.filed.Number)) }},
	{Key: ui.K.Nav.Cancel, Do: (*Box).close},
	{Key: ui.K.Nav.Enter, Do: (*Box).close},
}

// stepKeys are the keys at each step but writing, where they're the box's
// and then the part's with the keys.
var stepKeys = map[step]ui.Keymap[*Box]{
	choosing: cardKeys,
	reading:  readKeys,
	sending:  sendingKeys,
	failed:   failedKeys,
	sent:     sentKeys,
}

func (b *Box) close() tea.Cmd {
	b.Keep()
	b.open = false
	switch {
	case b.step == sent:
		b.step = choosing
	case b.step == sending: // it carries on
	case !b.draft.Empty():
		return ui.Toast("✎ kept for later: " + ui.K.App.Feedback.Label() + " to carry on")
	}
	return nil
}

func (b *Box) discard() tea.Cmd {
	return ui.Confirm("Start again?", "What you've written goes, and can't be brought back.", func() tea.Msg {
		return discardMsg{}
	})
}

type discardMsg struct{}

// matches is what's like it that's been found, for the title as it is.
func (b *Box) matches() []gh.Issue {
	if b.found == nil || !b.found.Has || len(gh.SearchWords(b.title.Value())) == 0 {
		return nil
	}
	return b.found.Data[:min(3, len(b.found.Data))]
}

func (b *Box) match() (gh.Issue, bool) {
	ms := b.matches()
	if len(ms) == 0 {
		return gh.Issue{}, false
	}
	return ms[min(b.row["matches"], len(ms)-1)], true
}

func (b *Box) upvote() tea.Cmd {
	is, ok := b.match()
	if !ok {
		return nil
	}
	on := !is.Mine.Has(gh.ReactThumbsUp)
	done := fmt.Sprintf("👍 #%d: thank you", is.Number)
	if !on {
		done = fmt.Sprintf("took your 👍 off #%d", is.Number)
	}
	return b.store.Upvote(is, on, done)
}

func (b *Box) openMatch() tea.Cmd {
	if is, ok := b.match(); ok {
		return ui.OpenLink(is.URL, fmt.Sprintf("#%d", is.Number))
	}
	return nil
}

func (b *Box) tick() tea.Cmd {
	fs := b.draft.Choosable()
	if len(fs) == 0 {
		return nil
	}
	f := fs[min(b.row["facts"], len(fs)-1)]
	if b.draft.Shared == nil {
		b.draft.Shared = map[string]bool{}
	}
	b.draft.Shared[f.ID] = !b.draft.Shares(f)
	return nil
}

// search looks for issues like the title, once it's been still a moment.
func (b *Box) search() tea.Cmd {
	b.asked++
	n := b.asked
	if SearchAfter == 0 {
		return func() tea.Msg { return searchMsg{n} }
	}
	return tea.Tick(SearchAfter, func(time.Time) tea.Msg { return searchMsg{n} })
}

// read shows what will be posted, once there's all it needs.
func (b *Box) read() tea.Cmd {
	b.sync()
	if err := b.draft.Missing(); err != nil {
		return ui.Toast("✎ " + err.Error())
	}
	b.step, b.page = reading, ui.MarkdownPager{Pager: ui.NewPager()}
	b.preview = &ui.MarkdownView{Markdown: ui.Markdown{Repo: "https://github.com/" + Repo}, Text: b.draft.Body()}
	return nil
}

// post files it.
func (b *Box) post() tea.Cmd {
	in := b.draft.Issue()
	file := b.store.FileIssue(Repo, in)
	b.step, b.posting = sending, in.Title
	return func() tea.Msg {
		is, then, err := file()
		return filedMsg{is, then, err}
	}
}

// browser opens GitHub's page for a new issue with this one filled in: for
// when it couldn't be filed from here. If it's too long for a link, all of
// it is put on the clipboard too.
func (b *Box) browser() tea.Cmd {
	in := b.draft.Issue()
	link, cut := NewIssueURL(in)
	open := ui.OpenLink(link, "a new issue on GitHub, filled in")
	if cut {
		return tea.Sequence(open, ui.Copy(in.Body, "🌐 opened it on GitHub: all of it is on your clipboard too"))
	}
	return open
}

// ---- update ----

// Update takes a message. Keys are only for it while it's open.
func (b *Box) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case filedMsg:
		if msg.err != nil {
			b.step, b.err, b.errPage = failed, msg.err.Error(), ui.NewPager()
			b.open = true // back, if it was closed, to try again
			return nil
		}
		b.step, b.filed, b.draft = sent, msg.is, Draft{Kind: b.draft.Kind}
		b.draft.Save()
		return tea.Batch(ui.Toast(fmt.Sprintf("filed #%d", msg.is.Number)), msg.then)
	case discardMsg:
		b.draft = Draft{Kind: b.draft.Kind, About: b.draft.About}
		b.draft.Save()
		return b.start("title")
	case searchMsg:
		if msg.n != b.asked || !b.open {
			return nil
		}
		b.Keep() // a moment's pause is a good time
		b.found = b.store.Similar(Repo, b.title.Value())
		return b.found.Use()
	case tea.KeyPressMsg:
		if b.open {
			return b.key(msg)
		}
		return nil
	}
	if !b.open || b.step != writing { // the cursor's blink, a paste
		return nil
	}
	return b.typed(msg)
}

func (b *Box) key(k tea.KeyPressMsg) tea.Cmd {
	if b.step == reading && b.page.Typing() { // a search
		return b.page.Update(k)
	}
	if keys, ok := stepKeys[b.step]; ok {
		cmd, _ := keys.Handle(b, k)
		return cmd
	}
	if cmd, ok := boxKeys.Handle(b, k); ok {
		return cmd
	}
	p := b.cur()
	if !p.typing {
		cmd, _ := p.keys.Handle(b, k)
		return cmd
	}
	if p.id == "title" && ui.K.Field.Accept.Matches(k) { // a title is one line: on to the next
		return b.next(1)
	}
	return b.typed(k)
}

// typed gives what's typed to the field with the keys.
func (b *Box) typed(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	switch {
	case b.focus == "title":
		was := b.title.Value()
		b.title, cmd = b.title.Update(msg)
		if b.title.Value() != was {
			cmd = tea.Batch(cmd, b.search())
		}
	case strings.HasPrefix(b.focus, "prompt:"):
		if ta, ok := b.fields[strings.TrimPrefix(b.focus, "prompt:")]; ok {
			*ta, cmd = ta.Update(msg)
		}
	}
	b.sync()
	return cmd
}

func firstLine(s string) string { l, _, _ := strings.Cut(strings.TrimSpace(s), "\n"); return l }

// wrapped is text as lines no wider than w.
func wrapped(text string, w int) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		out = append(out, strings.Split(ansi.Wrap(l, max(1, w), ""), "\n")...)
	}
	return out
}

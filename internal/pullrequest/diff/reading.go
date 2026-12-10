package diff

import (
	"crypto/sha256"
	"encoding/hex"
	"math/bits"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/bluekeyes/go-gitdiff/gitdiff"

	"github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/ui"
)

// What you've read: the changed lines your cursor has moved over, kept for
// each file, so progress is in lines rather than files. It's remembered
// across runs, until the file changes.

// fileLines numbers a file's changed lines.
type fileLines struct {
	n   int
	at  map[int]int // by line: new, or old negated if deleted
	sum string      // changes with the file's diff
}

// readFile is which of a file's changed lines have been read, a bit each.
type readFile struct {
	Sum  string
	Bits []byte
}

func (r *readFile) count() int {
	n := 0
	for _, b := range r.Bits {
		n += bits.OnesCount8(b)
	}
	return n
}

func (r *readFile) has(i int) bool { return i/8 < len(r.Bits) && r.Bits[i/8]&(1<<(i%8)) != 0 }

// readPR is what's kept for a pull request.
type readPR struct {
	At    time.Time
	Files map[string]*readFile
}

var readSetting = state.Setting[map[string]readPR]{Key: "read", File: "reading.json"}

const (
	readKept  = 50              // pull requests remembered, the latest
	saveEvery = 2 * time.Second // while reading
)

func (m *Model) lines(f *gitdiff.File) *fileLines {
	if l, ok := m.numbered[f]; ok {
		return l
	}
	l, h := &fileLines{at: map[int]int{}}, sha256.New()
	for _, frag := range f.TextFragments {
		old, nw := int(frag.OldPosition), int(frag.NewPosition)
		for _, ln := range frag.Lines {
			if ln.Op != gitdiff.OpContext {
				h.Write([]byte(ln.Op.String() + ln.Line))
				l.at[lineKey(ln.Op, old, nw)] = l.n
				l.n++
			}
			if ln.Op != gitdiff.OpAdd {
				old++
			}
			if ln.Op != gitdiff.OpDelete {
				nw++
			}
		}
	}
	l.sum = hex.EncodeToString(h.Sum(nil)[:8])
	m.numbered[f] = l
	return l
}

func lineKey(op gitdiff.LineOp, old, nw int) int {
	if op == gitdiff.OpDelete {
		return -old
	}
	return nw
}

// reading is what's been read of f, as its diff is now.
func (m *Model) reading(f *gitdiff.File) *readFile {
	if m.read == nil {
		m.read = readSetting.Get(nil)[m.s.PR.URL].Files
		if m.read == nil {
			m.read = map[string]*readFile{}
		}
	}
	l := m.lines(f)
	r := m.read[pathOf(f)]
	if r == nil || r.Sum != l.sum {
		r = &readFile{Sum: l.sum, Bits: make([]byte, (l.n+7)/8)}
		m.read[pathOf(f)] = r
	}
	return r
}

// readLine is whether a changed line has been read.
func (m *Model) readLine(op gitdiff.LineOp, n int) bool {
	f := m.s.Files[m.file]
	i, ok := m.lines(f).at[lineKey(op, n, n)]
	return ok && m.reading(f).has(i)
}

// readRows marks the changed lines in rows a to b read, and says how many
// are new.
func (m *Model) readRows(a, b int) int {
	f := m.s.Files[m.file]
	l, r, n := m.lines(f), m.reading(f), 0
	mark := func(op gitdiff.LineOp, line int) {
		if op == gitdiff.OpContext || line == 0 {
			return
		}
		if i, ok := l.at[lineKey(op, line, line)]; ok && !r.has(i) {
			r.Bits[i/8] |= 1 << (i % 8)
			n++
		}
	}
	for i := max(0, min(a, b)); i <= max(a, b) && i < len(m.rows); i++ {
		switch w := m.rows[i]; {
		case w.kind != rowCode:
		case w.split:
			mark(w.lop, w.old)
			mark(w.rop, w.new)
		case w.op == gitdiff.OpDelete:
			mark(w.op, w.old)
		default:
			mark(w.op, w.new)
		}
	}
	m.unsaved = m.unsaved || n > 0
	return n
}

// saveReading remembers what's been read. It's called after every move,
// and writes at most every saveEvery, unless now.
func (m *Model) saveReading(now bool) {
	t := ui.Now()
	if !m.unsaved || (!now && t.Sub(m.saved) < saveEvery) {
		return
	}
	m.unsaved, m.saved = false, t
	all := readSetting.Get(nil)
	if all == nil {
		all = map[string]readPR{}
	}
	files := map[string]*readFile{}
	for p, r := range m.read {
		if r.count() > 0 {
			files[p] = r
		}
	}
	all[m.s.PR.URL] = readPR{At: t, Files: files}
	for len(all) > readKept {
		oldest := ""
		for k, v := range all {
			if oldest == "" || v.At.Before(all[oldest].At) {
				oldest = k
			}
		}
		delete(all, oldest)
	}
	readSetting.Set(all)
}

// Progress is how many of the pull request's changed lines are reviewed:
// those you've read, and all of any file you've marked viewed.
func (m *Model) Progress() (done, total int) {
	for i, f := range m.s.Files {
		n := m.lines(f).n
		total += n
		if m.viewed(i) {
			done += n
		} else {
			done += m.reading(f).count()
		}
	}
	return done, total
}

// Bar is Progress as drawn, moving for a moment when a file is marked.
func (m *Model) Bar() ui.ProgressRule {
	done, total := m.Progress()
	b := ui.ProgressRule{Done: done, Total: total, From: done, Moved: m.moved}
	if m.marked {
		b.From = m.from
	}
	return b
}

// mark flips file i's viewed mark, and sets the bar moving.
func (m *Model) mark(i int) tea.Cmd {
	m.from, _ = m.Progress()
	m.moved, m.marked = ui.Now(), true
	return m.s.ToggleViewed(pathOf(m.s.Files[i]))
}

// Leave keeps what's been read, as the screen closes.
func (m *Model) Leave() { m.saveReading(true) }

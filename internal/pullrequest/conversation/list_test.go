package conversation

import (
	"testing"
	"time"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/pullrequest/session"
)

func testModel() *Model {
	at := time.Now().Add(-time.Hour)
	c := func(id, who string) gh.Comment {
		return gh.Comment{ID: id, Author: who, Body: "body of " + id, CreatedAt: at}
	}
	s := &session.Session{Detail: &gh.Detail{
		IssueComments: []gh.Comment{c("ic1", "bob")},
		Threads: []gh.Thread{
			{ID: "t1", Path: "a.go", Line: 3, Comments: []gh.Comment{c("t1a", "rabbit"), c("t1b", "me"), c("t1c", "rabbit")}},
		},
	}}
	m := New(s)
	m.SetSize(100, 40)
	m.ensure()
	return m
}

func TestRepliesNestUnderThread(t *testing.T) {
	m := testModel()
	// description, comment, thread + 2 replies
	var got []rowKey
	for _, r := range m.rows {
		got = append(got, rowKey{m.items[r.item].key, r.reply})
	}
	want := []rowKey{{"pr", 0}, {"ic1", 0}, {"t1", 0}, {"t1", 1}, {"t1", 2}}
	if len(got) != len(want) {
		t.Fatalf("rows = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rows = %v, want %v", got, want)
		}
	}
	if !m.rows[4].last || !m.rows[4].end || m.rows[3].end {
		t.Fatal("tree flags wrong")
	}
	// starts are cumulative heights; rowAt inverts them
	for i, s := range m.starts {
		if m.rowAt(s) != i || m.rowAt(s+m.rows[i].height()-1) != i {
			t.Fatalf("rowAt mismatch at row %d", i)
		}
	}
}

func TestSpaceFoldsTheSelectedNode(t *testing.T) {
	m := testModel()
	m.cursor = 3 // first reply
	m.toggleCollapse()
	if len(m.rows) != 5 || !m.rows[3].fold || m.curRow() != (rowKey{"t1", 1}) {
		t.Fatalf("space on a reply should fold only that reply (rows=%d, on %v)", len(m.rows), m.curRow())
	}
	m.cursor = 2 // the thread
	m.toggleCollapse()
	if len(m.rows) != 3 || m.curRow() != (rowKey{"t1", 0}) {
		t.Fatalf("space on the thread should hide its replies (rows=%d, on %v)", len(m.rows), m.curRow())
	}
}

func TestOpenReplyScrollsReaderToIt(t *testing.T) {
	m := testModel()
	m.SetSize(100, 8) // small, so there's something to scroll
	m.cursor = 4
	m.open()
	if m.reading != "t1" || m.roffset == 0 {
		t.Fatalf("reading %q at offset %d", m.reading, m.roffset)
	}
}

func TestSettledCollapsedAndNewestFirst(t *testing.T) {
	old, mid, recent := time.Now().Add(-3*time.Hour), time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour)
	s := &session.Session{Detail: &gh.Detail{
		Body:          "desc",
		IssueComments: []gh.Comment{{ID: "c-old", Author: "a", Body: "x", CreatedAt: old}},
		Reviews:       []gh.Review{{ID: "rv", Author: "r", State: gh.ReviewApproved, CreatedAt: mid}},
		Threads: []gh.Thread{
			{ID: "done", IsResolved: true, Comments: []gh.Comment{{ID: "d1", Author: "b", Body: "y", CreatedAt: old}}},
			// opened earliest, but its reply is the newest activity
			{ID: "open", Comments: []gh.Comment{{ID: "o1", Author: "b", Body: "z", CreatedAt: old}, {ID: "o2", Author: "me", Body: "w", CreatedAt: recent}}},
		},
	}}
	m := New(s)
	m.SetSize(100, 40)
	m.ensure()

	var order []string
	folded := map[string]bool{}
	for _, r := range m.rows {
		if r.reply == 0 {
			k := m.items[r.item].key
			order = append(order, k)
			folded[k] = r.fold
		}
	}
	want := []string{"pr", "open", "review:rv", "c-old", "done"}
	for i := range want {
		if i >= len(order) || order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
	if !folded["done"] || !folded["review:rv"] || folded["open"] || folded["pr"] || folded["c-old"] {
		t.Fatalf("collapse defaults wrong: %v", folded)
	}

	// flipping one, then fold-all / unfold-all
	m.cursor = 0
	m.collapseAll()
	for _, r := range m.rows {
		if !r.fold {
			t.Fatal("z should fold everything")
		}
	}
	m.collapseAll()
	for _, r := range m.rows {
		if r.fold {
			t.Fatal("second z should unfold everything")
		}
	}
}

func TestReviewThreadReplyTree(t *testing.T) {
	at := time.Now().Add(-time.Hour)
	c := func(id string) gh.Comment { return gh.Comment{ID: id, Author: "x", Body: id, CreatedAt: at} }
	s := &session.Session{Detail: &gh.Detail{
		Reviews: []gh.Review{{ID: "R", Author: "rabbit", State: gh.ReviewChangesRequested, CreatedAt: at}},
		Threads: []gh.Thread{
			{ID: "A", ReviewID: "R", Path: "a.go", Line: 1, Comments: []gh.Comment{c("a1"), c("a2"), c("a3")}},
			{ID: "B", ReviewID: "R", Path: "b.go", Line: 1, Comments: []gh.Comment{c("b1")}},
		},
	}}
	m := New(s)
	m.SetSize(120, 60)
	m.ensure()

	type shape struct {
		key          string
		reply, depth int
		last         bool
		stems        int
	}
	var got []shape
	for _, r := range m.rows {
		got = append(got, shape{m.items[r.item].key, r.reply, r.depth, r.last, len(r.stems)})
	}
	want := []shape{
		{"pr", 0, 0, true, 0},
		{"review:R", 0, 0, true, 0},
		{"A", 0, 1, false, 0}, // ├─ thread A
		{"A", 1, 2, false, 1}, // │  ├─ reply
		{"A", 2, 2, true, 1},  // │  └─ reply
		{"B", 0, 1, true, 0},  // └─ thread B
	}
	if len(got) != len(want) {
		t.Fatalf("rows:\n%v\nwant\n%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d = %v, want %v", i, got[i], want[i])
		}
	}
	if g := m.rows[3].tree(true)[0].Text; g != "│  ├─ " {
		t.Fatalf("reply guide = %q", g)
	}

	// The Unresolved filter hides the review, so its threads stand alone.
	m.setFilter(1)
	for _, r := range m.rows {
		if r.reply == 0 && r.depth != 0 {
			t.Fatalf("thread %s still nested under a hidden review", m.items[r.item].key)
		}
	}
}

func TestEveryLevelFoldsWithTreeKeys(t *testing.T) {
	at := time.Now().Add(-time.Hour)
	c := func(id string) gh.Comment { return gh.Comment{ID: id, Author: "x", Body: id, CreatedAt: at} }
	s := &session.Session{Detail: &gh.Detail{
		Reviews: []gh.Review{{ID: "R", Author: "rabbit", State: gh.ReviewChangesRequested, CreatedAt: at}},
		Threads: []gh.Thread{{ID: "A", ReviewID: "R", Path: "a.go", Line: 1, Comments: []gh.Comment{c("a1"), c("a2")}}},
	}}
	m := New(s)
	m.SetSize(120, 60)
	m.ensure()
	at3 := func() rowKey { return m.curRow() }

	m.cursor = 3 // the reply: pr, review, thread A, reply
	if at3() != (rowKey{"A", 1}) {
		t.Fatalf("setup: on %v", at3())
	}
	m.foldOrParent()                                  // folds the reply itself
	if !m.rows[3].fold || m.rows[3].height() != 1+1 { // header + spacer (end of group)
		t.Fatalf("reply should fold to one line, got fold=%v h=%d", m.rows[3].fold, m.rows[3].height())
	}
	m.foldOrParent() // already folded → parent thread
	if at3() != (rowKey{"A", 0}) {
		t.Fatalf("h on folded reply should go to thread, on %v", at3())
	}
	m.foldOrParent() // fold the thread: its reply disappears
	if len(m.rows) != 3 {
		t.Fatalf("thread fold should hide reply, %d rows", len(m.rows))
	}
	m.foldOrParent() // → review
	if at3() != (rowKey{"review:R", 0}) {
		t.Fatalf("should be on review, on %v", at3())
	}
	m.unfoldOrChild() // review is open → step into thread
	if at3() != (rowKey{"A", 0}) {
		t.Fatalf("l should enter first child, on %v", at3())
	}
	m.unfoldOrChild() // thread folded → unfold
	if len(m.rows) != 4 {
		t.Fatalf("thread should unfold, %d rows", len(m.rows))
	}
}

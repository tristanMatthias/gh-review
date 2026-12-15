// Package sim is a simulated GitHub: an in-memory world of repositories,
// pull requests, reviews and conversations that answers the same GraphQL and
// REST requests the real API does, and changes as you comment, resolve,
// review and mark files viewed.
//
// It powers `gh review --demo`, the end-to-end tests and the screenshots in
// the docs. Times are relative to when the world was created, so "2h ago"
// stays "2h ago" in every screenshot.
package sim

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// User is a GitHub account. Bots render with a 🤖 and never "need you".
type User struct {
	Login string
	Name  string // the viewer's display name, if any
	Bot   bool
}

type Comment struct {
	ID        string
	Author    User
	Body      string
	At        time.Time
	Reactions map[string][]string // reaction (EYES, THUMBS_UP…) → who left it
}

type Review struct {
	ID        string
	Author    User
	State     string // APPROVED, CHANGES_REQUESTED, COMMENTED, PENDING, DISMISSED
	Old       bool   // of the commit before the latest
	Body      string
	At        time.Time
	Reactions map[string][]string
}

type Thread struct {
	ID        string
	ReviewID  string
	Path      string
	Line      int // 0: the thread no longer maps onto the diff
	StartLine int
	Side      string // LEFT or RIGHT
	Resolved  bool
	Outdated  bool
	Hunk      string
	Comments  []Comment
}

// File is a changed file. Patch is the unified-diff body (hunks only); the
// headers are generated.
type File struct {
	Path   string
	Patch  string
	Viewed bool
	New    bool
	Gone   bool     // deleted
	Binary bool     // no lines: Patch is empty
	Around []string // the lines of the file the patch leaves out, in order; blank if there are too few
	Base   []string // all of it at the merge base, if it's known (see swap)
}

type PR struct {
	ID, Repo, Title, Body string
	Number                int
	Author                User
	Head, Base            string
	State                 string // OPEN, CLOSED, MERGED
	Draft                 bool
	Decision              string // APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED, ""
	Mergeable             string // MERGEABLE, CONFLICTING, UNKNOWN
	Checks                string // SUCCESS, FAILURE, PENDING, ERROR, "" (none)
	ReviewRequested       bool   // the viewer is asked to review
	wasRequested          bool   // and was until they did
	ByTeam                bool   // through a team they're in, not by name
	Asked                 []User // who else is asked to review
	AskedTeams            []string
	Involved              bool // the viewer commented, was mentioned, or is assigned
	Created, Updated      time.Time
	Files                 []File
	Upstream              []File // what the base branch has changed since this branched off it
	Comments              []Comment
	Reviews               []Review
	Threads               []Thread
	Runs                  []*Run          // Actions runs on the head commit
	External              []ExternalCheck // checks from other apps
}

func (p *PR) url() string { return fmt.Sprintf("https://github.com/%s/pull/%d", p.Repo, p.Number) }

func (p *PR) additions() (n int) { return p.count('+') }
func (p *PR) deletions() (n int) { return p.count('-') }

func (p *PR) count(sign byte) (n int) {
	for _, f := range p.Files {
		for line := range strings.Lines(f.Patch) {
			if len(line) > 0 && line[0] == sign {
				n++
			}
		}
	}
	return
}

// World is the simulated GitHub. All methods are safe for concurrent use.
type World struct {
	mu     sync.Mutex
	Viewer User
	Now    time.Time
	PRs    []*PR
	Issues []*Issue
	nextID int
	asked  map[string]int // query → times run
	// Stacks are GitHub's own, by node ID from the bottom up; merges are the
	// ones asked for in the background.
	Stacks [][]string
	// NoStacks is a server that has never heard of them, like an older
	// GitHub Enterprise: asking about them is an error.
	NoStacks bool
	merges   map[string]*PR
	// Latency delays every response, to show loading states in recordings.
	Latency time.Duration
	// SearchLags has search go on finding what you've reviewed as waiting
	// for you, as GitHub's does for a while.
	SearchLags bool
	// Refuse is why GitHub turns down every change, and Down why it can't be
	// reached at all; "" for neither.
	Refuse, Down string
	// MergeTime is how much longer a merge takes, as it does on GitHub.
	MergeTime time.Duration
	// Triage is whether the viewer may label issues they file. GitHub
	// leaves the labels off, without a word, for whoever can't.
	Triage bool
}

// id hands out node IDs.
func (w *World) id(prefix string) string {
	w.nextID++
	return fmt.Sprintf("%s_%d", prefix, w.nextID)
}

// ago is a time relative to the world's "now".
func (w *World) ago(d time.Duration) time.Time { return w.Now.Add(-d) }

func (w *World) pr(id string) *PR {
	for _, p := range w.PRs {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (w *World) thread(id string) (*PR, *Thread) {
	for _, p := range w.PRs {
		for i := range p.Threads {
			if p.Threads[i].ID == id {
				return p, &p.Threads[i]
			}
		}
	}
	return nil, nil
}

func (w *World) prByNumber(repo string, n int) *PR {
	for _, p := range w.PRs {
		if p.Repo == repo && p.Number == n {
			return p
		}
	}
	return nil
}

// Diff renders a PR's files as a unified diff, like GitHub's .diff endpoint.
func (p *PR) Diff() string {
	var b strings.Builder
	for i, f := range p.Files {
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n", f.Path, f.Path)
		if f.Binary {
			fmt.Fprintf(&b, "index %07x..%07x 100644\nBinary files a/%s and b/%s differ\n", i+1, i+100, f.Path, f.Path)
			continue
		}
		if f.New {
			fmt.Fprintf(&b, "new file mode 100644\nindex 0000000..%07x\n--- /dev/null\n", i+1)
		} else {
			fmt.Fprintf(&b, "index %07x..%07x 100644\n--- a/%s\n", i+1, i+100, f.Path)
		}
		fmt.Fprintf(&b, "+++ b/%s\n%s", f.Path, f.Patch)
		if !strings.HasSuffix(f.Patch, "\n") {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// whole is the file with the patch applied: the patch's lines, and Around's
// in the gaps.
func (f File) whole() string {
	var out []string
	around := f.Around
	fill := func() string {
		if len(around) == 0 {
			return ""
		}
		l := around[0]
		around = around[1:]
		return l
	}
	for l := range strings.Lines(f.Patch) {
		l = strings.TrimSuffix(l, "\n")
		switch {
		case strings.HasPrefix(l, "@@"):
			var o, oc, n, nc int
			_, _ = fmt.Sscanf(l, "@@ -%d,%d +%d,%d", &o, &oc, &n, &nc)
			for len(out) < n-1 {
				out = append(out, fill())
			}
		case l != "" && l[0] != '-':
			out = append(out, l[1:])
		}
	}
	return strings.Join(append(out, around...), "\n") + "\n"
}

// Package conflicts finds where a pull request clashes with its base
// branch, from GitHub's API alone: no clone. GitHub says whether a pull
// request conflicts, but not where, so this works it out as git would.
//
//  1. Compare the base branch with the head: that gives the commit they
//     share (the merge base), and what the pull request changed since.
//  2. Compare the merge base with the base branch: what changed there.
//  3. Only a file changed on both sides can conflict. For each, fetch it
//     as it was at the merge base, as it is on the base branch ("ours")
//     and as it is in the pull request ("theirs"), and merge the three
//     with diff3. What diff3 can't merge are the conflicts.
//
// Files deleted on one side and changed on the other, moved to two
// different places, or binary, conflict as a whole: they're listed, not
// merged.
package conflicts

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/epiclabs-io/diff3"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// MaxFiles is how many files changed on both sides are checked. The rest
// are counted, as More.
const MaxFiles = 20

// fetchAtOnce is how many files are downloaded at the same time.
const fetchAtOnce = 6

// around is how many lines that are the same on both sides are shown
// above and below a conflict.
const around = 3

// Kind is how a file conflicts.
type Kind int

const (
	Lines         Kind = iota // some lines were changed differently on each side
	Binary                    // both changed it, and there are no lines to show
	DeletedOurs               // the base branch deleted it; the pull request changed it
	DeletedTheirs             // the pull request deleted it; the base branch changed it
	MovedApart                // each side moved it somewhere else
)

// Why says what a whole-file conflict is, with the branches' names.
func (k Kind) Why(ours, theirs string) string {
	return strings.NewReplacer("{ours}", ours, "{theirs}", theirs).Replace(whys[k])
}

var whys = map[Kind]string{
	Binary:        "changed on {ours} and on {theirs}: a binary file, which can't be shown",
	DeletedOurs:   "deleted on {ours}, and changed on {theirs}",
	DeletedTheirs: "changed on {ours}, and deleted on {theirs}",
	MovedApart:    "moved to different places on {ours} and on {theirs}",
}

// Side is one side's lines of a conflict, and where they start in its
// file, from 1. Where a side has no lines, At is the line they'd be before.
type Side struct {
	Lines []string
	At    int
}

// Hunk is one conflict: what each side has in place of the base's lines.
// Above and Below are lines on either side of it that both sides share.
type Hunk struct {
	Base, Ours, Theirs Side
	Above, Below       []string
}

// File is a file that conflicts.
type File struct {
	Path  string // in the pull request
	Was   string // in the base branch, if that's different
	Kind  Kind
	Hunks []Hunk // Lines only
}

// Report is all of a pull request's conflicts.
type Report struct {
	Ours, Theirs string // the branches: base and head
	Files        []File
	More         int // files changed on both sides beyond MaxFiles, not checked
}

// File is the conflicting file at path, if it is one.
func (r Report) File(path string) (File, bool) {
	i := slices.IndexFunc(r.Files, func(f File) bool { return f.Path == path })
	if i < 0 {
		return File{}, false
	}
	return r.Files[i], true
}

// Expected is whether GitHub says the pull request conflicts: only then is
// it worth looking. mergeState is its mergeStateStatus, if known.
func Expected(pr gh.PullRequest, mergeState string) bool {
	return pr.State == gh.StateOpen && (pr.Mergeable == gh.MergeableConflict || mergeState == "DIRTY")
}

// Source is where the files come from: GitHub.
type Source interface {
	Compare(repo, base, head string) (gh.Compared, error)
	File(repo, sha, path string) (string, error)
	Tree(repo, sha string) (map[string]string, bool, error)
}

// Find works out pr's conflicts.
func Find(src Source, pr gh.PullRequest) (Report, error) {
	r := Report{Ours: pr.BaseRef, Theirs: pr.HeadRef}
	theirs, err := src.Compare(pr.Repo, cmp.Or(pr.BaseSHA, pr.BaseRef), pr.HeadSHA)
	if err != nil {
		return r, err
	}
	ours, err := src.Compare(pr.Repo, theirs.MergeBase, theirs.Base)
	if err != nil {
		return r, err
	}
	if len(ours.Files) >= gh.CompareMost { // the base branch has moved on so far that GitHub doesn't list it all
		if ours.Files, err = fromTrees(src, pr.Repo, theirs, ours.Files); err != nil {
			return r, err
		}
	}
	both := Both(ours.Files, theirs.Files)
	if len(both) > MaxFiles {
		r.More, both = len(both)-MaxFiles, both[:MaxFiles]
	}
	found := make([]*File, len(both))
	errs := make([]error, len(both))
	var wg sync.WaitGroup
	gate := make(chan struct{}, fetchAtOnce)
	for i, p := range both {
		wg.Go(func() {
			gate <- struct{}{}
			defer func() { <-gate }()
			at := commits{repo: pr.Repo, base: theirs.MergeBase, ours: theirs.Base, theirs: pr.HeadSHA}
			found[i], errs[i] = at.check(src, p)
		})
	}
	wg.Wait()
	for i, f := range found {
		if errs[i] != nil {
			return r, errs[i]
		}
		if f != nil {
			r.Files = append(r.Files, *f)
		}
	}
	return r, nil
}

// fromTrees adds what the base branch changed of the files the pull
// request changed, which a comparison too big to list in full may leave
// out: the files' contents' SHAs at the merge base and at the base branch's
// tip say. Moves on the base branch aren't noticed.
func fromTrees(src Source, repo string, theirs gh.Compared, listed []gh.Changed) ([]gh.Changed, error) {
	var then, now map[string]string
	var cut [2]bool // GitHub left some of the tree out
	var errs [2]error
	var wg sync.WaitGroup
	wg.Go(func() { then, cut[0], errs[0] = src.Tree(repo, theirs.MergeBase) })
	wg.Go(func() { now, cut[1], errs[1] = src.Tree(repo, theirs.Base) })
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	seen := map[string]bool{}
	for _, c := range listed {
		seen[c.From()] = true
	}
	out := slices.Clone(listed)
	for _, c := range theirs.Files {
		path := c.From()
		was, before := then[path]
		is, after := now[path]
		if seen[path] || was == is || !before && cut[0] || !after && cut[1] { // unchanged, or can't be told
			continue
		}
		st := gh.ChangeModified
		switch {
		case !after:
			st = gh.ChangeRemoved
		case !before:
			st = gh.ChangeAdded
		}
		out = append(out, gh.Changed{Path: path, Status: st, Blob: is})
	}
	return out, nil
}

// Pair is a file changed on both sides.
type Pair struct{ Ours, Theirs gh.Changed }

// Both is the files changed on both sides since the merge base, matched
// by where they were then, in the order of their paths.
func Both(ours, theirs []gh.Changed) []Pair {
	was := map[string]gh.Changed{}
	for _, c := range ours {
		was[c.From()] = c
	}
	var out []Pair
	for _, c := range theirs {
		if o, ok := was[c.From()]; ok {
			out = append(out, Pair{o, c})
		}
	}
	slices.SortFunc(out, func(a, b Pair) int { return strings.Compare(a.Theirs.Path, b.Theirs.Path) })
	return out
}

// verdicts decide a pair, first match wins: a file that conflicts as a
// whole, a file that can't (nil), or one whose lines must be merged.
var verdicts = []struct {
	Is   func(Pair) bool
	Kind *Kind
}{
	{func(p Pair) bool { return p.Ours.Status == gh.ChangeRemoved && p.Theirs.Status == gh.ChangeRemoved }, nil},
	{func(p Pair) bool { return p.Ours.Blob == p.Theirs.Blob && p.Ours.Path == p.Theirs.Path }, nil}, // the same change
	{func(p Pair) bool { return p.Ours.Status == gh.ChangeRemoved }, ptr(DeletedOurs)},
	{func(p Pair) bool { return p.Theirs.Status == gh.ChangeRemoved }, ptr(DeletedTheirs)},
	{func(p Pair) bool { return p.Ours.Was != "" && p.Theirs.Was != "" && p.Ours.Path != p.Theirs.Path }, ptr(MovedApart)},
	{func(p Pair) bool { return p.Ours.Binary || p.Theirs.Binary }, ptr(Binary)},
	{func(p Pair) bool { return p.Ours.Blob == p.Theirs.Blob }, nil}, // the same contents
}

func ptr[T any](v T) *T { return &v }

// commits are the three a merge is made from.
type commits struct{ repo, base, ours, theirs string }

// check is how a pair conflicts, if it does.
func (c commits) check(src Source, p Pair) (*File, error) {
	f := &File{Path: p.Theirs.Path}
	if from := p.Theirs.From(); from != f.Path {
		f.Was = from
	}
	for _, v := range verdicts {
		if v.Is(p) {
			if v.Kind == nil {
				return nil, nil
			}
			f.Kind = *v.Kind
			return f, nil
		}
	}
	var base, ours, theirs string
	var errs [3]error
	var wg sync.WaitGroup
	if p.Ours.Status != gh.ChangeAdded && p.Theirs.Status != gh.ChangeAdded { // else both added it: no base
		wg.Go(func() { base, errs[0] = src.File(c.repo, c.base, p.Theirs.From()) })
	}
	wg.Go(func() { ours, errs[1] = src.File(c.repo, c.ours, p.Ours.Path) })
	wg.Go(func() { theirs, errs[2] = src.File(c.repo, c.theirs, p.Theirs.Path) })
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	if binary(base) || binary(ours) || binary(theirs) {
		f.Kind = Binary
		return f, nil
	}
	if f.Hunks = Merge(base, ours, theirs); len(f.Hunks) == 0 {
		return nil, nil
	}
	return f, nil
}

// binary is git's guess: a NUL in the first 8000 bytes.
func binary(s string) bool { return strings.IndexByte(s[:min(len(s), 8000)], 0) >= 0 }

// Merge is the conflicts in merging ours and theirs, both changed from
// base: none if they merge cleanly.
func Merge(base, ours, theirs string) []Hunk {
	o, a, b := lines(base), lines(ours), lines(theirs)
	var out []Hunk
	// the library's own diff (Hunt–McIlroy): its Myers misses some
	// conflicts git finds, where both sides add lines in the same place
	for _, r := range diff3.Diff3Merge(a, o, b, true) {
		c := r.Conflict
		if c == nil {
			continue
		}
		trim(c)
		h := Hunk{
			Base:   Side{Lines: c.O, At: c.OIndex + 1},
			Ours:   Side{Lines: c.A, At: c.AIndex + 1},
			Theirs: Side{Lines: c.B, At: c.BIndex + 1},
		}
		for k := 1; k <= around && c.AIndex-k >= 0 && c.BIndex-k >= 0 && a[c.AIndex-k] == b[c.BIndex-k]; k++ {
			h.Above = append([]string{a[c.AIndex-k]}, h.Above...)
		}
		ae, be := c.AIndex+len(c.A), c.BIndex+len(c.B)
		for k := 0; k < around && ae+k < len(a) && be+k < len(b) && a[ae+k] == b[be+k]; k++ {
			h.Below = append(h.Below, a[ae+k])
		}
		out = append(out, h)
	}
	return out
}

// trim leaves out of a conflict the lines at its ends that both sides
// have, as git does: added on both sides, a file conflicts only where
// they differ.
func trim(c *diff3.Conflict[string]) {
	for len(c.A) > 0 && len(c.B) > 0 && c.A[0] == c.B[0] {
		c.A, c.B, c.AIndex, c.BIndex = c.A[1:], c.B[1:], c.AIndex+1, c.BIndex+1
	}
	for n, m := len(c.A), len(c.B); n > 0 && m > 0 && c.A[n-1] == c.B[m-1]; n, m = n-1, m-1 {
		c.A, c.B = c.A[:n-1], c.B[:m-1]
	}
}

// lines splits a file into its lines, without their ends.
func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(s, "\r\n", "\n"), "\n"), "\n")
}

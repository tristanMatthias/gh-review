package sim

import (
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// The history behind a pull request, as far as comparing commits goes:
// the commit its branch was made from (the merge base), the base branch's
// latest, and its head. A file's Base is how it was at the merge base, and
// a PR's Upstream is what the base branch has changed since.

var comparePath = regexp.MustCompile(`/repos/([^/]+/[^/]+)/compare/([^/.]+)\.\.\.([^/.]+)$`)

// mergeBase is the commit p's branch was made from; tip is the base
// branch's latest.
func (p *PR) mergeBase() string { return hash(p.Repo + "#" + fmt.Sprint(p.Number) + "^base") }
func (p *PR) tip() string       { return hash(p.Repo + "@" + p.Base) }

func hash(s string) string { return fmt.Sprintf("%x", sha1.Sum([]byte(s))) }

// swap is a file whose lines (from 1) edits replace, with the hunks git
// would show around them.
func swap(path string, base []string, edits map[int]string) File {
	f := File{Path: path, Base: base}
	at := slices.Sorted(maps.Keys(edits))
	shown := map[int]bool{}
	for _, n := range at {
		for i := max(1, n-3); i <= min(len(base), n+3); i++ {
			shown[i] = true
		}
	}
	for i := 1; i <= len(base); i++ {
		if !shown[i] {
			f.Around = append(f.Around, base[i-1])
			continue
		}
		start := i
		var lines []string
		for ; i <= len(base) && shown[i]; i++ {
			if now, ok := edits[i]; ok {
				lines = append(lines, "-"+base[i-1], "+"+now)
			} else {
				lines = append(lines, " "+base[i-1])
			}
		}
		i--
		f.Patch += hunk(start, start, "", lines...)
	}
	return f
}

// before is the file at the merge base: its Base, else the patch's old side.
func (f File) before() string {
	if f.Base != nil {
		return strings.Join(f.Base, "\n") + "\n"
	}
	var out []string
	for l := range strings.Lines(f.Patch) {
		if l != "" && (l[0] == ' ' || l[0] == '-') {
			out = append(out, strings.TrimSuffix(l[1:], "\n"))
		}
	}
	return strings.Join(out, "\n") + "\n"
}

// contents is the file as it is with its changes.
func (f File) contents() string {
	if f.Binary {
		return "\x89PNG\r\n\x1a\n\x00" + hash(f.Path+f.Patch)
	}
	return f.whole()
}

func (f File) status() string {
	switch {
	case f.New:
		return "added"
	case f.Gone:
		return "removed"
	}
	return "modified"
}

// changed is f as the compare API lists it.
func (f File) changed() obj {
	adds, dels := 0, 0
	for l := range strings.Lines(f.Patch) {
		switch {
		case strings.HasPrefix(l, "+"):
			adds++
		case strings.HasPrefix(l, "-"):
			dels++
		}
	}
	o := obj{"filename": f.Path, "status": f.status(), "sha": hash(f.contents()), "additions": adds, "deletions": dels, "changes": adds + dels}
	if !f.Binary {
		o["patch"] = f.Patch
	}
	return o
}

// compare answers GitHub's comparison of two commits: the pull request's
// branch against its base, or the merge base against the base branch.
func (w *World) compare(r *http.Request, repo, base, head string) *http.Response {
	w.count("Compare")
	for _, p := range w.PRs {
		if p.Repo != repo {
			continue
		}
		var files []File
		switch {
		case head == p.sha() && (base == p.tip() || base == p.Base):
			files = p.Files
		case base == p.mergeBase() && head == p.tip():
			files = p.Upstream
		default:
			continue
		}
		out := []obj{}
		for _, f := range files {
			out = append(out, f.changed())
		}
		b, _ := json.Marshal(obj{"base_commit": obj{"sha": p.tip()}, "merge_base_commit": obj{"sha": p.mergeBase()}, "files": out})
		return reply(r, 200, string(b))
	}
	return reply(r, 404, `{"message":"Not Found"}`)
}

// contentsAt is a file at a commit of one of the pull requests, if it's there.
func (w *World) contentsAt(repo, ref, path string) (string, bool) {
	find := func(fs []File) (File, bool) {
		i := slices.IndexFunc(fs, func(f File) bool { return f.Path == path })
		if i < 0 {
			return File{}, false
		}
		return fs[i], true
	}
	for _, p := range w.PRs {
		if p.Repo != repo {
			continue
		}
		mine, inPR := find(p.Files)
		up, upstream := find(p.Upstream)
		switch {
		case ref == p.sha() && inPR && !mine.Gone:
			return mine.contents(), true
		case ref == p.tip() && upstream && !up.Gone:
			return up.contents(), true
		case ref == p.tip() && inPR && !mine.New: // the base branch hasn't touched it
			return mine.before(), true
		case ref == p.mergeBase() && inPR && !mine.New && !mine.Binary:
			return mine.before(), true
		case ref == p.mergeBase() && upstream && !up.New && !up.Binary:
			return up.before(), true
		}
	}
	return "", false
}

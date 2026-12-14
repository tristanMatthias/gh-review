package github

import (
	"fmt"
	"net/url"
)

// ChangeStatus is what happened to a file between two commits: GitHub's
// words for it.
type ChangeStatus string

const (
	ChangeAdded    ChangeStatus = "added"
	ChangeRemoved  ChangeStatus = "removed"
	ChangeModified ChangeStatus = "modified"
	ChangeRenamed  ChangeStatus = "renamed"
	ChangeCopied   ChangeStatus = "copied"
	ChangeChanged  ChangeStatus = "changed" // its mode, say
)

// Changed is a file that's different between two commits.
type Changed struct {
	Path   string // where it is now
	Was    string // where it was, if it moved
	Status ChangeStatus
	Blob   string // its contents' SHA, the same for the same contents
	Binary bool   // GitHub has no lines to show for it; false when it can't say
}

// From is where the file was before: its old name if it moved.
func (c Changed) From() string {
	if c.Was != "" {
		return c.Was
	}
	return c.Path
}

// Compared is how head differs from base, from the commit they share.
type Compared struct {
	Base, MergeBase string // SHAs
	Files           []Changed
}

// CompareMost is how many files GitHub lists in a comparison: one that has
// this many may have more.
const CompareMost = 300

// Compare is GitHub's comparison of two commits, or branches: the newest
// commit they share, and the files head has changed since. GitHub lists 300
// files at most.
func (c *Client) Compare(repo, base, head string) (Compared, error) {
	var resp struct {
		BaseCommit      struct{ SHA string } `json:"base_commit"`
		MergeBaseCommit struct{ SHA string } `json:"merge_base_commit"`
		Files           []struct {
			Filename, Status, SHA, Patch string
			PreviousFilename             string `json:"previous_filename"`
			Changes                      int
		}
	}
	// one commit a page: the files are all on the first, and the commits aren't wanted
	path := fmt.Sprintf("repos/%s/compare/%s...%s?per_page=1", repo, url.PathEscape(base), url.PathEscape(head))
	if err := c.rest.Get(path, &resp); err != nil {
		return Compared{}, fmt.Errorf("compare: %w", err)
	}
	out := Compared{Base: resp.BaseCommit.SHA, MergeBase: resp.MergeBaseCommit.SHA}
	full := len(resp.Files) >= CompareMost // GitHub leaves the patches and line counts off the later files
	for _, f := range resp.Files {
		st := ChangeStatus(f.Status)
		out.Files = append(out.Files, Changed{
			Path: f.Filename, Was: f.PreviousFilename, Status: st, Blob: f.SHA,
			// a binary file has no patch, nor any lines changed; a big one has lines
			Binary: !full && f.Patch == "" && f.Changes == 0 && (st == ChangeAdded || st == ChangeModified || st == ChangeChanged),
		})
	}
	return out, nil
}

// Tree is every file at a commit: its path, and its contents' SHA. Truncated
// is whether GitHub left some out, as it does for huge repositories.
func (c *Client) Tree(repo, sha string) (files map[string]string, truncated bool, err error) {
	var resp struct {
		Truncated bool
		Tree      []struct{ Path, Type, SHA string }
	}
	if err := c.rest.Get(fmt.Sprintf("repos/%s/git/trees/%s?recursive=1", repo, url.PathEscape(sha)), &resp); err != nil {
		return nil, false, fmt.Errorf("tree: %w", err)
	}
	files = map[string]string{}
	for _, e := range resp.Tree {
		if e.Type == "blob" {
			files[e.Path] = e.SHA
		}
	}
	return files, resp.Truncated, nil
}

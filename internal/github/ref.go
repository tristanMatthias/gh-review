package github

import (
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Ref is what a link goes to: a pull request, and maybe a place on it.
type Ref struct {
	Repo   string // owner/name
	Number int    // 0 when the link doesn't say, like a job's: Find works it out
	Place  Place
}

// Place is somewhere on a pull request.
type Place struct {
	Tab    Tab
	Anchor string // a comment, review or thread: its link's #fragment

	// a line in a file
	File   string // its path
	Sum    string // or the path's hash, which is all a link to a diff has
	Side   Side
	Line   int // in the file, or in the step's log
	Commit string

	// what ran
	Run, Job int64
	Step     int
}

// Tab is which part of a pull request a Place is in.
type Tab int

const (
	TabNone Tab = iota // the pull request as a whole
	TabConversation
	TabFiles
	TabChecks
)

func (r Ref) String() string {
	switch {
	case r.Number > 0:
		return fmt.Sprintf("%s#%d", r.Repo, r.Number)
	case r.Place.Run > 0:
		return fmt.Sprintf("%s run %d", r.Repo, r.Place.Run)
	case r.Place.Job > 0:
		return fmt.Sprintf("%s job %d", r.Repo, r.Place.Job)
	}
	return r.Repo + " " + r.Place.File
}

const repoPart = `([\w.-]+/[\w.-]+)`

var (
	linkShape     = regexp.MustCompile(`https?://[^\s<>|"')\]]+`)
	bareShape     = regexp.MustCompile(`^(?:github\.com/)?(` + repoPart + `/(?:pull|actions/runs)/\d+\S*)`) // without its https://
	graphiteShape = regexp.MustCompile(`^/github/pr/` + repoPart + `/(\d+)`)
	shortShape    = regexp.MustCompile(`(?:^|[\s(<])` + repoPart + `#(\d+)\b`) // owner/repo#12

	pullShape = regexp.MustCompile(`^/` + repoPart + `/pulls?/(\d+)(?:/([a-z]+))?`)
	runShape  = regexp.MustCompile(`^/` + repoPart + `/actions/runs/(\d+)(?:/attempts/\d+)?(?:/jobs?/(\d+))?`)
	jobShape  = regexp.MustCompile(`^/` + repoPart + `/runs/(\d+)`)
	blobShape = regexp.MustCompile(`^/` + repoPart + `/blob/([0-9a-f]{40})/(.+)$`)

	stepAnchor = regexp.MustCompile(`^step:(\d+)(?::(\d+))?`)
	diffAnchor = regexp.MustCompile(`^diff-([0-9a-f]{64})(?:([LR])(\d+))?`)
	lineAnchor = regexp.MustCompile(`^L(\d+)`)
	noteAnchor = regexp.MustCompile(`^(?:issuecomment-|discussion_r|pullrequestreview-)\w+`)
	oldAnchor  = regexp.MustCompile(`^r(\d+)$`) // a thread, on the files page
)

// ParseRef finds the first link in text that goes to a pull request or
// something on one (a comment, a line of the diff, a job, a line of its
// log), or else owner/repo#12.
func ParseRef(text string) (Ref, bool) {
	links := linkShape.FindAllString(text, -1)
	if m := bareShape.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
		links = append(links, "https://github.com/"+m[1])
	}
	for _, l := range links {
		if u, err := url.Parse(strings.TrimRight(l, ".,;:!?")); err == nil {
			if r, ok := parseLink(u); ok {
				return r, true
			}
		}
	}
	if m := shortShape.FindStringSubmatch(text); m != nil {
		n := small(m[2])
		return Ref{Repo: m[1], Number: n}, n > 0
	}
	return Ref{}, false
}

// small reads a number that fits GitHub's 32 bits (a pull request, a line),
// and number an id; 0 if s isn't one.
func small(s string) int {
	n, err := strconv.ParseInt(s, 10, 32)
	if err != nil {
		return 0
	}
	return int(n)
}

func number(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func parseLink(u *url.URL) (Ref, bool) {
	if strings.HasPrefix(u.Host, "app.graphite.") {
		if m := graphiteShape.FindStringSubmatch(u.Path); m != nil {
			return Ref{Repo: m[1], Number: small(m[2])}, true
		}
		return Ref{}, false
	}
	if m := pullShape.FindStringSubmatch(u.Path); m != nil {
		return Ref{m[1], small(m[2]), pullPlace(m[3], u)}, small(m[2]) > 0
	}
	ran := Place{Tab: TabChecks}
	if m := stepAnchor.FindStringSubmatch(u.Fragment); m != nil {
		ran.Step, ran.Line = small(m[1]), small(m[2])
	}
	pr := small(u.Query().Get("pr"))
	if m := runShape.FindStringSubmatch(u.Path); m != nil {
		ran.Run, ran.Job = number(m[2]), number(m[3])
		return Ref{m[1], pr, ran}, true
	}
	if m := jobShape.FindStringSubmatch(u.Path); m != nil {
		ran.Job = number(m[2])
		return Ref{m[1], pr, ran}, true
	}
	if m := blobShape.FindStringSubmatch(u.Path); m != nil {
		p := Place{Tab: TabFiles, Commit: m[2], File: m[3], Side: SideRight}
		if l := lineAnchor.FindStringSubmatch(u.Fragment); l != nil {
			p.Line = small(l[1])
		}
		return Ref{Repo: m[1], Place: p}, true
	}
	return Ref{}, false
}

// pullPlace is where on a pull request a link to one of its pages goes.
func pullPlace(page string, u *url.URL) Place {
	if noteAnchor.MatchString(u.Fragment) {
		return Place{Tab: TabConversation, Anchor: u.Fragment}
	}
	if m := oldAnchor.FindStringSubmatch(u.Fragment); m != nil {
		return Place{Tab: TabConversation, Anchor: "discussion_r" + m[1]}
	}
	if m := diffAnchor.FindStringSubmatch(u.Fragment); m != nil {
		side := SideRight
		if m[2] == "L" {
			side = SideLeft
		}
		return Place{Tab: TabFiles, Sum: m[1], Side: side, Line: small(m[3])}
	}
	switch page {
	case "files", "changes":
		return Place{Tab: TabFiles}
	case "checks":
		return Place{Tab: TabChecks, Job: number(u.Query().Get("check_run_id"))}
	}
	return Place{}
}

// pullOf finds the pull request that what r names is on: a run or a
// commit's, the one it's the latest of if it's on several.
func (c *Client) pullOf(r Ref) (int, error) {
	type pull struct {
		Number int
		State  string
		Head   struct{ SHA string }
	}
	sha := r.Place.Commit
	if sha == "" {
		what := fmt.Sprintf("runs/%d", r.Place.Run)
		if r.Place.Run == 0 {
			what = fmt.Sprintf("jobs/%d", r.Place.Job)
		}
		var ran struct {
			HeadSHA string `json:"head_sha"`
			Pulls   []pull `json:"pull_requests"`
		}
		if err := c.rest.Get(fmt.Sprintf("repos/%s/actions/%s", r.Repo, what), &ran); err != nil {
			return 0, err
		}
		if len(ran.Pulls) == 1 {
			return ran.Pulls[0].Number, nil
		}
		sha = ran.HeadSHA
	}
	var on []pull
	if err := c.rest.Get(fmt.Sprintf("repos/%s/commits/%s/pulls?per_page=%d", r.Repo, sha, perPage), &on); err != nil {
		return 0, err
	}
	if len(on) == 0 {
		return 0, fmt.Errorf("it isn't on a pull request")
	}
	rank := func(p pull) int {
		n := 0
		if p.Head.SHA != sha {
			n += 2
		}
		if p.State != "open" {
			n++
		}
		return n
	}
	return slices.MinFunc(on, func(a, b pull) int { return cmp.Compare(rank(a), rank(b)) }).Number, nil
}

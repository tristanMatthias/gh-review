package feedback

import (
	"net/url"
	"strings"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// longestURL is as long as a link to a new issue may be. Browsers take far
// more; GitHub turns away much more than this.
const longestURL = 8000

// cutShort ends a body that didn't all fit in the link.
const cutShort = "\n\n_…the rest didn't fit in the link: it's on your clipboard._\n"

// NewIssueURL is GitHub's page for a new issue, with this one filled in.
// If it's too long for a link, the body is cut short, and cut says so.
func NewIssueURL(in gh.NewIssue) (link string, cut bool) {
	make := func(body string) string {
		q := url.Values{"title": {in.Title}, "body": {body}}
		if len(in.Labels) > 0 {
			q.Set("labels", strings.Join(in.Labels, ","))
		}
		return "https://github.com/" + Repo + "/issues/new?" + q.Encode()
	}
	if l := make(in.Body); len(l) <= longestURL {
		return l, false
	}
	// the longest start of it that fits: find it by halves
	runes := []rune(in.Body)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if len(make(string(runes[:mid])+cutShort)) <= longestURL {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return make(string(runes[:lo]) + cutShort), true
}

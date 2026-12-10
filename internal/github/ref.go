package github

import (
	"fmt"
	"regexp"
	"strconv"
)

// Ref names a pull request: its repository and number.
type Ref struct {
	Repo   string // owner/name
	Number int
}

func (r Ref) String() string { return fmt.Sprintf("%s#%d", r.Repo, r.Number) }

const repoPart = `([\w.-]+/[\w.-]+)`

// refShapes are the ways a pull request is written, the surest first.
var refShapes = []*regexp.Regexp{
	regexp.MustCompile(`https?://[^/\s]+/` + repoPart + `/pulls?/(\d+)`),                       // GitHub's, on any host
	regexp.MustCompile(`https?://app\.graphite\.(?:dev|com)/github/pr/` + repoPart + `/(\d+)`), // Graphite's
	regexp.MustCompile(`(?:^|[\s(<])` + repoPart + `#(\d+)\b`),                                 // owner/repo#12
	regexp.MustCompile(`^\s*(?:github\.com/)?` + repoPart + `/pull/(\d+)`),                     // a link without its https://
}

// ParseRef finds the first pull request named in text: a link to it, or
// any page of it, wherever it is in a message, or owner/repo#12.
func ParseRef(text string) (Ref, bool) {
	for _, shape := range refShapes {
		if m := shape.FindStringSubmatch(text); m != nil {
			if n, err := strconv.ParseInt(m[2], 10, 32); err == nil && n > 0 { // GitHub's numbers are 32-bit
				return Ref{m[1], int(n)}, true
			}
		}
	}
	return Ref{}, false
}

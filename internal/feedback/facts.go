package feedback

import (
	"cmp"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Snapshot is everything that could be sent about where you were, taken
// when you started writing. Facts pick from it.
type Snapshot struct {
	Version string `json:"version"`
	Newer   string `json:"newer,omitempty"` // a release that's out, if there's one
	OS      string `json:"os"`
	Arch    string `json:"arch"`

	Terminal string `json:"terminal,omitempty"` // TERM_PROGRAM, or TERM
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Colors   string `json:"colors,omitempty"` // the colour profile: TrueColor, ANSI256…

	Route      string `json:"route"`                // where in the app: "pullrequest/diff"
	Background string `json:"background,omitempty"` // behind Updates: "ocean"

	PR     *PR      `json:"pr,omitempty"`     // the pull request you were on
	Screen string   `json:"screen,omitempty"` // what was on it, as text
	Error  string   `json:"error,omitempty"`  // the last error you were shown, all of it
	Keys   []string `json:"keys,omitempty"`   // the last keys you pressed, by name
	Crash  *Crash   `json:"crash,omitempty"`  // the last time it crashed

	// Private is what mustn't be sent unless you say so: the names of your
	// repositories, pull requests and branches. Facts that go by themselves
	// have them taken out.
	Private []string `json:"private,omitempty"`
}

// PR is a pull request, as far as it can be named.
type PR struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
}

// Share is when a fact is sent.
type Share int

const (
	Always  Share = iota // it can't name anything of yours: it always goes
	Usually              // it goes unless you untick it, with your names taken out
	Asked                // it could say what you're working on: only if you tick it
)

// Fact is something sent along with what you write, in a section of the
// issue that's folded away.
type Fact struct {
	ID    string // what your choice is kept by: never change it
	Name  string // its heading in the issue
	About string // what the box calls it, by its tick
	Share Share
	Kinds []string // what it's sent with; all of them if none
	Block bool     // all of it, as a block of text, rather than a line
	Value func(Snapshot) string
}

// Facts is everything that can go with feedback, in the order it's shown.
// Add a row for more.
var Facts = []Fact{
	{ID: "version", Name: "Version", Value: func(s Snapshot) string {
		if s.Newer != "" {
			return s.Version + " (" + s.Newer + " is out)"
		}
		return s.Version
	}},
	{ID: "system", Name: "System", Value: func(s Snapshot) string { return strings.Trim(s.OS+"/"+s.Arch, "/") }},
	{ID: "terminal", Name: "Terminal", Value: func(s Snapshot) string {
		var parts []string
		if s.Terminal != "" {
			parts = append(parts, s.Terminal)
		}
		if s.Width > 0 {
			parts = append(parts, fmt.Sprintf("%d×%d", s.Width, s.Height))
		}
		if s.Colors != "" {
			parts = append(parts, s.Colors)
		}
		return strings.Join(parts, ", ")
	}},
	{ID: "where", Name: "Screen", Value: func(s Snapshot) string { return s.Route }},
	{ID: "background", Name: "Background", Value: func(s Snapshot) string { return s.Background }},
	{ID: "keys", Name: "Last keys", About: "the last keys you pressed", Share: Usually, Kinds: []string{Bug},
		Value: func(s Snapshot) string {
			ks := make([]string, len(s.Keys))
			for i, k := range s.Keys {
				ks[i] = "`" + strings.ReplaceAll(k, "`", "ˋ") + "`"
			}
			return strings.Join(ks, " ")
		}},
	{ID: "error", Name: "Last error", About: "the last error", Share: Usually, Kinds: []string{Bug}, Block: true,
		Value: func(s Snapshot) string { return s.Error }},
	{ID: "crash", Name: "Crash", About: "the crash", Share: Usually, Kinds: []string{Bug}, Block: true,
		Value: func(s Snapshot) string {
			if s.Crash == nil {
				return ""
			}
			return s.Crash.String()
		}},
	{ID: "pr", Name: "Pull request", About: "the pull request", Share: Asked, Value: func(s Snapshot) string {
		if s.PR == nil {
			return ""
		}
		return fmt.Sprintf("[%s#%d](%s) %s", s.PR.Repo, s.PR.Number, s.PR.URL, s.PR.Title)
	}},
	{ID: "screen", Name: "What was on screen", About: "what's on screen, as text", Share: Asked, Block: true,
		Value: func(s Snapshot) string { return s.Screen }},
}

// For is whether the fact goes with this kind.
func (f Fact) For(kind string) bool { return len(f.Kinds) == 0 || slices.Contains(f.Kinds, kind) }

// Of is what it says about s, as it would be sent: what can't be chosen
// has your names taken out.
func (f Fact) Of(s Snapshot) string {
	v := strings.TrimSpace(f.Value(s))
	if f.Share != Asked {
		v = Redact(v, s.Private)
	}
	return v
}

// ---- redaction ----

// Hidden is what's put where something of yours was taken out.
const Hidden = "‹hidden›"

var (
	// a pull request or issue anywhere: "owner/repo#12"
	numbered = regexp.MustCompile(`[\w.-]+/[\w.-]+#\d+`)
	// a link to anything on GitHub but gh-review itself
	links = regexp.MustCompile(`https?://github\.com/[^\s)\]"'>]*[^\s)\]"'>.,;:!?]`)
	// a path to a file from the root or home, after a space or a quote:
	// all but its name goes
	paths = regexp.MustCompile(`(?m)(^|[\s("'=])(~?(?:[A-Za-z]:)?(?:[\\/][\w.@+-]+){2,})`)
)

// Redact takes out of text anything that could say what you're working on:
// links to GitHub other than gh-review's, things like owner/repo#12, the
// names in private, and the folders of paths to files.
func Redact(text string, private []string) string {
	if text == "" {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		text = strings.ReplaceAll(text, home, "~")
	}
	text = links.ReplaceAllStringFunc(text, func(l string) string {
		if strings.HasPrefix(strings.ToLower(l), strings.ToLower("https://github.com/"+Repo)) {
			return l
		}
		return Hidden
	})
	text = numbered.ReplaceAllString(text, Hidden)
	names := slices.Clone(private)
	slices.SortFunc(names, func(a, b string) int { return cmp.Compare(len(b), len(a)) }) // "acme/api-v2" before "acme/api"
	for _, n := range names {
		if n = strings.TrimSpace(n); len([]rune(n)) >= 4 {
			text = replaceFold(text, n, Hidden)
		}
	}
	return paths.ReplaceAllStringFunc(text, func(m string) string {
		at := paths.FindStringSubmatchIndex(m)
		before, p := m[:at[3]], m[at[4]:]
		parts := strings.FieldsFunc(strings.TrimPrefix(p, "~"), func(r rune) bool { return r == '/' || r == '\\' })
		if len(parts) <= 2 {
			return m
		}
		return before + "…/" + parts[len(parts)-1]
	})
}

// replaceFold replaces every old in s, whatever its case.
func replaceFold(s, old, with string) string {
	re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(old))
	return re.ReplaceAllLiteralString(s, with)
}

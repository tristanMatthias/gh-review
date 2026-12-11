package whatsnew

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/tristanmatthias/gh-review/internal/update"
)

// The clips at the top of a release's notes, put there by
// internal/tools/docs -release, are between these.
const (
	ClipsStart = "<!-- clips -->"
	ClipsEnd   = "<!-- /clips -->"
)

var clipsSection = regexp.MustCompile(`(?s)` + regexp.QuoteMeta(ClipsStart) + `.*?` + regexp.QuoteMeta(ClipsEnd) + `\s*`)

// Words is a release's notes as the app shows them: without the clips,
// which it plays itself.
func Words(notes string) string {
	return strings.TrimSpace(clipsSection.ReplaceAllString(notes, ""))
}

// rest is the notes without what fs already show, and without any heading
// that leaves with nothing under it.
func rest(notes string, fs []Feature) string {
	var out []string
	heading := ""
	for _, l := range strings.Split(Words(notes), "\n") {
		l = strings.TrimRight(l, " \r")
		if refs := pullRef.FindAllString(l, -1); len(refs) > 1 && refs[0] == refs[1] { // the commit's title had it too
			l = strings.TrimSuffix(l, refs[1])
		}
		switch {
		case strings.HasPrefix(l, "#"):
			heading = l
			continue
		case strings.TrimSpace(l) == "":
			continue
		}
		shown := false
		for _, f := range fs {
			shown = shown || f.PR != 0 && strings.Contains(l, fmt.Sprintf("(#%d)", f.PR))
		}
		if shown {
			continue
		}
		if heading != "" {
			out = append(out, "", heading, "")
			heading = ""
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// In is the features that came in a release.
func In(tag string) []Feature {
	var out []Feature
	for _, f := range Features {
		if f.In == tag {
			out = append(out, f)
		}
	}
	return out
}

// summary is a release in a line, for the list of them.
func summary(r update.Release) string {
	var titles []string
	for _, f := range In(r.Tag) {
		titles = append(titles, f.Title)
	}
	for _, l := range strings.Split(rest(r.Notes, In(r.Tag)), "\n") {
		if b, ok := strings.CutPrefix(l, "- "); ok {
			b = pullRef.ReplaceAllString(strings.ReplaceAll(strings.ReplaceAll(b, "**", ""), "`", ""), "")
			titles = append(titles, b)
		}
	}
	return strings.Join(titles, " · ")
}

var pullRef = regexp.MustCompile(` \(#\d+\)`)

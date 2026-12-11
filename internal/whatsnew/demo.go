package whatsnew

import (
	"fmt"
	"slices"
	"time"

	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/update"
)

// newestNotes is what else was in the demo's newest release.
const newestNotes = `- Copy a pull request's branch name with B (#32)

### 🐛 Fixes

- **checks:** Show runs that failed before a later one passed (#35)
- **diff:** Keep your place when a comment lands above it (#39)

### ⚡ Performance

- **conversation:** Long threads scroll without a stutter (#40)`

// demoNotes is what else was in some of the demo's older releases.
var demoNotes = map[string]string{
	"v0.13.1": "\n### 🐛 Fixes\n\n- **merge:** Merge pull requests that are in a GitHub stack (#44)",
}

// plain is the releases with nothing in Features.
var plain = []update.Release{
	{Tag: "v0.6.1", Notes: "### 🐛 Fixes\n\n- **update:** Never offer a release before its binaries are attached (#24)"},
	{Tag: "v0.4.1", Notes: "### 🐛 Fixes\n\n- **ui:** No hardcoded colours: everything from the terminal (#19)"},
	{Tag: "v0.2.0", Notes: "### 🚀 Features\n\n- **update:** Verify downloads against release checksums (#7)"},
	{Tag: "v0.1.1", Notes: "### 🐛 Fixes\n\n- **update:** Match release assets by their real names (#5)"},
}

// DemoReleases is a Lister of every release, a few days apart.
func DemoReleases() ([]update.Release, error) {
	var out []update.Release
	for _, f := range Features {
		if len(out) == 0 || out[len(out)-1].Tag != f.In {
			out = append(out, update.Release{Tag: f.In, Notes: "### 🚀 Features\n\n"})
		}
		if f.PR != 0 {
			out[len(out)-1].Notes += fmt.Sprintf("- %s (#%d)\n", f.Title, f.PR)
		}
	}
	for i := range out {
		out[i].Notes += demoNotes[out[i].Tag]
	}
	out[0].Notes += newestNotes // Features is newest first
	out = append(out, plain...)
	slices.SortFunc(out, func(a, b update.Release) int {
		if update.Newer(a.Tag, b.Tag) {
			return -1
		}
		return 1
	})
	for i := range out {
		out[i].At = ui.Now().Add(-time.Duration(i*4*24)*time.Hour - time.Hour)
	}
	return out, nil
}

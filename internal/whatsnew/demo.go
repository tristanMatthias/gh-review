package whatsnew

import (
	"fmt"
	"time"

	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/update"
)

// demoNotes is what else was in some of the demo's releases.
var demoNotes = map[string]string{
	Features[0].In: `- Copy a pull request's branch name with B (#32)

### 🐛 Fixes

- **checks:** Show runs that failed before a later one passed (#35)
- **diff:** Keep your place when a comment lands above it (#39)

### ⚡ Performance

- **conversation:** Long threads scroll without a stutter (#40)`,
	"v0.13.1": "\n### 🐛 Fixes\n\n- **merge:** Merge pull requests that are in a GitHub stack (#44)",
}

// DemoReleases is a Lister of the releases Features came in, a few days apart.
func DemoReleases() ([]update.Release, error) {
	var out []update.Release
	for _, f := range Features {
		if len(out) == 0 || out[len(out)-1].Tag != f.In {
			at := ui.Now().Add(-time.Duration(len(out)*4*24)*time.Hour - time.Hour)
			out = append(out, update.Release{Tag: f.In, At: at, Notes: "### 🚀 Features\n\n"})
		}
		if f.PR != 0 {
			out[len(out)-1].Notes += fmt.Sprintf("- %s (#%d)\n", f.Title, f.PR)
		}
	}
	for i := range out {
		out[i].Notes += demoNotes[out[i].Tag]
	}
	return out, nil
}

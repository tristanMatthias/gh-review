package whatsnew

import (
	"fmt"
	"time"

	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/update"
)

// DemoReleases is a Lister of releases like the real ones, the first with
// whatever is newest in Features.
func DemoReleases() ([]update.Release, error) {
	ago := func(d int) time.Time { return ui.Now().Add(-time.Duration(d*24)*time.Hour - time.Hour) }
	newest := update.Release{Tag: Features[0].In, At: ago(0), Notes: "### 🚀 Features\n\n"}
	for _, f := range In(newest.Tag) {
		newest.Notes += fmt.Sprintf("- %s (#%d)\n", f.Title, f.PR)
	}
	newest.Notes += `- Copy a pull request's branch name with B (#32)

### 🐛 Fixes

- **checks:** Show runs that failed before a later one passed (#35)
- **diff:** Keep your place when a comment lands above it (#39)

### ⚡ Performance

- **conversation:** Long threads scroll without a stutter (#40)`
	return []update.Release{
		newest,
		{Tag: "v0.13.1", At: ago(2), Notes: "### 🐛 Fixes\n\n- **merge:** Merge pull requests that are in a GitHub stack (#44)"},
		{Tag: "v0.13.0", At: ago(5), Notes: "### 🚀 Features\n\n- Zen mode, a full-screen review game (#34)\n- A markdown viewer with tickable tasks (#33)"},
		{Tag: "v0.12.0", At: ago(9), Notes: "### 🚀 Features\n\n- Edit comments, reviews, descriptions and titles (#31)"},
		{Tag: "v0.11.0", At: ago(16), Notes: "### 🚀 Features\n\n- The Updates home screen: a card for each thing that needs you (#28)"},
		{Tag: "v0.10.0", At: ago(24), Notes: "### 🚀 Features\n\n- **checks:** A tab for the checks, with their logs (#25)"},
	}, nil
}

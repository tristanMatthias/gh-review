package sim

import (
	"strings"
	"testing"

	"github.com/tristanmatthias/gh-review/internal/conflicts"
	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// The pull request that conflicts really does: three of the four files it
// and main both changed, one of them binary.
func TestConflicts(t *testing.T) {
	w := New()
	c := w.Client()
	pr, err := c.Find(gh.Ref{Repo: "acme/infra", Number: 88})
	if err != nil {
		t.Fatal(err)
	}
	if pr.BaseSHA == "" {
		t.Fatal("no base commit")
	}
	r, err := conflicts.Find(c, pr)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		kind  conflicts.Kind
		hunks int
	}{"docs/db-diagram.png": {conflicts.Binary, 0}, "modules/db/main.tf": {conflicts.Lines, 2}, "modules/db/variables.tf": {conflicts.Lines, 1}}
	if len(r.Files) != len(want) {
		t.Fatalf("%d files conflict: %+v", len(r.Files), r.Files)
	}
	for _, f := range r.Files {
		if w, ok := want[f.Path]; !ok || f.Kind != w.kind || len(f.Hunks) != w.hunks {
			t.Errorf("%s: %v with %d conflicts", f.Path, f.Kind, len(f.Hunks))
		}
	}
	if h := r.Files[1].Hunks[0]; h.Ours.Lines[0] != `  engine_version = "16.6"` || h.Theirs.Lines[0] != `  engine_version = "17.2"` || h.Ours.At != 4 {
		t.Errorf("%+v", h)
	}
	if w.Asked("Compare") != 2 {
		t.Errorf("compared %d times", w.Asked("Compare"))
	}
	// the diff of the binary file is GitHub's
	files, err := c.Diff("acme/infra", 88)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Binary files a/docs/db-diagram.png and b/docs/db-diagram.png differ"; !strings.Contains(files, want) {
		t.Errorf("no %q in %s", want, files)
	}
}

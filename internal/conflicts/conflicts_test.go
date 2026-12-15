package conflicts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// fixture is a three-way merge from testdata: base, ours and theirs.
func fixture(t *testing.T, name string) (base, ours, theirs string) {
	t.Helper()
	read := func(side string) string {
		b, err := os.ReadFile(filepath.Join("testdata", name, side))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	return read("base"), read("ours"), read("theirs")
}

func TestMergeConflict(t *testing.T) {
	hs := Merge(fixture(t, "engine"))
	if len(hs) != 2 {
		t.Fatalf("%d conflicts: %+v", len(hs), hs)
	}
	want := Hunk{
		Base:   Side{Lines: []string{`  engine_version = "16.4"`}, At: 4},
		Ours:   Side{Lines: []string{`  engine_version = "16.6"`}, At: 4},
		Theirs: Side{Lines: []string{`  engine_version = "17.2"`}, At: 4},
		Above:  []string{`resource "aws_db_instance" "main" {`, `  identifier     = "acme-${var.env}"`, `  engine         = "postgres"`},
		Below:  []string{`  instance_class = var.instance_class`, ``},
	}
	if !reflect.DeepEqual(hs[0], want) {
		t.Errorf("first:\n got %+v\nwant %+v", hs[0], want)
	}
	// side by side changes, one line each, conflict too, as in git
	second := hs[1]
	if second.Ours.At != 7 || second.Theirs.At != 7 || len(second.Ours.Lines) != 2 || len(second.Theirs.Lines) != 2 {
		t.Errorf("second: %+v", second)
	}
	if !strings.Contains(second.Ours.Lines[1], "14") || !strings.Contains(second.Theirs.Lines[0], "pg17") {
		t.Errorf("second's sides: %q | %q", second.Ours.Lines, second.Theirs.Lines)
	}
}

func TestMergeClean(t *testing.T) {
	if hs := Merge(fixture(t, "clean")); len(hs) != 0 {
		t.Errorf("changes far apart conflict: %+v", hs)
	}
}

// Added on both sides, differently: everything conflicts, from nothing.
func TestMergeAddedOnBoth(t *testing.T) {
	hs := Merge(fixture(t, "added"))
	if len(hs) != 1 || len(hs[0].Base.Lines) != 0 || hs[0].Ours.Lines[0] != `  default = "eu-west-1"` || hs[0].Theirs.At != 2 {
		t.Errorf("%+v", hs)
	}
}

func TestBoth(t *testing.T) {
	ours := []gh.Changed{
		{Path: "a.go", Status: gh.ChangeModified},
		{Path: "only-ours.go", Status: gh.ChangeModified},
		{Path: "new/b.go", Was: "b.go", Status: gh.ChangeRenamed},
		{Path: "c.go", Status: gh.ChangeRemoved},
	}
	theirs := []gh.Changed{
		{Path: "c.go", Status: gh.ChangeModified},
		{Path: "b.go", Status: gh.ChangeModified},
		{Path: "a.go", Status: gh.ChangeModified},
		{Path: "only-theirs.go", Status: gh.ChangeAdded},
	}
	var got []string
	for _, p := range Both(ours, theirs) {
		got = append(got, p.Ours.Path+"|"+p.Theirs.Path)
	}
	if want := []string{"a.go|a.go", "new/b.go|b.go", "c.go|c.go"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// repo is a GitHub with three commits: the merge base, the base branch's
// tip ("main") and the pull request's head ("head").
type repo struct {
	files   map[string]map[string]string // commit → path → contents
	changed map[string][]gh.Changed      // "base...head" → changes
	mu      sync.Mutex
	fetched []string
}

func (r *repo) Compare(_, base, head string) (gh.Compared, error) {
	fs, ok := r.changed[base+"..."+head]
	if !ok {
		return gh.Compared{}, fmt.Errorf("no comparison %s...%s", base, head)
	}
	return gh.Compared{Base: "main", MergeBase: "mb", Files: fs}, nil
}

// Tree is the files at a commit, with their contents as their SHAs.
func (r *repo) Tree(_, sha string) (map[string]string, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fetched = append(r.fetched, sha+":/")
	out := map[string]string{}
	for p, s := range r.files[sha] {
		out[p] = s
	}
	return out, false, nil
}

func (r *repo) File(_, sha, path string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fetched = append(r.fetched, sha+":"+path)
	s, ok := r.files[sha][path]
	if !ok {
		return "", errors.New("404 " + sha + ":" + path)
	}
	return s, nil
}

// world is a repository where every kind of conflict happens at once.
func world(t *testing.T) *repo {
	base, ours, theirs := fixture(t, "engine")
	cb, co, ct := fixture(t, "clean")
	png := "\x89PNG\r\n\x1a\n\x00\x00"
	return &repo{
		files: map[string]map[string]string{
			"mb":   {"db.tf": base, "README.md": cb, "legacy.tf": "a\n", "old.tf": base, "logo.png": png, "same.tf": "x\n", "moved.tf": "m\n"},
			"main": {"db.tf": ours, "README.md": co, "old.tf": ours, "logo.png": png + "1", "same.tf": "y\n", "here.tf": "m\n"},
			"head": {"db.tf": theirs, "README.md": ct, "legacy.tf": "b\n", "new.tf": theirs, "logo.png": png + "2", "same.tf": "y\n", "there.tf": "m\n"},
		},
		changed: map[string][]gh.Changed{
			"main...head": { // what the pull request changed, from the merge base
				{Path: "db.tf", Status: gh.ChangeModified, Blob: "t1"},
				{Path: "README.md", Status: gh.ChangeModified, Blob: "t2"},
				{Path: "legacy.tf", Status: gh.ChangeModified, Blob: "t3"},
				{Path: "new.tf", Was: "old.tf", Status: gh.ChangeRenamed, Blob: "t4"},
				{Path: "logo.png", Status: gh.ChangeModified, Blob: "t5", Binary: true},
				{Path: "same.tf", Status: gh.ChangeModified, Blob: "same"},
				{Path: "there.tf", Was: "moved.tf", Status: gh.ChangeRenamed, Blob: "m"},
				{Path: "only-theirs.tf", Status: gh.ChangeAdded, Blob: "t6"},
			},
			"mb...main": { // what the base branch changed
				{Path: "db.tf", Status: gh.ChangeModified, Blob: "o1"},
				{Path: "README.md", Status: gh.ChangeModified, Blob: "o2"},
				{Path: "legacy.tf", Status: gh.ChangeRemoved, Blob: "0"},
				{Path: "old.tf", Status: gh.ChangeModified, Blob: "o4"},
				{Path: "logo.png", Status: gh.ChangeModified, Blob: "o5", Binary: true},
				{Path: "same.tf", Status: gh.ChangeModified, Blob: "same"},
				{Path: "here.tf", Was: "moved.tf", Status: gh.ChangeRenamed, Blob: "m"},
			},
		},
	}
}

var pg17 = gh.PullRequest{Repo: "acme/infra", BaseRef: "main", HeadRef: "pg17", BaseSHA: "main", HeadSHA: "head", Mergeable: gh.MergeableConflict, State: gh.StateOpen}

func TestFind(t *testing.T) {
	r := world(t)
	rep, err := Find(r, pg17)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Kind{}
	for _, f := range rep.Files {
		got[f.Path] = f.Kind
	}
	want := map[string]Kind{"db.tf": Lines, "new.tf": Lines, "legacy.tf": DeletedOurs, "logo.png": Binary, "there.tf": MovedApart}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if rep.Ours != "main" || rep.Theirs != "pg17" || rep.More != 0 {
		t.Errorf("%+v", rep)
	}
	if f, _ := rep.File("new.tf"); f.Was != "old.tf" || len(f.Hunks) != 2 {
		t.Errorf("the renamed file: %+v", f)
	}
	for _, f := range r.fetched {
		if strings.Contains(f, "logo.png") || strings.Contains(f, "same.tf") || strings.Contains(f, "legacy.tf") {
			t.Errorf("fetched %s, which can't be merged or needn't be", f)
		}
	}
	if !slices.Contains(r.fetched, "mb:old.tf") || !slices.Contains(r.fetched, "head:new.tf") {
		t.Errorf("a rename is merged from where it was: fetched %q", r.fetched)
	}
}

// A file that turns out to be binary isn't merged.
func TestFindBinaryContents(t *testing.T) {
	r := world(t)
	r.files["head"]["db.tf"] += "\x00"
	rep, err := Find(r, pg17)
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := rep.File("db.tf"); f.Kind != Binary || f.Hunks != nil {
		t.Errorf("%+v", f)
	}
}

func TestFindMore(t *testing.T) {
	r := world(t)
	var ours, theirs []gh.Changed
	for i := range MaxFiles + 3 {
		p := fmt.Sprintf("f%02d.png", i)
		ours = append(ours, gh.Changed{Path: p, Status: gh.ChangeModified, Blob: "o", Binary: true})
		theirs = append(theirs, gh.Changed{Path: p, Status: gh.ChangeModified, Blob: "t", Binary: true})
	}
	r.changed["mb...main"], r.changed["main...head"] = ours, theirs
	rep, err := Find(r, pg17)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Files) != MaxFiles || rep.More != 3 {
		t.Errorf("%d files and %d more", len(rep.Files), rep.More)
	}
}

func TestFindFails(t *testing.T) {
	r := world(t)
	delete(r.files["mb"], "db.tf")
	if _, err := Find(r, pg17); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("%v", err)
	}
}

func TestWhy(t *testing.T) {
	if got := DeletedOurs.Why("main", "pg17"); got != "deleted on main, and changed on pg17" {
		t.Error(got)
	}
}

// When the base branch has changed more files than GitHub lists, what it
// changed of the pull request's files is found from the trees.
func TestFindTooManyToList(t *testing.T) {
	r := world(t)
	var many []gh.Changed
	for i := range gh.CompareMost {
		many = append(many, gh.Changed{Path: fmt.Sprintf("other/%03d.go", i), Status: gh.ChangeModified, Blob: "x"})
	}
	r.changed["mb...main"] = many
	rep, err := Find(r, pg17)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Kind{}
	for _, f := range rep.Files {
		got[f.Path] = f.Kind
	}
	// moves on main aren't seen this way: main moved moved.tf, so to the
	// trees it deleted it
	want := map[string]Kind{"db.tf": Lines, "new.tf": Lines, "legacy.tf": DeletedOurs, "logo.png": Binary, "there.tf": DeletedOurs}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if !slices.Contains(r.fetched, "mb:/") || !slices.Contains(r.fetched, "main:/") {
		t.Errorf("no trees: %q", r.fetched)
	}
}

// Package update finds newer releases of gh-review and installs them in place.
package update

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	statedir "github.com/tristanmatthias/gh-review/internal/state"
)

// Repo is where releases are published.
const Repo = "tristanMatthias/gh-review"

// version is set at build time with -ldflags "-X .../internal/update.version=v1.2.3".
// When unset, the module version Go stamps from the git tag is used.
var version string

// SetVersion overrides the detected version, for demos and screenshots.
func SetVersion(v string) { version = v }

// Version is the running build's version, or "dev" for an untagged build.
func Version() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && parse(bi.Main.Version) != nil {
		return bi.Main.Version
	}
	return "dev"
}

// Release is a published GitHub release.
type Release struct {
	Tag    string  `json:"tag_name"`
	Notes  string  `json:"body"`
	URL    string  `json:"html_url"`
	Assets []Asset `json:"assets"`

	At         time.Time `json:"published_at"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
}

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

// Latest fetches the newest non-prerelease release.
func Latest() (Release, error) {
	c, err := api.DefaultRESTClient()
	if err != nil {
		return Release{}, err
	}
	var r Release
	err = c.Get("repos/"+Repo+"/releases/latest", &r)
	return r, err
}

// Releases is every release, newest first.
func Releases() ([]Release, error) {
	c, err := api.DefaultRESTClient()
	if err != nil {
		return nil, err
	}
	var all []Release
	for page := 1; ; page++ {
		var rs []Release
		if err := c.Get(fmt.Sprintf("repos/%s/releases?per_page=100&page=%d", Repo, page), &rs); err != nil {
			return nil, err
		}
		for _, r := range rs {
			if !r.Draft && !r.Prerelease {
				all = append(all, r)
			}
		}
		if len(rs) < 100 {
			break
		}
	}
	slices.SortStableFunc(all, func(a, b Release) int { return b.At.Compare(a.At) })
	return all, nil
}

// Check returns the latest release if it is newer than the running build and
// not one the user chose to skip. Dev builds never see updates.
func Check() (Release, bool, error) {
	if os.Getenv("GH_REVIEW_NO_UPDATE_CHECK") != "" || Version() == "dev" {
		return Release{}, false, nil
	}
	r, err := Latest()
	if err != nil {
		return Release{}, false, err
	}
	if !Newer(r.Tag, Version()) || loadState().Skipped == r.Tag || !r.HasBuild() {
		return r, false, nil
	}
	return r, true, nil
}

// HasBuild is whether r has a binary for this machine yet: a release is
// visible a little before its builds are attached.
func (r Release) HasBuild() bool {
	want := AssetName(runtime.GOOS, runtime.GOARCH)
	for _, a := range r.Assets {
		if a.Name == want {
			return true
		}
	}
	return false
}

// Newer reports whether version a is strictly newer than b ("v1.2.3" form;
// pre-release suffixes sort before the release).
func Newer(a, b string) bool {
	pa, pb := parse(a), parse(b)
	if pa == nil || pb == nil {
		return false
	}
	for i := range 3 {
		if c := cmp.Compare(pa[i], pb[i]); c != 0 {
			return c > 0
		}
	}
	return pa[3] > pb[3] // 1 = release, 0 = pre-release
}

// parse turns "v1.2.3[-pre][+meta]" into [major minor patch isRelease].
func parse(v string) []int {
	v, ok := strings.CutPrefix(v, "v")
	if !ok {
		return nil
	}
	v, _, _ = strings.Cut(v, "+")
	core, pre, hasPre := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return nil
	}
	out := make([]int, 4)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out[i] = n
	}
	if !hasPre || pre == "" {
		out[3] = 1
	}
	// Go pseudo-versions (v0.0.0-2026…-abcdef) are untagged builds.
	if hasPre && strings.Count(pre, "-") >= 1 && len(pre) > 14 {
		return nil
	}
	return out
}

// AssetName is the binary gh-extension-precompile publishes for a platform.
func AssetName(goos, goarch string) string {
	name := goos + "-" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

// Apply installs r over the running binary. Installed as a gh extension, it
// defers to `gh extension upgrade` so gh's bookkeeping stays right.
func Apply(r Release) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	if isExtension(exe) {
		out, err := exec.Command("gh", "extension", "upgrade", "review").CombinedOutput()
		if err != nil {
			return fmt.Errorf("gh extension upgrade: %w: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	want := AssetName(runtime.GOOS, runtime.GOARCH)
	for _, a := range r.Assets {
		if a.Name == want {
			sum, err := expectedSum(r, want)
			if err != nil {
				return err
			}
			return replace(exe, a.URL, sum)
		}
	}
	return fmt.Errorf("no %s build in %s; see %s", runtime.GOOS+"/"+runtime.GOARCH, r.Tag, r.URL)
}

func isExtension(exe string) bool {
	return strings.Contains(filepath.ToSlash(exe), "/extensions/gh-review/")
}

var httpClient = &http.Client{Timeout: 5 * time.Minute}

// expectedSum is name's SHA-256 from the release's checksums.txt, or "" for
// releases published before checksums were.
func expectedSum(r Release, name string) (string, error) {
	for _, a := range r.Assets {
		if a.Name != "checksums.txt" {
			continue
		}
		resp, err := httpClient.Get(a.URL)
		if err != nil {
			return "", err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("download checksums: %s", resp.Status)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return "", err
		}
		if sum := findSum(string(b), name); sum != "" {
			return sum, nil
		}
		return "", fmt.Errorf("checksums.txt has no entry for %s", name)
	}
	return "", nil
}

// findSum reads `sha256sum` output ("<hex>  <name>" per line).
func findSum(sums, name string) string {
	for line := range strings.Lines(sums) {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0])
		}
	}
	return ""
}

// replace downloads url next to exe, checks it against sum (when there is
// one), and swaps it in atomically.
func replace(exe, url, sum string) error {
	resp, err := httpClient.Get(url)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", url, resp.Status)
	}
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".gh-review-update-*")
	if err != nil {
		return fmt.Errorf("can't write next to %s (try sudo or reinstall): %w", exe, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), resp.Body); err != nil {
		_ = tmp.Close()
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); sum != "" && got != sum {
		_ = tmp.Close()
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s; not installed", url, got, sum)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	// Windows can't overwrite a running binary, but it can rename it.
	if runtime.GOOS == "windows" {
		old := exe + ".old"
		_ = os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			return err
		}
	}
	return os.Rename(tmp.Name(), exe)
}

// Cleanup removes what a previous update on Windows left behind (the old
// binary can't be deleted while it is running, so it is renamed instead).
func Cleanup() {
	if runtime.GOOS != "windows" {
		return
	}
	if exe, err := os.Executable(); err == nil {
		_ = os.Remove(exe + ".old")
	}
}

// Skip remembers that the user doesn't want to hear about tag again.
func Skip(tag string) error {
	s := loadState()
	s.Skipped = tag
	return saveState(s)
}

type state struct {
	Skipped string `json:"skipped,omitempty"`
}

func statePath() string { return statedir.Path("update.json") }

func loadState() state {
	var s state
	if b, err := os.ReadFile(statePath()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func saveState(s state) error {
	p := statePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

// Run is the `gh review update` command.
func Run(w io.Writer) error {
	r, err := Latest()
	if err != nil {
		return err
	}
	cur := Version()
	if cur != "dev" && !Newer(r.Tag, cur) {
		_, _ = fmt.Fprintf(w, "gh-review %s is the latest version\n", cur)
		return nil
	}
	_, _ = fmt.Fprintf(w, "Updating gh-review %s → %s…\n", cur, r.Tag)
	if err := Apply(r); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(w, "Updated to %s\n", r.Tag)
	return nil
}

package update

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const newBinary = "new binary contents"

func sumOf(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func server(t *testing.T, files map[string]string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func fakeExe(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "gh-review")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func TestFindSum(t *testing.T) {
	sums := "aaa  darwin-arm64\nBBB *linux-amd64\nccc  windows-amd64.exe\n"
	for name, want := range map[string]string{"darwin-arm64": "aaa", "linux-amd64": "bbb", "windows-amd64.exe": "ccc", "freebsd-386": ""} {
		if got := findSum(sums, name); got != want {
			t.Errorf("findSum(%s) = %q, want %q", name, got, want)
		}
	}
}

func TestReplaceVerifiesChecksum(t *testing.T) {
	s := server(t, map[string]string{"bin": newBinary})
	exe := fakeExe(t)
	if err := replace(exe, s.URL+"/bin", sumOf(newBinary)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != newBinary {
		t.Fatalf("exe = %q", b)
	}
	if fi, _ := os.Stat(exe); runtime.GOOS != "windows" && fi.Mode().Perm()&0o100 == 0 { // Windows has no exec bit
		t.Error("new binary is not executable")
	}
}

func TestReplaceRejectsBadChecksum(t *testing.T) {
	s := server(t, map[string]string{"bin": newBinary})
	exe := fakeExe(t)
	err := replace(exe, s.URL+"/bin", sumOf("something else"))
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Fatal("binary was replaced despite a bad checksum")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".gh-review-update-*")); len(left) > 0 {
		t.Errorf("temp files left behind: %v", left)
	}
}

func TestReplaceDownloadFails(t *testing.T) {
	s := server(t, nil)
	exe := fakeExe(t)
	if err := replace(exe, s.URL+"/missing", ""); err == nil {
		t.Fatal("want error on 404")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Fatal("binary changed after a failed download")
	}
}

func TestExpectedSum(t *testing.T) {
	s := server(t, map[string]string{"checksums.txt": sumOf(newBinary) + "  darwin-arm64\n"})
	rel := Release{Assets: []Asset{{Name: "darwin-arm64"}, {Name: "checksums.txt", URL: s.URL + "/checksums.txt"}}}
	if got, err := expectedSum(rel, "darwin-arm64"); err != nil || got != sumOf(newBinary) {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := expectedSum(rel, "linux-amd64"); err == nil {
		t.Error("a checksums file without our entry must fail")
	}
	if got, err := expectedSum(Release{}, "darwin-arm64"); got != "" || err != nil {
		t.Errorf("old release without checksums: %q, %v", got, err)
	}
}

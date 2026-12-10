package update

import (
	"runtime"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"v1.2.3", "v1.2.2", true},
		{"v1.10.0", "v1.9.9", true},
		{"v2.0.0", "v1.99.99", true},
		{"v1.2.3", "v1.2.3", false},
		{"v1.2.2", "v1.2.3", false},
		{"v1.2.3", "v1.2.3-rc.1", true},
		{"v1.2.3-rc.1", "v1.2.3", false},
		{"v1.2.3", "v1.2.3+dirty", false},
		{"v1.2.3", "dev", false},
		{"garbage", "v1.0.0", false},
		{"v1.0.1", "v0.0.0-20261208010203-abcdef123456", false}, // pseudo-version: untagged build
	} {
		if got := Newer(tc.a, tc.b); got != tc.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestAssetName(t *testing.T) {
	if got := AssetName("darwin", "arm64"); got != "darwin-arm64" {
		t.Error(got)
	}
	if got := AssetName("windows", "amd64"); got != "windows-amd64.exe" {
		t.Error(got)
	}
}

func TestIsExtension(t *testing.T) {
	if !isExtension("/home/me/.local/share/gh/extensions/gh-review/gh-review") {
		t.Error("extension path not detected")
	}
	if isExtension("/home/me/go/bin/gh-review") {
		t.Error("go install path detected as extension")
	}
}

func TestSkip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("AppData", dir)
	if err := Skip("v9.9.9"); err != nil {
		t.Fatal(err)
	}
	if got := loadState().Skipped; got != "v9.9.9" {
		t.Errorf("skipped = %q", got)
	}
}

func TestCheckDevBuild(t *testing.T) {
	version = ""
	if _, ok, err := Check(); ok || err != nil {
		t.Errorf("dev build should never be offered an update: ok=%v err=%v", ok, err)
	}
}

func TestHasBuild(t *testing.T) {
	r := Release{Tag: "v9.0.0"}
	if r.HasBuild() {
		t.Fatal("no assets yet, but HasBuild")
	}
	r.Assets = append(r.Assets, Asset{Name: AssetName(runtime.GOOS, runtime.GOARCH)})
	if !r.HasBuild() {
		t.Fatal("has this machine's build, but not HasBuild")
	}
}

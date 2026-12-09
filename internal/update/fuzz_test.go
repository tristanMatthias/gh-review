package update

import "testing"

func FuzzNewer(f *testing.F) {
	for _, s := range []string{"v1.2.3", "v1.2.3-rc.1", "v0.0.0-20261208010203-abcdef123456", "v1.2.3+dirty", "dev", "", "v1..2", "v-1.0.0"} {
		f.Add(s, "v1.0.0")
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		if Newer(a, a) {
			t.Errorf("%q newer than itself", a)
		}
		if Newer(a, b) && Newer(b, a) {
			t.Errorf("%q and %q each newer than the other", a, b)
		}
	})
}

func FuzzFindSum(f *testing.F) {
	f.Add("abc  darwin-arm64\n", "darwin-arm64")
	f.Fuzz(func(t *testing.T, sums, name string) { _ = findSum(sums, name) })
}

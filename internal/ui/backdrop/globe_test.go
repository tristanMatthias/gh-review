package backdrop

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestSun: it's over the right place: the tropics at the solstices, the
// equator at the equinoxes, and 0° at about noon.
func TestSun(t *testing.T) {
	for _, c := range []struct {
		day      time.Month
		date     int
		hour     float64
		lat, lon float64
	}{{time.June, 21, 12, 23.4, 0}, {time.December, 21, 12, -23.4, 0}, {time.March, 20, 18, 0, -90}, {time.September, 22, 6, 0, 90}} {
		day := time.Date(2026, c.day, c.date, 0, 0, 0, 0, time.UTC).YearDay()
		p := sunOver(float64(day)/365.25, c.hour*3600)
		lat, lon := p.lat*180/math.Pi, math.Remainder(p.lon*180/math.Pi, 360)
		if math.Abs(lat-c.lat) > 1 || math.Abs(lon-c.lon) > 4.5 {
			t.Errorf("%s %d at %v: over %.1f, %.1f, want %v, %v", c.day, c.date, c.hour, lat, lon, c.lat, c.lon)
		}
	}
}

// TestMaps: places are where they should be on them.
func TestMaps(t *testing.T) {
	g := bakeGround()
	for name, c := range map[string]struct {
		lat, lon float64
		sea      bool
	}{"the Sahara": {23, 10, false}, "Brazil": {-10, -52, false}, "the Pacific": {0, -140, true}, "Australia": {-25, 134, false}, "the Indian Ocean": {-30, 80, true}} {
		u, v := onMap(towards(c.lat*math.Pi/180, c.lon*math.Pi/180))
		if sea := g.sea[int(v*float32(g.h))*g.w+int(u*float32(g.w))] > 0.5; sea != c.sea {
			t.Errorf("%s: sea is %v", name, sea)
		}
	}
}

// TestWeather: heavy rain is a storm with cloud over it, and where a photo
// has nothing the usual clouds do.
func TestWeather(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, skyW, skyH))
	img.Set(100, 120, color.RGBA{255, 0, 0, 255})
	img.Set(200, 120, color.RGBA{0, 200, 0, 255})
	w := &weather{clouds: &chart{skyW, skyH, make([]float32, skyW*skyH)}}
	w.rainy(img)
	if len(w.storms) != 1 || w.clouds.v[120*skyW+100] < 0.9 || w.clouds.v[120*skyW+200] == 0 || w.clouds.v[0] != 0 {
		t.Errorf("%d storms", len(w.storms))
	}
	night := cloudy(image.NewRGBA(image.Rect(0, 0, skyW, skyH)), usual().clouds)
	if got, want := night.v[120*skyW+100], usual().clouds.soften().v[120*skyW+100]; got != want {
		t.Errorf("no photo: %v, want %v", got, want)
	}
}

// TestPicture: it's fetched once and kept, the kept one does when there's
// no getting another, and what isn't a map is refused.
func TestPicture(t *testing.T) {
	home := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(k, home)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, skyW, skyH))); err != nil {
		t.Fatal(err)
	}
	asked, reply := 0, b.Bytes()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { asked++; _, _ = w.Write(reply) }))
	defer s.Close()
	for range 2 {
		if _, err := picture("test", s.URL, time.Hour); err != nil || asked != 1 {
			t.Fatalf("asked %d times: %v", asked, err)
		}
	}
	reply = []byte("<html>")
	if _, err := picture("test", s.URL, 0); err != nil || asked != 2 {
		t.Fatalf("the kept one: asked %d times: %v", asked, err)
	}
	if _, err := picture("other", s.URL, 0); err == nil {
		t.Fatal("took a web page for a map")
	}
}

package backdrop

import (
	"bytes"
	"embed"
	"errors"
	"image"
	_ "image/jpeg" // what the maps are
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// What the globe is made of: maps of the whole world, from NASA, with
// longitude across and latitude down.
//
// The land (Blue Marble) and the lights of its cities (Earth at Night) come
// with the app. So do the clouds of one day, for when there's no other. The
// weather is fetched while the globe's showing: clouds as satellites saw
// them yesterday, the last day they've been all the way round, and the rain
// of a few hours ago. Those are two pictures of the whole world, the same
// for everyone: nothing about you is in the asking.
//
// We acknowledge the use of imagery provided by services from NASA's Global
// Imagery Browse Services (GIBS), part of NASA's Earth Science Data and
// Information System (ESDIS).

//go:embed earth/*.jpg
var earthFiles embed.FS

// Live is whether the globe may fetch the weather.
var Live bool

// chart is a value for each place in the world, 0–1.
type chart struct {
	w, h int
	v    []float32
}

// at is a chart at a place: x across and y down, in its own pixels,
// smoothly between them.
func (c *chart) at(x, y float32) float32 {
	xi, fx := floor32(x - 0.5)
	yi, fy := floor32(max(0.5, y) - 0.5)
	x0, x1 := (xi+c.w)%c.w, (xi+1+c.w)%c.w
	r0, r1 := min(c.h-1, yi)*c.w, min(c.h-1, yi+1)*c.w
	top := lerp(c.v[r0+x0], c.v[r0+x1], fx)
	return lerp(top, lerp(c.v[r1+x0], c.v[r1+x1], fx), fy)
}

// weather is what the sky's doing, all over the world.
type weather struct {
	clouds *chart
	storms []place // where it's pouring
}

type place struct{ lat, lon float64 } // in radians

const skyW, skyH = 512, 256

func worldMap(name string) image.Image {
	b, err := earthFiles.ReadFile("earth/" + name)
	if err != nil {
		panic(err) // it's part of the app
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	return img
}

func pixel(m image.Image, x, y int) (r, g, b, a float32) {
	p := m.Bounds().Min
	R, G, B, A := m.At(p.X+x, p.Y+y).RGBA()
	return float32(R) / 65535, float32(G) / 65535, float32(B) / 65535, float32(A) / 65535
}

// cloudy picks the clouds out of a photograph of the world: what's white
// that the land under it isn't. Where it has none, as there's no light to
// take one by in a polar winter, they're from instead.
func cloudy(photo image.Image, instead *chart) *chart {
	land := worldMap("land.jpg")
	k := land.Bounds().Dx() / skyW
	c := &chart{skyW, skyH, make([]float32, skyW*skyH)}
	parallel(skyH, func(j int) {
		for i := range skyW {
			r, g, b, _ := pixel(photo, i, j)
			at := &c.v[j*skyW+i]
			if r+g+b < 0.02 {
				if instead != nil {
					*at = instead.v[j*skyW+i]
				}
				continue
			}
			lr, lg, lb, _ := pixel(land, i*k, j*k)
			under := min(lr, lg, lb)
			*at = smooth32(0.22, 0.88, (min(r, g, b)-under*0.85)/(1-under*0.85)) * (1 - 0.7*smooth32(0.6, 0.9, under))
		}
	})
	return c.soften()
}

// soften evens a chart out a little, so nothing on it is finer than shows.
func (c *chart) soften() *chart {
	out := &chart{c.w, c.h, make([]float32, len(c.v))}
	parallel(c.h, func(j int) {
		up, down := max(0, j-1)*c.w, min(c.h-1, j+1)*c.w
		for i := range c.w {
			l, r := (i+c.w-1)%c.w, (i+1)%c.w
			out.v[j*c.w+i] = c.v[j*c.w+i]*0.4 + (c.v[j*c.w+l]+c.v[j*c.w+r]+c.v[up+i]+c.v[down+i])*0.15
		}
	})
	return out
}

// usual is the clouds of one day, to be going on with.
var usual = sync.OnceValue(func() *weather {
	c := cloudy(worldMap("clouds.jpg"), nil)
	w := &weather{clouds: c}
	for n := 0; n < 4000; n++ { // storms: thick cloud in the tropics
		i, j := n*197%skyW, skyH/2+(n*61%61)-30
		if c.v[j*skyW+i] > 0.90 && len(w.storms) < 60 {
			w.storms = append(w.storms, placeOf(i, j))
		}
	}
	return w
})

func placeOf(i, j int) place {
	return place{lat: (0.5 - (float64(j)+0.5)/skyH) * 3.14159265, lon: ((float64(i)+0.5)/skyW - 0.5) * 2 * 3.14159265}
}

// rainy adds a map of rain: there's cloud over it, and storms where it's
// heaviest, which it has in red.
func (w *weather) rainy(rain image.Image) {
	for j := range skyH {
		for i := range skyW {
			r, g, _, a := pixel(rain, i, j)
			if a < 0.5 {
				continue
			}
			at := &w.clouds.v[j*skyW+i]
			*at = max(*at, 0.45+0.3*r)
			if r > 0.8 && g < 0.55 {
				*at = max(*at, 0.97)
				w.storms = append(w.storms, placeOf(i, j))
			}
		}
	}
}

var (
	latest  atomic.Pointer[weather]
	asked   atomic.Int64 // when it was last looked for, in unix seconds
	looking atomic.Bool
)

// weatherNow is the weather, as last heard. If that's a while ago it's
// looked for again, in the background.
func weatherNow() *weather {
	if now := time.Now().Unix(); Live && now-asked.Load() > 1800 && looking.CompareAndSwap(false, true) {
		asked.Store(now)
		go func() {
			defer looking.Store(false)
			if w := fetchWeather(); w != nil {
				latest.Store(w)
			}
		}()
	}
	if w := latest.Load(); w != nil {
		return w
	}
	return usual()
}

const gibs = "https://gibs.earthdata.nasa.gov/wms/epsg4326/best/wms.cgi?SERVICE=WMS&REQUEST=GetMap&VERSION=1.1.1" +
	"&SRS=EPSG:4326&BBOX=-180,-90,180,90&STYLES=&WIDTH=512&HEIGHT=256"

func fetchWeather() *weather {
	day := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	photo, err := picture("clouds", gibs+"&FORMAT=image/jpeg&LAYERS=VIIRS_NOAA20_CorrectedReflectance_TrueColor&TIME="+day, 6*time.Hour)
	if err != nil {
		return nil
	}
	w := &weather{clouds: cloudy(photo, usual().clouds)}
	if rain, err := picture("rain", gibs+"&FORMAT=image/png&LAYERS=IMERG_Precipitation_Rate_30min", time.Hour); err == nil {
		w.rainy(rain)
	}
	if len(w.storms) == 0 {
		w.storms = usual().storms
	}
	return w
}

var satellites = &http.Client{Timeout: 30 * time.Second}

// picture is a map from a URL, or the copy kept of it: if that's newer than
// fresh, or there's no getting another.
func picture(name, url string, fresh time.Duration) (image.Image, error) {
	file := ""
	if dir, err := os.UserCacheDir(); err == nil {
		file = filepath.Join(dir, "gh-review", name)
	}
	kept := func() (image.Image, error) {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		return world(b)
	}
	if s, err := os.Stat(file); err == nil && time.Since(s.ModTime()) < fresh {
		if img, err := kept(); err == nil {
			return img, nil
		}
	}
	b, err := download(url)
	if err != nil {
		return kept()
	}
	img, err := world(b)
	if err != nil {
		return kept()
	}
	if file != "" && os.MkdirAll(filepath.Dir(file), 0o755) == nil {
		_ = os.WriteFile(file, b, 0o644) // only to save asking again
	}
	return img, nil
}

func download(url string) ([]byte, error) {
	r, err := satellites.Get(url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Body.Close() }()
	if r.StatusCode != http.StatusOK {
		return nil, errors.New(r.Status)
	}
	return io.ReadAll(io.LimitReader(r.Body, 4<<20))
}

// world decodes a map, if it's the size that was asked for.
func world(b []byte) (image.Image, error) {
	if c, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || c.Width != skyW || c.Height != skyH {
		return nil, errors.New("not a map of the world")
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	return img, err
}

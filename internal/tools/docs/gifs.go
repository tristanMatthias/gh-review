package main

import (
	"bytes"
	"fmt"
	stdimage "image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/lucasb-eyer/go-colorful"

	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/update"
	"github.com/tristanmatthias/gh-review/internal/whatsnew"
	"github.com/tristanmatthias/gh-review/internal/whatsnew/record"
)

// gifWidth is how many columns a GIF's clip is recorded on.
const gifWidth = 76

// releaseGIFs makes a GIF of each new feature in a release, in dir, and puts
// them at the top of its notes. It's what the release workflow runs, with
// Chrome and ffmpeg installed. A GIF that can't be made is left out:
// the release goes ahead with the words.
//
// The tag "next" is the newest that any feature is in, if it isn't out yet.
// "all" is every release, each in a directory of its own, with the clips'
// part of its notes: for bringing the ones that are out up to date.
func releaseGIFs(tag, notesFile, dir string) error {
	switch tag {
	case "all":
		done := map[string]bool{}
		for _, f := range whatsnew.Features {
			if done[f.In] {
				continue
			}
			done[f.In] = true
			clips, err := clipNotes(f.In, filepath.Join(dir, f.In))
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dir, f.In, "CLIPS.md"), []byte(clips), 0o644); err != nil {
				return err
			}
		}
		return nil
	case "next":
		tag = whatsnew.Features[0].In
		if out, err := update.Latest(); err == nil && !update.Newer(tag, out.Tag) {
			fmt.Println("nothing new since", out.Tag)
			return nil
		}
	}
	if err := checkReleases(tag); err != nil {
		return err
	}
	if len(whatsnew.In(tag)) == 0 {
		return nil
	}
	clips, err := clipNotes(tag, dir)
	if err != nil {
		return err
	}
	notes, err := os.ReadFile(notesFile)
	if err != nil {
		return err
	}
	return os.WriteFile(notesFile, append([]byte(clips), notes...), 0o644)
}

// clipNotes makes a release's GIFs in dir: the part of its notes that shows
// them.
func clipNotes(tag, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	bg, _ := colorful.Hex(bgColor)
	fg, _ := colorful.Hex(fgColor)
	var ansi [16]colorful.Color
	for i, c := range ansiColors {
		ansi[i], _ = colorful.Hex(c)
	}
	ui.SetTerminalColors(bg, fg, ansi)

	var b strings.Builder
	b.WriteString(whatsnew.ClipsStart + "\n")
	for _, f := range whatsnew.In(tag) {
		fmt.Fprintf(&b, "### %s %s\n\n%s\n\n", f.Icon, f.Title, f.Words())
		name := "new-" + f.ID + ".gif"
		if err := gif(f, filepath.Join(dir, name)); err != nil {
			fmt.Fprintf(os.Stderr, "docs: no GIF of %s: %v\n", f.ID, err)
			continue
		}
		fmt.Fprintf(&b, "![%s](https://github.com/%s/releases/download/%s/%s)\n\n", f.Title, update.Repo, tag, name)
	}
	b.WriteString(whatsnew.ClipsEnd + "\n\n")
	return b.String(), nil
}

// checkReleases is whether every feature says it's in this release or one
// before it: one that says a later release would never be shown.
func checkReleases(tag string) error {
	for _, f := range whatsnew.Features {
		if update.Newer(f.In, tag) {
			return fmt.Errorf("%s is being released, but the feature %q says it's in %s: change In in internal/whatsnew/features.go", tag, f.ID, f.In)
		}
	}
	return nil
}

// gif records a feature's clip and writes it as a GIF.
func gif(f whatsnew.Feature, dst string) error {
	clip, err := record.Self(f.ID, gifWidth)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "gh-review-gif-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	w, h := clip.Size()
	var svgs []string
	var list strings.Builder // of frames and how long each is up, for ffmpeg
	for i, fr := range clip.Frames {
		svgs = append(svgs, svgFrame(gifFrame(fr, w, h)))
		fmt.Fprintf(&list, "file %04d.png\nduration %.3f\n", i, fr.For.Seconds())
	}
	fmt.Fprintf(&list, "file %04d.png\n", len(svgs)-1) // or the last one's duration is ignored
	if err := draw(svgs, dir); err != nil {
		return err
	}
	frames := filepath.Join(dir, "frames.txt")
	if err := os.WriteFile(frames, []byte(list.String()), 0o644); err != nil {
		return err
	}
	return run("ffmpeg", "-v", "error", "-y", "-f", "concat", "-i", frames, "-vf",
		"split[a][b];[a]palettegen=stats_mode=full[p];[b][p]paletteuse=dither=none:diff_mode=rectangle", "-fps_mode", "vfr", "-loop", "0", dst)
}

// draw has Chrome, which can draw emoji, turn SVGs of one size into 0000.png
// and on in dir. They're stacked on pages as tall as it can take: starting it
// for each would be slow.
func draw(svgs []string, dir string) error {
	const (
		zoom    = 1.5
		tallest = 5300 // before zooming: well within what every Chrome draws
	)
	var w, h int
	if _, err := fmt.Sscanf(svgs[0][strings.Index(svgs[0], "width="):], `width="%d" height="%d"`, &w, &h); err != nil {
		return fmt.Errorf("the size of a frame: %w", err)
	}
	w, h = w+w%2, h+h%2 // so it's whole pixels zoomed
	each := max(1, tallest/h)
	for from := 0; from < len(svgs); from += each {
		part := svgs[from:min(len(svgs), from+each)]
		var b strings.Builder
		fmt.Fprintf(&b, `<!doctype html><meta charset="utf-8"><style>body{margin:0;background:%s}svg{position:absolute;left:0}</style>`, bgColor)
		for i, svg := range part {
			// cells meet between pixels: without crisp edges there's a line where they do
			svg = strings.ReplaceAll(svg, "<rect ", `<rect shape-rendering="crispEdges" `)
			b.WriteString(strings.Replace(svg, "<svg ", fmt.Sprintf(`<svg style="top:%dpx" `, i*h), 1))
		}
		page, shot := filepath.Join(dir, "page.html"), filepath.Join(dir, "page.png")
		if err := os.WriteFile(page, []byte(b.String()), 0o644); err != nil {
			return err
		}
		if err := run("google-chrome", "--headless=new", "--no-sandbox", "--hide-scrollbars", fmt.Sprintf("--force-device-scale-factor=%g", zoom),
			fmt.Sprintf("--window-size=%d,%d", w, h*len(part)), "--screenshot="+shot, "file://"+page); err != nil {
			return err
		}
		if err := cut(shot, dir, from, len(part), int(float64(w)*zoom), int(float64(h)*zoom)); err != nil {
			return err
		}
	}
	return nil
}

// cut cuts n frames, w×h, out of a picture of them stacked.
func cut(src, dir string, from, n, w, h int) error {
	r, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	img, err := png.Decode(r)
	if err != nil {
		return err
	}
	all, ok := img.(interface {
		SubImage(r stdimage.Rectangle) stdimage.Image
	})
	if b := img.Bounds(); !ok || b.Dx() < w || b.Dy() < h*n {
		return fmt.Errorf("a picture of %v, not %d frames of %d×%d", b, n, w, h)
	}
	for i := range n {
		var b bytes.Buffer
		if err := png.Encode(&b, all.SubImage(stdimage.Rect(0, i*h, w, (i+1)*h))); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%04d.png", from+i)), b.Bytes(), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// gifFrame is a frame with its key and what it did under it, w×h and the
// same size for the whole clip.
func gifFrame(f ui.ClipFrame, w, h int) string {
	lines := append([]string{}, f.Lines...)
	for len(lines) < h {
		lines = append(lines, "")
	}
	for i, l := range lines {
		lines[i] = ui.L(ui.Raw(l)).Render(w, nil)
	}
	return strings.Join(append(lines, strings.Repeat(" ", w), f.Caption(w)), "\n")
}

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.WaitDelay = time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

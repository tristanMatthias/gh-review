package main

import (
	"fmt"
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
// rsvg-convert and ffmpeg installed. A GIF that can't be made is left out:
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
		fmt.Fprintf(&b, "### %s %s\n\n%s\n\n", f.Icon, f.Title, f.Text)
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
	var list strings.Builder // of frames and how long each is up, for ffmpeg
	png := ""
	for i, fr := range clip.Frames {
		svg := filepath.Join(dir, fmt.Sprintf("%04d.svg", i))
		png = fmt.Sprintf("%04d.png", i)
		// cells meet between pixels: without this there's a line where they do
		drawn := strings.ReplaceAll(svgFrame(gifFrame(fr, w, h)), "<rect ", `<rect shape-rendering="crispEdges" `)
		if err := os.WriteFile(svg, []byte(drawn), 0o644); err != nil {
			return err
		}
		if err := run("rsvg-convert", "--zoom", "1.5", "-o", filepath.Join(dir, png), svg); err != nil {
			return err
		}
		fmt.Fprintf(&list, "file %s\nduration %.3f\n", png, fr.For.Seconds())
	}
	fmt.Fprintf(&list, "file %s\n", png) // or the last one's duration is ignored
	frames := filepath.Join(dir, "frames.txt")
	if err := os.WriteFile(frames, []byte(list.String()), 0o644); err != nil {
		return err
	}
	return run("ffmpeg", "-v", "error", "-y", "-f", "concat", "-i", frames, "-vf",
		"split[a][b];[a]palettegen=stats_mode=full[p];[b][p]paletteuse=dither=none:diff_mode=rectangle", "-fps_mode", "vfr", "-loop", "0", dst)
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

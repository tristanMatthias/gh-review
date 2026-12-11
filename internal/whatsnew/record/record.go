// Package record makes the clips of what's new: it runs the whole app
// against the simulated GitHub, does a feature's steps, and cuts the part of
// the screen that matters out of every frame.
package record

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"

	"github.com/tristanmatthias/gh-review/internal/e2e"
	"github.com/tristanmatthias/gh-review/internal/ui"
	"github.com/tristanmatthias/gh-review/internal/ui/uitest"
	"github.com/tristanmatthias/gh-review/internal/whatsnew"
)

// Command is the hidden `gh review` command that records a clip and prints
// it. Each is recorded in a process of its own: running the app a second time
// in this one would share its clock, its colours and your settings.
const Command = "__clip"

const tooLong = 4 * time.Second // for a recording

// Self records a clip with another gh-review, in this terminal's colours.
func Self(id string, w int) (ui.Clip, error) {
	var c ui.Clip
	exe, err := os.Executable()
	if err != nil {
		return c, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), tooLong)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, Command, id, strconv.Itoa(w), colours())
	out, err := cmd.Output()
	if err != nil {
		return c, err
	}
	return c, json.NewDecoder(bytes.NewReader(out)).Decode(&c)
}

// Main is Command.
func Main(args []string) {
	if err := main(args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func main(args []string) (err error) {
	if len(args) != 3 {
		return fmt.Errorf("usage: %s feature width colours", Command)
	}
	i := slices.IndexFunc(whatsnew.Features, func(f whatsnew.Feature) bool { return f.ID == args[0] })
	w, werr := strconv.Atoi(args[1])
	if i < 0 || werr != nil {
		return fmt.Errorf("no feature %q at width %q", args[0], args[1])
	}
	if err := setColours(args[2]); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "gh-review-clip-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.RemoveAll(dir)
		if r := recover(); r != nil {
			err = fmt.Errorf("recording: %v", r)
		}
	}()
	return json.NewEncoder(os.Stdout).Encode(Clip(tb{}, whatsnew.Features[i].Clip, dir, w))
}

// colours are the terminal's, for the other process.
func colours() string {
	bg, fg, ansi := ui.TerminalColors()
	var out []string
	for _, c := range append([]colorful.Color{bg, fg}, ansi[:]...) {
		out = append(out, c.Clamped().Hex())
	}
	return strings.Join(out, ",")
}

func setColours(s string) error {
	var cs [18]colorful.Color
	parts := strings.Split(s, ",")
	if len(parts) != len(cs) {
		return fmt.Errorf("want %d colours, not %d", len(cs), len(parts))
	}
	for i, p := range parts {
		c, err := colorful.Hex(p)
		if err != nil {
			return err
		}
		cs[i] = c
	}
	ui.SetTerminalColors(cs[0], cs[1], [16]colorful.Color(cs[2:]))
	return nil
}

// failed is what's wrong with a recording, on its way out.
type failed struct{ error }

type tb struct{}

func (tb) Helper()                     {}
func (tb) Fatal(a ...any)              { panic(failed{fmt.Errorf("%s", fmt.Sprint(a...))}) }
func (tb) Fatalf(f string, a ...any)   { panic(failed{fmt.Errorf(f, a...)}) }
func (t tb) Errorf(f string, a ...any) { t.Fatalf(f, a...) }

const (
	tick   = 60 * time.Millisecond   // between frames
	moment = 1300 * time.Millisecond // to look at a step
	height = 40
)

// Clip records c on a terminal w wide. dir is for its settings.
func Clip(t uitest.TB, c whatsnew.Clip, dir string, w int) ui.Clip {
	t.Helper()
	s := e2e.Start(t, dir)
	h := c.Height
	if h == 0 {
		h = height
	}
	s.App.SetSize(cmp.Or(c.Width, w), h)
	if c.On != "" {
		s.Press(ui.K.App.GoTo.Press()...)
		s.Type(c.On)
		s.Press(ui.K.Nav.Enter.Press()...)
	}

	r := recorder{s: s, clip: c, w: w}
	for _, st := range c.Before {
		r.step(st, false)
	}
	for _, st := range c.Steps {
		r.step(st, true)
	}
	if len(r.out.Frames) == 0 {
		t.Fatalf("there's no %q to record", c.Show)
	}
	return r.out
}

type recorder struct {
	s    *e2e.Session
	clip whatsnew.Clip
	out  ui.Clip
	w    int // the room there is
}

func (r *recorder) step(st whatsnew.Step, film bool) {
	hold := st.Hold
	if hold == 0 {
		hold = moment
	}
	roll := func(d time.Duration) {
		if film {
			r.roll(d, st)
		}
	}
	if st.World != nil {
		st.World(r.s.World)
		r.s.Press(ui.K.List.Refresh.Press()...)
	}
	var keys []string
	if len(st.Key) > 0 {
		keys = st.Key.Press()
	}
	for i, k := range keys {
		cmd := r.s.App.Update(uitest.Key(k))
		if i == len(keys)-1 {
			roll(st.Busy) // before what it does is done
		}
		r.s.Run(cmd)
	}
	if st.Paste != "" {
		r.s.Send(tea.PasteMsg{Content: st.Paste})
	}
	if st.Type != "" {
		for _, c := range st.Type {
			r.s.Send(tea.KeyPressMsg{Code: c, Text: string(c)})
			roll(tick)
		}
	}
	roll(hold)
}

// roll films for d.
func (r *recorder) roll(d time.Duration, st whatsnew.Step) {
	key := ""
	if len(st.Key) > 0 {
		key = st.Key.Label()
	}
	tick := tick
	if r.clip.Every > 0 {
		tick = r.clip.Every
	}
	for ; d > 0; d -= tick {
		lines := r.cut()
		r.s.World.Now = r.s.World.Now.Add(tick)
		ui.Advance()
		if lines == nil {
			continue
		}
		fs := r.out.Frames
		if n := len(fs); n > 0 && fs[n-1].Key == key && fs[n-1].Say == st.Say && slices.Equal(fs[n-1].Lines, lines) {
			fs[n-1].For += tick
			continue
		}
		r.out.Frames = append(fs, ui.ClipFrame{Lines: lines, Key: key, Say: st.Say, For: tick})
	}
}

// cut is the part of the screen the clip is of, nil if it isn't there.
func (r *recorder) cut() []string {
	content := r.s.App.Model.View().Content
	if r.clip.Show != whatsnew.Screen {
		l := r.s.App.Layer(r.clip.Show)
		if l == nil {
			return nil
		}
		content = l.GetContent()
	}
	lines, t := strings.Split(content, "\n"), r.clip.Trim
	if t.Top+t.Bottom >= len(lines) {
		return nil
	}
	lines = lines[t.Top : len(lines)-t.Bottom]
	out := make([]string, len(lines))
	for i, s := range lines {
		out[i] = ansi.Cut(s, t.Left, min(ansi.StringWidth(s)-t.Right, t.Left+r.w))
	}
	return out
}

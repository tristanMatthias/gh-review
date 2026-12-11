package ui

import (
	"cmp"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
)

// ComposeAction is one way to submit the composer (e.g. "post now" vs
// "add to review"). Actions are declared by the caller; the composer derives
// its key handling and footer from them.
type ComposeAction struct {
	Key        Key // from K
	Label      string
	AllowEmpty bool
	Do         func(body string) tea.Cmd

	// Run, instead of Do, works in the background with the composer still
	// open: an animation while Busy says what's happening, then Done and
	// what to do next, or the whole error with the text kept to try again.
	Run  func(body string) (done string, then tea.Cmd, err error)
	Busy string
}

// closeMsg closes a composer that's finished, once you've seen it has.
type closeMsg struct{ run int }

const finishedFor = 1800 * time.Millisecond

type ComposeRequest struct {
	Title       string
	Context     []string // pre-rendered lines shown above the editor (quoted code, parent comment…)
	Initial     string
	Label       string // the text box's label; "comment" if empty
	Placeholder string // shown while it's empty; a markdown hint if empty
	Actions     []ComposeAction
}

type ComposeMsg ComposeRequest

func Compose(r ComposeRequest) tea.Cmd { return Emit(ComposeMsg(r)) }

type Composer struct {
	req  ComposeRequest
	ta   textarea.Model
	tabs tabs // of the text it started with
	Open bool
	send Sending // what an action that Runs is doing
	h    int
}

func (c *Composer) Start(r ComposeRequest, w, h int) tea.Cmd {
	ta := TextArea()
	ta.ShowLineNumbers = false
	ta.Placeholder = cmp.Or(r.Placeholder, "Leave a comment — markdown supported")
	ta.Prompt = ""
	ta.MaxHeight = 0 // no limit on how many lines you can write
	r.Initial = plainLines(r.Initial)
	c.tabs = tabsOf(r.Initial)
	ta.SetValue(r.Initial)
	c.req, c.ta, c.Open = r, ta, true
	c.send.Forget()
	c.resize(w, h)
	return c.ta.Focus()
}

func (c *Composer) resize(w, h int) {
	c.h = h
	c.ta.SetWidth(c.width(w) - 4 - 4) // the composer's padding, then the text box's
	most := min(12, h/3)
	if strings.Count(c.req.Initial, "\n") >= most { // editing something long: more of it at once
		most = h / 2
	}
	c.ta.SetHeight(max(4, most))
}

func (c *Composer) width(w int) int { return composerW(w) }

func composerW(w int) int { return max(40, min(100, w-8)) }

// ComposerInner is the text width inside the composer for a screen of width w.
func ComposerInner(w int) int { return composerW(w) - 4 }

// Waiting is whether an action is still running, seen or not: its answer
// comes to Update.
func (c *Composer) Waiting() bool { return c.send.Busy() }

// Failed is whether an action didn't work, and Error is why.
func (c *Composer) Failed() bool  { return c.Open && c.send.Failed() }
func (c *Composer) Error() string { return c.send.Error() }

func (c *Composer) ran(msg tea.Msg) (tea.Cmd, bool) {
	run := c.send.Run()
	cmd, mine := c.send.Took(msg)
	switch {
	case !mine:
	case c.send.Failed():
		c.Open = true // back, if it was closed
	case c.send.Sent():
		cmd = tea.Batch(cmd, tea.Tick(finishedFor, func(time.Time) tea.Msg { return closeMsg{run} }))
	}
	return cmd, mine
}

// key is a key while the text isn't being written.
func (c *Composer) key(k tea.KeyPressMsg) tea.Cmd {
	switch {
	case c.send.Sent():
		c.Open = false
		c.send.Reset()
	case K.Nav.Cancel.Matches(k):
		c.Open = false // what's running carries on
	case c.send.Busy():
	case K.Nav.Open.Matches(k):
		c.send.Reset()
		return c.ta.Focus()
	default:
		return c.send.Key(k)
	}
	return nil
}

func (c *Composer) Update(msg tea.Msg) tea.Cmd {
	if cmd, mine := c.ran(msg); mine {
		return cmd
	}
	switch msg := msg.(type) {
	case closeMsg:
		if msg.run == c.send.Run() && c.send.Sent() {
			c.Open = false
			c.send.Reset()
		}
		return nil
	case tea.KeyPressMsg:
		if !c.send.Idle() {
			return c.key(msg)
		}
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case K.Nav.Cancel.Matches(k):
			c.Open = false
			return nil
		default:
			for _, a := range c.req.Actions {
				if a.Key.Matches(k) {
					body := strings.TrimSpace(c.tabs.restore(c.ta.Value()))
					if body == "" && !a.AllowEmpty {
						return Toast(cmp.Or(c.req.Label, "comment") + " is empty")
					}
					if a.Run != nil {
						return c.send.Start(a.Busy, func() (string, tea.Cmd, error) { return a.Run(body) })
					}
					c.Open = false
					return a.Do(body)
				}
			}
		}
	}
	if ws, ok := msg.(tea.WindowSizeMsg); ok {
		c.resize(ws.Width, ws.Height)
	}
	var cmd tea.Cmd
	c.ta, cmd = c.ta.Update(msg)
	return cmd
}

func (c *Composer) View(w int) string {
	inner := c.width(w) - 4
	var parts []string
	parts = append(parts, L(S("✎ ", FgS(Yellow)), S(c.req.Title, Title)).Render(inner, nil), "")
	parts = append(parts, c.req.Context...)
	if len(c.req.Context) > 0 {
		parts = append(parts, "")
	}
	if !c.send.Idle() {
		return Panel{Edge: c.send.Edge(), PadX: 1}.Render(append(parts, c.progress(inner)...), inner+4)
	}
	parts = append(parts, TextBox(c.ta.View(), inner, c.ta.Focused(), cmp.Or(c.req.Label, "comment")), "")
	var help []HelpItem
	for _, a := range c.req.Actions {
		help = append(help, HelpItem{Key: a.Key.Label(), Desc: a.Label})
	}
	help = append(help, HelpItem{Key: K.Nav.Cancel.Label(), Desc: "cancel"})
	parts = append(parts, HelpLine(help, inner).Render(inner, nil))
	return Panel{Edge: Blue, PadX: 1}.Render(parts, inner+4)
}

// progress is what takes the text box's place once an action is running.
func (c *Composer) progress(w int) []string {
	keys := []HelpItem{{Key: K.Nav.Cancel.Label(), Desc: "close"}}
	switch {
	case c.send.Busy():
		keys[0].Desc = "close, and let it carry on"
	case c.send.Failed():
		keys = append([]HelpItem{{Key: K.Nav.Open.Label(), Desc: "back to it"}, {Key: K.App.CopyLink.Label(), Desc: "copy the error"}, {Key: K.App.Feedback.Label(), Desc: "report it"}}, keys...)
	}
	leaving := float64(c.send.Since()) / float64(finishedFor)
	return c.send.Lines(w, c.h-len(c.req.Context)-12, leaving, keys)
}

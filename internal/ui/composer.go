package ui

import (
	"cmp"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// ComposeAction is one way to submit the composer (e.g. "post now" vs
// "add to review"). Actions are declared by the caller; the composer derives
// its key handling and footer from them.
type ComposeAction struct {
	Key, Label string
	AllowEmpty bool
	Do         func(body string) tea.Cmd
}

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
	Open bool
}

func (c *Composer) Start(r ComposeRequest, w, h int) tea.Cmd {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.Placeholder = cmp.Or(r.Placeholder, "Leave a comment — markdown supported")
	ta.Prompt = ""
	st := textarea.DefaultDarkStyles()
	st.Focused.CursorLine = lipgloss.NewStyle()
	st.Focused.Placeholder = Dim
	st.Focused.Text = Plain
	ta.SetStyles(st)
	ta.SetValue(r.Initial)
	c.req, c.ta, c.Open = r, ta, true
	c.resize(w, h)
	return c.ta.Focus()
}

func (c *Composer) resize(w, h int) {
	c.ta.SetWidth(c.width(w) - 4 - 4) // the composer's padding, then the text box's
	c.ta.SetHeight(max(4, min(12, h/3)))
}

func (c *Composer) width(w int) int { return composerW(w) }

func composerW(w int) int { return max(40, min(100, w-8)) }

// ComposerInner is the text width inside the composer for a screen of width w.
func ComposerInner(w int) int { return composerW(w) - 4 }

func (c *Composer) Update(msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch key := k.String(); key {
		case "esc":
			c.Open = false
			return nil
		default:
			for _, a := range c.req.Actions {
				if a.Key == key {
					body := strings.TrimSpace(c.ta.Value())
					if body == "" && !a.AllowEmpty {
						return Toast("comment is empty")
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
	parts = append(parts, TextBox(c.ta.View(), inner, c.ta.Focused(), cmp.Or(c.req.Label, "comment")), "")
	var help []HelpItem
	for _, a := range c.req.Actions {
		help = append(help, HelpItem{Key: PrettyKey(a.Key), Desc: a.Label})
	}
	help = append(help, HelpItem{Key: "esc", Desc: "cancel"})
	parts = append(parts, HelpLine(help, inner).Render(inner, nil))
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(Blue).
		Padding(0, 1).Width(inner + 4).
		Render(strings.Join(parts, "\n"))
}

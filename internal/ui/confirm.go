package ui

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// ConfirmMsg asks the app to put a yes/no question in front of everything:
// y or enter runs Do, n or esc cancels.
type ConfirmMsg struct {
	Title, Body string
	Do          tea.Cmd
}

func Confirm(title, body string, do tea.Cmd) tea.Cmd { return Emit(ConfirmMsg{title, body, do}) }

// ConfirmView draws the question.
func ConfirmView(c ConfirmMsg, w int) string {
	inner := min(w-8, 64)
	key := func(k string) Seg { return S(k, FgS(Blue).Bold(true)) }
	var body []string
	for _, l := range Clamp(c.Body, inner, 6) {
		body = append(body, L(S(l, Soft)).Render(inner, nil))
	}
	out := L(S(c.Title, Title)).Render(inner, nil) + "\n\n"
	for _, l := range body {
		out += l + "\n"
	}
	out += "\n" + L(key("y"), S(" yes  ", Dim), key("n"), S(" no", Dim)).Render(inner, nil)
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(Yellow).Padding(1, 2).Render(out)
}

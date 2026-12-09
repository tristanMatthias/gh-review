// Package ui is the design system: palette, status badges, styled text
// segments, declarative keymaps, mouse zones and shared widgets.
package ui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Palette — Tokyo Night.
var (
	Bg        = lipgloss.Color("#1a1b26")
	BgDark    = lipgloss.Color("#16161e")
	BgRaised  = lipgloss.Color("#1f2335")
	BgSelect  = lipgloss.Color("#283457")
	BgCursor  = lipgloss.Color("#2f3b63")
	Fg        = lipgloss.Color("#c0caf5")
	FgDim     = lipgloss.Color("#a9b1d6")
	Muted     = lipgloss.Color("#565f89")
	Border    = lipgloss.Color("#3b4261")
	Blue      = lipgloss.Color("#7aa2f7")
	Cyan      = lipgloss.Color("#7dcfff")
	Magenta   = lipgloss.Color("#bb9af7")
	Orange    = lipgloss.Color("#ff9e64")
	Yellow    = lipgloss.Color("#e0af68")
	Green     = lipgloss.Color("#9ece6a")
	Teal      = lipgloss.Color("#1abc9c")
	Red       = lipgloss.Color("#f7768e")
	AddBg     = lipgloss.Color("#1c3328")
	AddGutter = lipgloss.Color("#26503a")
	DelBg     = lipgloss.Color("#3a1d25")
	DelGutter = lipgloss.Color("#5e2a36")
	HunkBg    = lipgloss.Color("#1e2a4a")
)

// SyntaxTheme is the chroma style used for code.
const SyntaxTheme = "tokyonight-night"

func FgS(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

var (
	Plain  = FgS(Fg)
	Dim    = FgS(Muted)
	Soft   = FgS(FgDim)
	Bold   = Plain.Bold(true)
	Accent = FgS(Blue).Bold(true)
	Title  = FgS(Fg).Bold(true)
)

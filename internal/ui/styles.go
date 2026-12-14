package ui

import "github.com/charmbracelet/lipgloss"

// Claude Code inspired palette: warm charcoal background, coral accent, cream text.
var (
	cBg       = lipgloss.Color("#1F1E1B")
	cPanel    = lipgloss.Color("#292824")
	cSelected = lipgloss.Color("#33312C")
	cAccent   = lipgloss.Color("#D97757")
	cText     = lipgloss.Color("#E9E5DC")
	cDim      = lipgloss.Color("#9A958A")
	cFaint    = lipgloss.Color("#66625A")
	cGreen    = lipgloss.Color("#8FBF7F")
	cYellow   = lipgloss.Color("#E0B36A")
	cRed      = lipgloss.Color("#E5736B")
	cBorder   = lipgloss.Color("#3E3C36")
)

var (
	styleBase     = lipgloss.NewStyle().Foreground(cText).Background(cBg)
	styleText     = lipgloss.NewStyle().Foreground(cText).Background(cBg)
	styleBold     = lipgloss.NewStyle().Foreground(cText).Background(cBg).Bold(true)
	styleDim      = lipgloss.NewStyle().Foreground(cDim).Background(cBg)
	styleFaint    = lipgloss.NewStyle().Foreground(cFaint).Background(cBg)
	styleAccent   = lipgloss.NewStyle().Foreground(cAccent).Background(cBg)
	styleAccentB  = lipgloss.NewStyle().Foreground(cAccent).Background(cBg).Bold(true)
	styleGreen    = lipgloss.NewStyle().Foreground(cGreen).Background(cBg)
	styleGreenB   = lipgloss.NewStyle().Foreground(cGreen).Background(cBg).Bold(true)
	styleYellow   = lipgloss.NewStyle().Foreground(cYellow).Background(cBg)
	styleRed      = lipgloss.NewStyle().Foreground(cRed).Background(cBg)
	styleRedB     = lipgloss.NewStyle().Foreground(cRed).Background(cBg).Bold(true)
	styleRule     = lipgloss.NewStyle().Foreground(cBorder).Background(cBg)
	styleBrand    = lipgloss.NewStyle().Foreground(cAccent).Background(cBg).Bold(true)
	styleTabOn    = lipgloss.NewStyle().Foreground(cBg).Background(cAccent).Bold(true).Padding(0, 1)
	styleTabOff   = lipgloss.NewStyle().Foreground(cDim).Background(cBg).Padding(0, 1)
	styleCode     = lipgloss.NewStyle().Foreground(cBg).Background(cAccent).Bold(true).Padding(0, 2)
	styleLabel    = lipgloss.NewStyle().Foreground(cDim).Background(cBg).Width(14)
	styleValue    = lipgloss.NewStyle().Foreground(cText).Background(cBg)
	stylePanelKey = lipgloss.NewStyle().Foreground(cYellow).Background(cBg)
	styleSelRow   = lipgloss.NewStyle().Background(cSelected).Foreground(cText)
	styleSelDim   = lipgloss.NewStyle().Background(cSelected).Foreground(cDim)
)

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

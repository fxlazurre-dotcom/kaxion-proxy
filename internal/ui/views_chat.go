package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Chat tab: the transcript of typed messages and kaxiom replies.

func wrapPrefixed(prefix string, pStyle, tStyle lipgloss.Style, text string, width int) []string {
	pw := lipgloss.Width(prefix)
	bodyW := max(8, width-pw)
	rendered := tStyle.Width(bodyW).Render(text)
	parts := strings.Split(rendered, "\n")
	out := make([]string, 0, len(parts))
	pad := strings.Repeat(" ", pw)
	for i, p := range parts {
		if i == 0 {
			out = append(out, pStyle.Render(prefix)+p)
		} else {
			out = append(out, pad+p)
		}
	}
	return out
}

func renderChatLine(ln line, width int) []string {
	switch ln.role {
	case "user":
		return wrapPrefixed("❯ ", styleAccentB, styleText, ln.text, width)
	case "kx":
		return wrapPrefixed("✻ ", styleAccentB, styleText, ln.text, width)
	case "error":
		return wrapPrefixed("✗ ", styleRedB, styleRed, ln.text, width)
	case "warn":
		return wrapPrefixed("! ", styleYellow, styleYellow, ln.text, width)
	default:
		return wrapPrefixed("· ", styleFaint, styleDim, ln.text, width)
	}
}

func (m *Model) renderChat(w, h int) string {
	innerW := max(20, w-4)
	avail := max(1, h-2)
	var lines []string
	for _, ln := range m.chat {
		lines = append(lines, renderChatLine(ln, innerW)...)
	}
	if len(lines) > avail {
		hidden := len(lines) - avail + 1
		lines = append([]string{styleFaint.Render(fmt.Sprintf("  … %d earlier lines", hidden))}, lines[len(lines)-avail+1:]...)
	}
	return panel(strings.Join(lines, "\n"), w, h)
}

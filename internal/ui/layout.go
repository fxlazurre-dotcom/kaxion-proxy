package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// This file holds the screen layout: View, header, prompt box, hints, status
// chips and the log viewport plumbing.

func (m *Model) busyLabel() string {
	switch {
	case m.loggingIn:
		return "Signing in to Microsoft…"
	case m.profileBusy:
		return "Refreshing Xbox profile…"
	case m.proxyBusy:
		return "Starting NetherNet relay…"
	}
	return ""
}

func (m *Model) bodyHeight() int {
	h := m.height - 2 - 4 - 1 // header(2) + prompt box(3)+gap(1) + hints(1)
	return max(h, 5)
}

func (m *Model) layout() {
	m.refreshLogView()
}

func (m *Model) refreshLogView() {
	if m.width == 0 {
		return
	}
	m.logDirty = false
	atBottom := m.logVP.AtBottom()
	m.logVP.Width = max(20, m.width-6)
	m.logVP.Height = max(3, m.bodyHeight()-2)

	lines := make([]string, 0, len(m.logs))
	for _, l := range m.logs {
		prefix := styleFaint.Render(l.at.Format("15:04:05")) + " "
		var body lipgloss.Style
		switch l.level {
		case "error":
			body = styleRed
		case "warn":
			body = styleYellow
		case "debug":
			body = styleFaint
		default:
			body = styleText
		}
		lines = append(lines, wrapPrefixed(prefix, styleBase, body, l.text, m.logVP.Width)...)
	}
	if len(lines) == 0 {
		lines = []string{styleFaint.Render("No log entries yet. Relay and module output will appear here.")}
	}
	m.logVP.SetContent(strings.Join(lines, "\n"))
	if atBottom {
		m.logVP.GotoBottom()
	}
}

// View implements tea.Model.
func (m *Model) View() string {
	if !m.ready {
		return ""
	}
	w, h := m.width, m.height
	if w < 40 || h < 14 {
		return styleBase.Render(fmt.Sprintf("kaxiom needs at least 40x14 terminal cells (now %dx%d).", w, h))
	}

	header := m.renderHeader(w)
	prompt := "\n" + m.renderPrompt(w)
	hints := m.renderHints(w)

	bodyH := m.bodyHeight()
	var body string
	switch m.tab {
	case tabChat:
		body = m.renderChat(w, bodyH)
	case tabAccount:
		body = m.renderAccount(w, bodyH)
	case tabProxy:
		body = m.renderProxy(w, bodyH)
	case tabModules:
		body = m.renderModules(w, bodyH)
	case tabDevice:
		body = m.renderDevice(w, bodyH)
	case tabLogs:
		body = m.renderLogs(w, bodyH)
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, body, prompt, hints)
}

func (m *Model) statusChips() string {
	var b strings.Builder
	if m.signedIn {
		name := "signed in"
		if m.profile.Gamertag != "" {
			name = m.profile.Gamertag
		}
		b.WriteString(styleGreenB.Render("● " + name))
	} else {
		b.WriteString(styleFaint.Render("○ not signed in"))
	}
	b.WriteString(styleFaint.Render("  "))
	if m.proxyState.Running {
		b.WriteString(styleAccentB.Render("● relay " + m.cfg.ListenAddr))
	} else {
		b.WriteString(styleFaint.Render("○ relay off"))
	}
	if m.debugOn.Load() {
		b.WriteString(styleFaint.Render("  "))
		b.WriteString(styleYellow.Render("● DEBUG"))
	}
	return b.String()
}

func (m *Model) renderHeader(w int) string {
	left := styleBrand.Render("✻ kaxiom") + styleFaint.Render("  v"+Version) + styleBase.Render("   ")
	for i := 0; i < tabCount; i++ {
		if i == m.tab {
			left += styleTabOn.Render(tabNames[i])
		} else {
			left += styleTabOff.Render(tabNames[i])
		}
	}
	right := m.statusChips()
	gap := w - lipgloss.Width(left) - lipgloss.Width(right) - 2
	var row string
	if gap >= 2 {
		row = left + strings.Repeat(" ", gap) + right + "  "
	} else {
		row = left
	}
	row = styleBase.Width(w).MaxWidth(w).Render(row)
	rule := styleRule.Render(strings.Repeat("─", w))
	return row + "\n" + rule
}

func panel(content string, w, h int) string {
	return styleBase.Width(w).Height(h).Padding(1, 2).Render(content)
}

func (m *Model) hintText() string {
	switch m.tab {
	case tabChat:
		return "type a message or /command · tab switch view · ctrl+c quit"
	case tabAccount:
		if m.loggingIn {
			return "o open link · c copy code · esc cancel"
		}
		return "enter sign in / refresh · /logout · tab switch view"
	case tabProxy:
		return "enter start / stop · /listen <addr> · /remote <target> · /debug · /mtu <n> · /attempts <n>"
	case tabModules:
		return "↑/↓ select · enter toggle · tab switch view"
	case tabDevice:
		return "↑/↓ select · enter toggle / cycle / edit · tab switch view"
	case tabLogs:
		return "↑/↓ scroll · pgup/pgdn · tab switch view"
	}
	return "tab switch view · ctrl+c quit"
}

func (m *Model) renderPrompt(w int) string {
	outer := max(30, w-4)
	if outer > w {
		outer = w
	}
	label := "❯ "
	placeholder := "Ask kaxiom or type /help"
	switch m.editMode {
	case "listen":
		label = "listen ❯ "
		placeholder = "e.g. :19132"
	case "remote":
		label = "remote ❯ "
		placeholder = "e.g. lifeboat, host:19132 (RakNet) or http://host:19132 (NetherNet)"
	default:
		if strings.HasPrefix(m.editMode, "device:") {
			label = "value ❯ "
			placeholder = "new value for " + strings.TrimPrefix(m.editMode, "device:") + " (Esc cancels)"
		}
	}
	m.input.Placeholder = placeholder
	labelW := lipgloss.Width(label)
	m.input.Width = max(10, outer-4-labelW)

	inner := styleAccentB.Render(label) + m.input.View()
	// MarginLeft indents every line of the box (including the borders), unlike
	// prepending spaces to the rendered string which would only indent line one.
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(cAccent).
		BorderBackground(cBg).
		Background(cBg).
		Width(max(10, outer-2)).
		Padding(0, 1).
		MarginLeft(2).
		Render(inner)
}

func (m *Model) renderHints(w int) string {
	var left string
	if label := m.busyLabel(); label != "" {
		left = "  " + m.spinner.View() + " " + styleAccent.Render(label)
		if m.loggingIn {
			left += styleFaint.Render("  esc cancel")
		}
	} else {
		left = styleFaint.Render("  " + m.hintText())
	}
	right := styleFaint.Render("? /help  ")
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap >= 1 && labelEmpty(m) {
		// Right side only when there is room and nothing busy.
		return styleBase.Width(w).Render(left + strings.Repeat(" ", gap) + right)
	}
	return styleBase.Width(w).MaxWidth(w).Render(left)
}

func labelEmpty(m *Model) bool { return m.busyLabel() == "" }

func splitLines(s string) []string { return strings.Split(s, "\n") }

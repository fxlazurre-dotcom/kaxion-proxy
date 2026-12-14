package ui

// Logs tab: scrollable view of the relay, module and /debug log.

func (m *Model) renderLogs(w, h int) string {
	if m.logDirty {
		m.refreshLogView()
	}
	return panel(m.logVP.View(), w, h)
}

package ui

import (
	"fmt"
	"strings"

	"kaxiom/internal/modules"
)

// Modules tab: scrollable module list with the description and current setting
// values of the selected module.

func (m *Model) renderModules(w, h int) string {
	innerW := max(30, w-4)
	list := m.mods.List()
	if len(list) == 0 {
		return panel(styleDim.Render("No modules registered."), w, h)
	}
	m.modIdx = clamp(m.modIdx, 0, len(list)-1)
	maxRows := clamp(h-11, 3, len(list))
	start := 0
	if m.modIdx >= maxRows {
		start = m.modIdx - maxRows + 1
	}
	end := min(len(list), start+maxRows)

	var b strings.Builder
	b.WriteString(styleBold.Render("Modules") + styleFaint.Render(fmt.Sprintf("  %d registered · toggles apply live to every session", len(list))) + "\n\n")

	for i := start; i < end; i++ {
		it := list[i]
		state := "[OFF]"
		if it.Enabled {
			state = "[ON] "
		}
		name := fmt.Sprintf("%-22s", it.Name)
		cat := fmt.Sprintf("%-9s", it.Category)
		if i == m.modIdx {
			b.WriteString(styleAccentB.Render("❯ ") + styleSelRow.Render(state+" "+name+" ") + styleSelDim.Render(cat) + "\n")
		} else {
			st := styleFaint.Render(state)
			if it.Enabled {
				st = styleGreenB.Render(state)
			}
			b.WriteString(styleBase.Render("  ") + st + styleText.Render(" "+name+" ") + styleDim.Render(cat) + "\n")
		}
	}

	sel := list[m.modIdx]
	b.WriteString("\n")
	for _, l := range splitLines(styleDim.Width(innerW).Render(sel.Description)) {
		b.WriteString(l + "\n")
	}
	if len(sel.Settings) > 0 {
		plain := make([]string, 0, len(sel.Settings))
		for _, s := range sel.Settings {
			plain = append(plain, s.Key+"="+modules.FormatValue(sel.Values[s.Key]))
		}
		for _, l := range splitLines(styleDim.Width(innerW - 2).Render(strings.Join(plain, "  "))) {
			b.WriteString(styleFaint.Render("  ") + l + "\n")
		}
	}
	stateStr := styleFaint.Render("disabled")
	if sel.Enabled {
		stateStr = styleGreenB.Render("enabled")
	}
	b.WriteString(styleFaint.Render("Category ") + styleText.Render(sel.Category) + styleFaint.Render("   State ") + stateStr)
	return panel(b.String(), w, h)
}

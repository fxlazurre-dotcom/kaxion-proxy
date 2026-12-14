package ui

import (
	"fmt"
	"strings"

	"kaxiom/internal/modules"
)

// Device tab: the dedicated window for the DeviceSpoofer module (device
// model, OS, device ID / client random ID modes, language, GUI scale). It
// edits the module directly with the keyboard; every change is persisted.

type deviceRow struct {
	Label      string
	Key        string
	Setting    modules.Setting
	HasSetting bool
}

func deviceRows(info modules.Info) []deviceRow {
	rows := []deviceRow{{Label: "Enabled"}}
	for _, s := range info.Settings {
		rows = append(rows, deviceRow{Label: s.Label, Key: s.Key, Setting: s, HasSetting: true})
	}
	return rows
}

func (m *Model) renderDevice(w, h int) string {
	innerW := max(30, w-4)
	info, ok := m.mods.Info("DeviceSpoofer")
	if !ok {
		return panel(styleDim.Render("DeviceSpoofer module is not registered."), w, h)
	}
	rows := deviceRows(info)
	m.devIdx = clamp(m.devIdx, 0, len(rows)-1)

	var b strings.Builder
	state := styleFaint.Render("disabled")
	if info.Enabled {
		state = styleGreenB.Render("enabled")
	}
	b.WriteString(styleBold.Render("Device Spoofer") + styleFaint.Render("  applied on every upstream dial") + "   " + state + "\n\n")

	for _, l := range splitLines(styleDim.Width(innerW).Render(info.Description)) {
		b.WriteString(l + "\n")
	}
	b.WriteString("\n")

	for i, row := range rows {
		selected := i == m.devIdx
		prefix := "  "
		label := fmt.Sprintf("%-22s", row.Label)
		value := ""
		if !row.HasSetting {
			if info.Enabled {
				value = styleGreenB.Render("ON")
			} else {
				value = styleFaint.Render("OFF")
			}
		} else {
			cur := info.Values[row.Key]
			value = styleText.Render(modules.FormatValue(cur))
			switch row.Setting.Type {
			case modules.TypeEnum:
				value += styleFaint.Render("  ‹click to cycle›")
			case modules.TypeBool:
				if bv, _ := cur.(bool); bv {
					value = styleGreenB.Render("ON")
				} else {
					value = styleFaint.Render("OFF")
				}
			case modules.TypeInt, modules.TypeFloat:
				value += styleFaint.Render(fmt.Sprintf("  [%g..%g]", row.Setting.Min, row.Setting.Max))
			default:
				value += styleFaint.Render("  ‹enter to edit›")
			}
		}
		if selected {
			b.WriteString(styleAccentB.Render("❯ ") + styleSelRow.Render(label) + " " + value + "\n")
		} else {
			b.WriteString(styleBase.Render(prefix) + styleDim.Render(label) + " " + value + "\n")
		}
		if m.editMode == "device:"+row.Key {
			b.WriteString(styleFaint.Render("    editing — type a value below and press Enter (Esc cancels)") + "\n")
		}
	}
	b.WriteString("\n")
	b.WriteString(styleFaint.Render("Changes are saved to config.json immediately. Enable/disable with Enter on Enabled or /use DeviceSpoofer."))
	return panel(b.String(), w, h)
}

package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"kaxiom/internal/modules"
	"kaxiom/internal/relay"
)

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ready = true
		m.layout()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case eventMsg:
		m.handleEvent(msg.ev)
		return m, m.waitEvent()

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	inputEmpty := m.input.Value() == ""

	switch key {
	case "ctrl+c":
		m.Shutdown()
		return m, tea.Quit
	case "esc":
		if m.loggingIn {
			m.cancelLogin()
			return m, nil
		}
		if m.editMode != "" {
			m.setEditMode("")
			m.input.SetValue("")
			return m, nil
		}
		if !inputEmpty {
			m.input.SetValue("")
			return m, nil
		}
		return m, nil
	case "tab":
		m.tab = (m.tab + 1) % tabCount
		if m.editMode != "" {
			m.setEditMode("")
			m.input.SetValue("")
		}
		return m, nil
	case "shift+tab":
		m.tab = (m.tab + tabCount - 1) % tabCount
		if m.editMode != "" {
			m.setEditMode("")
			m.input.SetValue("")
		}
		return m, nil
	}

	// Tab specific navigation that does not conflict with typing.
	switch m.tab {
	case tabLogs:
		switch key {
		case "up", "down", "pgup", "pgdown", "home", "end":
			var cmd tea.Cmd
			m.logVP, cmd = m.logVP.Update(msg)
			return m, cmd
		}
	case tabModules:
		if inputEmpty {
			switch key {
			case "up", "k":
				m.modIdx--
				m.clampModuleIdx()
				return m, nil
			case "down", "j":
				m.modIdx++
				m.clampModuleIdx()
				return m, nil
			}
		}
	case tabDevice:
		if inputEmpty {
			switch key {
			case "up", "k":
				m.devIdx--
				m.clampDeviceIdx()
				return m, nil
			case "down", "j":
				m.devIdx++
				m.clampDeviceIdx()
				return m, nil
			}
		}
	case tabAccount:
		if m.loggingIn && inputEmpty && m.deviceCode.UserCode != "" {
			switch key {
			case "o":
				return m, openURL(m.deviceCode.VerificationURI)
			case "c":
				return m, m.copyCode()
			}
		}
	}

	if key == "enter" {
		v := strings.TrimSpace(m.input.Value())
		m.input.SetValue("")
		if v == "" {
			// Enter on an empty prompt is the tab's primary action, except while
			// editing a field, where an empty value simply cancels the edit.
			if m.editMode != "" {
				m.setEditMode("")
				m.chatAdd("dim", "Edit cancelled.")
				return m, nil
			}
			return m, m.primaryAction()
		}
		return m, m.submit(v)
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *Model) primaryAction() tea.Cmd {
	switch m.tab {
	case tabChat:
		m.chatAdd("dim", "Type a message to chat through the relay, or /help for commands.")
	case tabAccount:
		if m.loggingIn {
			return nil
		}
		if !m.signedIn {
			return m.startLogin()
		}
		return m.refreshProfile("manual")
	case tabProxy:
		if m.proxyState.Running {
			m.stopProxy()
		} else {
			return m.startProxy()
		}
	case tabModules:
		m.toggleSelected()
	case tabDevice:
		m.deviceActivate()
	}
	return nil
}

// clampDeviceIdx keeps the Device tab cursor inside the rows.
func (m *Model) clampDeviceIdx() {
	info, ok := m.mods.Info("DeviceSpoofer")
	if !ok {
		m.devIdx = 0
		return
	}
	m.devIdx = clamp(m.devIdx, 0, len(deviceRows(info))-1)
}

// deviceActivate performs the Enter action on the selected Device tab row:
// toggles Enabled, flips bools, cycles enums and opens the prompt for text and
// number fields.
func (m *Model) deviceActivate() {
	info, ok := m.mods.Info("DeviceSpoofer")
	if !ok {
		return
	}
	rows := deviceRows(info)
	m.devIdx = clamp(m.devIdx, 0, len(rows)-1)
	row := rows[m.devIdx]
	if !row.HasSetting {
		on, _ := m.mods.Toggle("DeviceSpoofer")
		if on {
			m.chatAdd("kx", "DeviceSpoofer enabled — applies on the next upstream dial.")
		} else {
			m.chatAdd("kx", "DeviceSpoofer disabled.")
		}
		return
	}
	cur := info.Values[row.Key]
	switch row.Setting.Type {
	case modules.TypeBool:
		b, _ := cur.(bool)
		if v, err := m.mods.SetValue("DeviceSpoofer", row.Key, !b); err != nil {
			m.chatAdd("error", err.Error())
		} else {
			m.chatAdd("kx", fmt.Sprintf("DeviceSpoofer.%s = %s", row.Key, modules.FormatValue(v)))
		}
	case modules.TypeEnum:
		s, _ := cur.(string)
		opts := row.Setting.Options
		next := ""
		for i, o := range opts {
			if o == s {
				next = opts[(i+1)%len(opts)]
				break
			}
		}
		if next == "" && len(opts) > 0 {
			next = opts[0]
		}
		if v, err := m.mods.SetValue("DeviceSpoofer", row.Key, next); err != nil {
			m.chatAdd("error", err.Error())
		} else {
			m.chatAdd("kx", fmt.Sprintf("DeviceSpoofer.%s = %s", row.Key, modules.FormatValue(v)))
		}
	default:
		m.setEditMode("device:" + row.Key)
		m.input.SetValue(modules.FormatValue(cur))
	}
}

// deviceSubmit applies a text/number edit from the prompt.
func (m *Model) deviceSubmit(key, raw string) {
	val, err := m.mods.SetValue("DeviceSpoofer", key, raw)
	if err != nil {
		m.chatAdd("error", err.Error())
		return
	}
	m.chatAdd("kx", fmt.Sprintf("DeviceSpoofer.%s = %s", key, modules.FormatValue(val)))
}

func (m *Model) submit(v string) tea.Cmd {
	if m.editMode != "" {
		mode := m.editMode
		m.setEditMode("")
		switch mode {
		case "listen":
			m.cfg.ListenAddr = v
			_ = m.cfg.Save()
			m.chatAdd("kx", "Listen address set to "+v+".")
		case "remote":
			r := relay.NormalizeRemote(v)
			m.cfg.Remote = r
			_ = m.cfg.Save()
			m.chatAdd("kx", "Remote server set to "+r+".")
		default:
			if strings.HasPrefix(mode, "device:") {
				m.deviceSubmit(strings.TrimPrefix(mode, "device:"), v)
			}
		}
		return nil
	}
	if strings.HasPrefix(v, "/") {
		m.chatAdd("user", v)
		return m.runCommand(v)
	}
	m.chatAdd("user", v)
	if n := m.prx.BroadcastChat(v); n == 0 {
		m.chatAdd("dim", "No Minecraft client is connected through the relay, so nothing was sent.")
	}
	return nil
}

func (m *Model) setEditMode(mode string) {
	m.editMode = mode
}

func (m *Model) clampModuleIdx() {
	n := len(m.mods.List())
	if n == 0 {
		m.modIdx = 0
		return
	}
	m.modIdx = clamp(m.modIdx, 0, n-1)
}

func (m *Model) toggleSelected() {
	list := m.mods.List()
	if len(list) == 0 {
		return
	}
	m.modIdx = clamp(m.modIdx, 0, len(list)-1)
	m.toggleModule(list[m.modIdx].Name)
}

func (m *Model) toggleModule(name string) {
	on, ok := m.mods.Toggle(name)
	if !ok {
		return
	}
	state := "enabled"
	if !on {
		state = "disabled"
	}
	m.chatAdd("kx", "Module \""+name+"\" "+state+".")
}

func (m *Model) resolveModule(arg string) (string, bool) {
	return m.mods.Resolve(arg)
}

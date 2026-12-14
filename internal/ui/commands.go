package ui

import (
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"

	"kaxiom/internal/relay"
)

const helpText = `Commands
  /login, /logout           Xbox account sign-in (device code) / sign out
  /listen <addr>            signaling address to listen on (default :19132)
  /remote <target>          upstream server:
                              /remote lifeboat          RakNet alias (play.lbsg.net:19132)
                              /remote host:19132        any RakNet server (cubecraft, hive, …)
                              /remote http://host:port  a NetherNet server URL
  /connect, /disconnect     start / stop the relay
  /ping                     query the remote server status
  /debug [on|off]           log everything: every packet, raw login packets, dial steps
                              → Logs tab + %AppData%\kaxiom\logs\debug-*.log
  /mtu <n>                  RakNet MTU cap for the upstream leg (default 1400, 0 = no cap)
  /attempts <n>             upstream dial attempts with fresh DNS each (default 3, 1..10)
  /use <module>             toggle a module, e.g. /use PacketLogger
  /test-clickgui [on|off]   Windows overlay (ESP, HUD); shown only while Minecraft is focused
  /say <text>               send a chat message through the relay
  /clear                    clear this transcript
  /quit                     exit kaxiom

In Minecraft chat (relay intercepts, never reaches the server):
  .help · .modules · .speed on|off · .speed 0.3 · .settime 13000
  .set <module> <setting> <value> · .<module> [on|off] · .openconfig
  .test-clickgui on|off · .overlay on|off`

func (m *Model) runCommand(v string) tea.Cmd {
	fields := strings.Fields(v)
	if len(fields) == 0 {
		return nil
	}
	cmd := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	arg := strings.TrimSpace(strings.TrimPrefix(v, fields[0]))

	switch cmd {
	case "help", "h", "?":
		m.chatAdd("kx", helpText)
	case "login", "signin":
		return m.startLogin()
	case "logout", "signout":
		m.logout()
	case "listen", "addr":
		if arg == "" {
			m.setEditMode("listen")
			m.input.SetValue(m.cfg.ListenAddr)
			return nil
		}
		m.cfg.ListenAddr = arg
		_ = m.cfg.Save()
		m.chatAdd("kx", "Listen address set to "+arg+".")
	case "remote", "server":
		if arg == "" {
			m.setEditMode("remote")
			m.input.SetValue(m.cfg.Remote)
			return nil
		}
		r := relay.NormalizeRemote(arg)
		m.cfg.Remote = r
		_ = m.cfg.Save()
		m.chatAdd("kx", "Remote server set to "+r+".")
	case "connect", "start":
		return m.startProxy()
	case "disconnect", "stop":
		if !m.proxyState.Running {
			m.chatAdd("dim", "Relay is not running.")
			return nil
		}
		m.stopProxy()
	case "ping", "status":
		return m.pingRemote()
	case "debug":
		switch strings.ToLower(arg) {
		case "on":
			if !m.debugOn.Load() {
				m.toggleDebug()
			}
		case "off":
			if m.debugOn.Load() {
				m.toggleDebug()
			}
		default:
			m.toggleDebug()
		}
	case "mtu":
		if arg == "" {
			m.chatAdd("kx", fmt.Sprintf("RakNet upstream MTU cap: %d (0 = no cap). Use /mtu <n>, e.g. /mtu 1200.", m.cfg.RakNetMTU))
			return nil
		}
		n, err := strconv.Atoi(arg)
		if err != nil || n < 0 || n > 1500 {
			m.chatAdd("error", "Usage: /mtu <n> where n is 0 (no cap) or 576..1500, e.g. /mtu 1200")
			return nil
		}
		m.cfg.RakNetMTU = n
		m.prx.SetRakNetMTU(n)
		_ = m.cfg.Save()
		m.chatAdd("kx", fmt.Sprintf("RakNet upstream MTU cap set to %d. Applies to new upstream dials (reconnect the Minecraft client to retry).", n))
	case "attempts", "tries":
		if arg == "" {
			m.chatAdd("kx", fmt.Sprintf("Upstream dial attempts: %d (fresh DNS lookup per attempt). Use /attempts <1-10>.", m.cfg.DialAttempts))
			return nil
		}
		n, err := strconv.Atoi(arg)
		if err != nil || n < 1 || n > 10 {
			m.chatAdd("error", "Usage: /attempts <n> where n is 1..10 (default 3)")
			return nil
		}
		m.cfg.DialAttempts = n
		m.prx.SetDialAttempts(n)
		_ = m.cfg.Save()
		m.chatAdd("kx", fmt.Sprintf("Upstream dial attempts set to %d. Applies to new upstream dials.", n))
	case "test-clickgui", "clickgui", "overlay":
		on := m.ovl != nil && !m.ovl.Enabled()
		switch strings.ToLower(strings.TrimSpace(arg)) {
		case "", "toggle":
		case "on", "true", "1":
			on = true
		case "off", "false", "0":
			on = false
		default:
			m.chatAdd("error", "Usage: /test-clickgui [on|off]")
			return nil
		}
		m.setOverlay(on, true)
		return nil
	case "use", "toggle":
		if arg == "" {
			m.chatAdd("warn", "Usage: /use <module>, e.g. /use PacketLogger. Open the Modules tab to browse.")
			return nil
		}
		name, ok := m.resolveModule(arg)
		if !ok {
			m.chatAdd("error", fmt.Sprintf("No module matching %q. Open the Modules tab to see all modules.", arg))
			return nil
		}
		m.toggleModule(name)
	case "modules", "mods":
		parts := make([]string, 0, 8)
		for _, it := range m.mods.List() {
			st := "off"
			if it.Enabled {
				st = "on"
			}
			parts = append(parts, fmt.Sprintf("%s [%s]", it.Name, st))
		}
		m.chatAdd("kx", "Modules: "+strings.Join(parts, ", "))
	case "say":
		if arg == "" {
			m.chatAdd("warn", "Usage: /say <message>")
			return nil
		}
		if n := m.prx.BroadcastChat(arg); n == 0 {
			m.chatAdd("dim", "No Minecraft client is connected through the relay, so nothing was sent.")
		}
	case "clear", "cls":
		m.chat = nil
		m.chatAdd("dim", "Transcript cleared.")
	case "quit", "exit", "q":
		m.Shutdown()
		return tea.Quit
	default:
		m.chatAdd("error", fmt.Sprintf("Unknown command /%s. Type /help for the list of commands.", cmd))
	}
	return nil
}

// setOverlay toggles the external Windows overlay, persists the setting and
// applies it live. announce adds a chat transcript line (only from the UI
// thread); the log event is safe from any goroutine.
func (m *Model) setOverlay(on, announce bool) bool {
	if m.ovl == nil {
		return false
	}
	m.cfg.Overlay = on
	_ = m.cfg.Save()
	m.ovl.SetEnabled(on)
	if on {
		m.emit(event{kind: "log", level: "info", text: "overlay enabled — shown while Minecraft is the foreground window"})
		if announce {
			m.chatAdd("kx", "Overlay enabled. It is drawn only while Minecraft is focused; enable ESP / Watermark / ArrayList / Coordinates. In-game GUI: .openconfig.")
		}
	} else {
		m.emit(event{kind: "log", level: "info", text: "overlay disabled"})
		if announce {
			m.chatAdd("kx", "Overlay disabled.")
		}
	}
	return on
}

func (m *Model) pingRemote() tea.Cmd {
	remote := m.cfg.Remote
	if remote == "" {
		m.chatAdd("warn", "No remote server set. Use /remote <url> first.")
		return nil
	}
	m.chatAdd("dim", "Pinging "+remote+"…")
	go func() {
		st, err := relay.Ping(m.ctx, remote)
		if err != nil {
			m.emit(event{kind: "pong", err: err})
			return
		}
		m.emit(event{kind: "pong", text: fmt.Sprintf("%s — %d/%d players · v%s (proto %d) · %s upstream",
			st.ServerName, st.PlayerCount, st.MaxPlayers, st.Version, st.Protocol, st.Transport)})
	}()
	return nil
}

// copyCode copies the device code via the system clipboard (tea.Cmd).
func (m *Model) copyCode() tea.Cmd {
	code := m.deviceCode.UserCode
	return func() tea.Msg {
		err := clipboard.WriteAll(code)
		return eventMsg{ev: event{kind: "copy_done", err: err}}
	}
}

// openURL opens a URL in the default browser (tea.Cmd).
func openURL(u string) tea.Cmd {
	return func() tea.Msg {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "windows":
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
		case "darwin":
			cmd = exec.Command("open", u)
		default:
			cmd = exec.Command("xdg-open", u)
		}
		if err := cmd.Start(); err != nil {
			return eventMsg{ev: event{kind: "log", level: "warn", text: "open browser: " + err.Error()}}
		}
		go func() { _ = cmd.Wait() }()
		return nil
	}
}

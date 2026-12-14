package ui

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"kaxiom/internal/auth"
	"kaxiom/internal/config"
	"kaxiom/internal/modules"
	"kaxiom/internal/modules/impl/all"
	"kaxiom/internal/relay"
)

func newTestModel(t *testing.T) (*Model, *config.Config) {
	t.Helper()
	t.Setenv("AppData", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	cfg := config.Default()
	am := auth.NewManager()
	mm := modules.NewManager()
	all.Register(mm)
	m := New(cfg, am, mm)
	t.Cleanup(m.Shutdown)

	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	return m, cfg
}

func (m *Model) typeText(s string) {
	m.input.SetValue(s)
}

func (m *Model) press(key tea.KeyType) {
	m.Update(tea.KeyMsg{Type: key})
}

func TestInitialViewAndTabs(t *testing.T) {
	m, _ := newTestModel(t)
	v := m.View()
	for _, want := range []string{"✻ kaxiom", "Chat", "Account", "Proxy", "Modules", "Logs", "not signed in", "relay off"} {
		if !strings.Contains(v, want) {
			t.Errorf("initial view missing %q", want)
		}
	}

	// Cycle through every tab and make sure rendering never panics or is empty.
	for i := 0; i < tabCount; i++ {
		v = m.View()
		if lipglossHeight(v) < 30 {
			t.Errorf("tab %d view too short: %d lines", m.tab, lipglossHeight(v))
		}
		m.press(tea.KeyTab)
	}
	if m.tab != 0 {
		t.Errorf("tab after full cycle = %d, want 0", m.tab)
	}
}

func TestCommands(t *testing.T) {
	m, cfg := newTestModel(t)

	m.typeText("/help")
	m.press(tea.KeyEnter)
	if !strings.Contains(m.chat[len(m.chat)-1].text, "Commands") {
		t.Errorf("/help did not add help text, last line: %q", m.chat[len(m.chat)-1].text)
	}

	m.typeText("/remote play.example.net:19132")
	m.press(tea.KeyEnter)
	if cfg.Remote != "raknet://play.example.net:19132" {
		t.Errorf("remote = %q", cfg.Remote)
	}

	m.typeText("/remote lifeboat")
	m.press(tea.KeyEnter)
	if cfg.Remote != "raknet://play.lbsg.net:19132" {
		t.Errorf("lifeboat alias resolved to %q", cfg.Remote)
	}
	m.typeText("/remote http://nether.example.net:19132")
	m.press(tea.KeyEnter)
	if cfg.Remote != "http://nether.example.net:19132" {
		t.Errorf("nethernet remote = %q", cfg.Remote)
	}

	m.typeText("/listen :20000")
	m.press(tea.KeyEnter)
	if cfg.ListenAddr != ":20000" {
		t.Errorf("listen = %q", cfg.ListenAddr)
	}

	m.typeText("/use TimeChanger") // legacy alias for SetTime
	m.press(tea.KeyEnter)
	if !m.mods.Enabled("SetTime") {
		t.Error("SetTime should be enabled after /use TimeChanger")
	}
	m.typeText("/use time_changer")
	m.press(tea.KeyEnter)
	if m.mods.Enabled("SetTime") {
		t.Error("SetTime should be toggled off after second /use")
	}
	m.typeText("/use speed")
	m.press(tea.KeyEnter)
	if !m.mods.Enabled("Speed") {
		t.Error("Speed should be enabled after /use speed")
	}
	m.typeText("/use speed")
	m.press(tea.KeyEnter)

	m.typeText("/nope")
	m.press(tea.KeyEnter)
	if last := m.chat[len(m.chat)-1]; last.role != "error" || !strings.Contains(last.text, "Unknown command") {
		t.Errorf("unknown command reply = %+v", last)
	}

	// Plain text without a connected client should explain that nothing was sent.
	m.typeText("hello world")
	m.press(tea.KeyEnter)
	if last := m.chat[len(m.chat)-1]; !strings.Contains(last.text, "No Minecraft client") {
		t.Errorf("plain chat reply = %+v", last)
	}
}

func TestConnectWithoutRemoteWarns(t *testing.T) {
	m, _ := newTestModel(t)
	m.typeText("/connect")
	m.press(tea.KeyEnter)
	if last := m.chat[len(m.chat)-1]; last.role != "warn" || !strings.Contains(last.text, "No remote server") {
		t.Errorf("connect without remote reply = %+v", last)
	}
	if m.proxyState.Running {
		t.Error("relay must not be running")
	}
}

func TestModulesTabToggle(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab = tabModules
	m.press(tea.KeyEnter) // toggle first module in sorted order
	list := m.mods.List()
	if len(list) == 0 || !m.mods.Enabled(list[0].Name) {
		t.Fatalf("first module was not toggled on: %+v", list)
	}
	v := m.View()
	if !strings.Contains(v, "Modules") || !strings.Contains(v, "enabled") {
		t.Errorf("modules view missing details")
	}
	m.press(tea.KeyDown)
	if m.modIdx != 1 {
		t.Errorf("modIdx after down = %d", m.modIdx)
	}
	m.press(tea.KeyUp)
	m.press(tea.KeyUp)
	if m.modIdx != 0 {
		t.Errorf("modIdx should clamp at 0, got %d", m.modIdx)
	}
}

func TestDeviceCodeFlowStatesRender(t *testing.T) {
	m, _ := newTestModel(t)

	m.handleEvent(event{kind: "auth_code", code: auth.DeviceCode{
		VerificationURI: "https://www.microsoft.com/link",
		UserCode:        "ABCD1234",
	}})
	m.loggingIn = true
	m.tab = tabAccount
	v := m.View()
	for _, want := range []string{"https://www.microsoft.com/link", "ABCD1234", "Waiting"} {
		if !strings.Contains(v, want) {
			t.Errorf("device code view missing %q", want)
		}
	}

	// A successful sign-in event with a signed-in manager shows the profile.
	m.loggingIn = false
	m.deviceCode = auth.DeviceCode{}
	m.signedIn = true
	m.profile = auth.Profile{Gamertag: "Steve", XUID: "2535000000000000", UUID: "00000000-0000-0000-0000-000000000001"}
	v = m.View()
	for _, want := range []string{"Signed in", "Steve", "2535000000000000"} {
		if !strings.Contains(v, want) {
			t.Errorf("signed-in view missing %q", want)
		}
	}
}

func TestProxyRunningStateRender(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab = tabProxy
	m.cfg.Remote = "http://play.example.net:19132"
	m.handleEvent(event{kind: "proxy_state", state: relay.State{
		Running: true, ListenAddr: ":19132", AdvertiseAddr: "192.168.0.10:19132",
		NetworkID: "123456789", Remote: m.cfg.Remote, Transport: "nethernet", Clients: 2, PacketsToServer: 10, PacketsToClient: 20,
	}})
	v := m.View()
	for _, want := range []string{"Running", "http://192.168.0.10:19132", "123456789", "2 connected", "↑ 10 to server", "↓ 20 to client", "NetherNet (WebRTC)"} {
		if !strings.Contains(v, want) {
			t.Errorf("proxy view missing %q", want)
		}
	}

	// Lifeboat: RakNet upstream, NetherNet join URL stays the same.
	m.cfg.Remote = "raknet://play.lbsg.net:19132"
	m.handleEvent(event{kind: "proxy_state", state: relay.State{
		Running: true, ListenAddr: ":19132", AdvertiseAddr: "192.168.0.10:19132",
		NetworkID: "123456789", Remote: m.cfg.Remote, Transport: "raknet",
	}})
	v = m.View()
	for _, want := range []string{"raknet://play.lbsg.net:19132", "RakNet (upstream leg)", "http://192.168.0.10:19132"} {
		if !strings.Contains(v, want) {
			t.Errorf("lifeboat proxy view missing %q", want)
		}
	}
}

func TestLogsTabAndEditMode(t *testing.T) {
	m, cfg := newTestModel(t)
	m.handleEvent(event{kind: "log", level: "info", text: "relay started"})
	m.handleEvent(event{kind: "log", level: "error", text: "something broke"})
	m.tab = tabLogs
	v := m.View()
	if !strings.Contains(v, "relay started") || !strings.Contains(v, "something broke") {
		t.Error("logs tab does not show log entries")
	}

	// /remote without argument enters edit mode, Enter applies the value.
	m.tab = tabChat
	m.typeText("/remote")
	m.press(tea.KeyEnter)
	if m.editMode != "remote" {
		t.Fatalf("editMode = %q, want remote", m.editMode)
	}
	m.typeText("example.org:19132")
	m.press(tea.KeyEnter)
	if m.editMode != "" || cfg.Remote != "raknet://example.org:19132" {
		t.Errorf("edit mode apply failed: mode=%q remote=%q", m.editMode, cfg.Remote)
	}

	// Enter with an empty value while editing cancels the edit instead of
	// triggering the tab's primary action.
	m.tab = tabModules
	m.typeText("/listen")
	m.press(tea.KeyEnter)
	if m.editMode != "listen" {
		t.Fatalf("editMode = %q, want listen", m.editMode)
	}
	m.typeText("")
	m.press(tea.KeyEnter)
	if m.editMode != "" {
		t.Errorf("empty Enter should cancel edit mode, got %q", m.editMode)
	}
	if cfg.ListenAddr != ":20000" && cfg.ListenAddr != ":19132" {
		t.Errorf("listen addr unexpectedly changed to %q", cfg.ListenAddr)
	}
}

func TestSmallAndLargeTerminals(t *testing.T) {
	m, _ := newTestModel(t)
	m.loggingIn = true
	m.deviceCode = auth.DeviceCode{VerificationURI: "https://www.microsoft.com/link", UserCode: "WXYZ9876"}
	m.cfg.Remote = "http://play.example.net:19132"

	for _, size := range [][2]int{{40, 14}, {60, 20}, {80, 24}, {160, 50}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for tab := 0; tab < tabCount; tab++ {
			m.tab = tab
			if v := m.View(); v == "" {
				t.Errorf("empty view at %dx%d tab %d", size[0], size[1], tab)
			}
		}
	}
	// Tiny terminals get a friendly message instead of broken layout.
	m.Update(tea.WindowSizeMsg{Width: 20, Height: 5})
	if v := m.View(); !strings.Contains(v, "at least 40x14") {
		t.Errorf("expected minimum-size message, got %q", v)
	}
}

func TestEscAndQuitKeys(t *testing.T) {
	m, _ := newTestModel(t)

	m.typeText("/remote")
	m.press(tea.KeyEnter)
	if m.editMode != "remote" {
		t.Fatal("expected remote edit mode")
	}
	m.press(tea.KeyEsc)
	if m.editMode != "" || m.input.Value() != "" {
		t.Errorf("esc should leave edit mode and clear input: mode=%q value=%q", m.editMode, m.input.Value())
	}

	m.typeText("draft")
	m.press(tea.KeyEsc)
	if m.input.Value() != "" {
		t.Error("esc should clear non-empty input")
	}
}

func TestDebugModeWritesEveryLogToFile(t *testing.T) {
	m, _ := newTestModel(t)
	m.typeText("/debug")
	m.press(tea.KeyEnter)
	if !m.debugOn.Load() {
		t.Fatal("/debug did not enable debug mode")
	}
	path := m.debugPath
	if path == "" {
		t.Fatal("debug log path is empty")
	}
	if !strings.Contains(m.View(), "DEBUG") {
		t.Error("header should show the DEBUG chip while debug is on")
	}

	// Lines arriving from the proxy (raw packets, dial steps, module output)
	// while debug is on must land in the file.
	m.handleEvent(event{kind: "log", level: "debug", text: "raw id=1 len=35803 192.168.0.2:5000 → 51.77.195.140:19132 8065…"})
	m.handleEvent(event{kind: "log", level: "warn", text: "upstream dial: 51.77.195.69:19132 failed after 12s: context deadline exceeded"})
	m.handleEvent(event{kind: "log", level: "info", text: "upstream dial: connected to 51.77.195.140:19132 in 221ms"})

	m.typeText("/debug off")
	m.press(tea.KeyEnter)
	if m.debugOn.Load() {
		t.Fatal("/debug off did not disable debug mode")
	}
	if strings.Contains(m.View(), "● DEBUG") {
		t.Error("DEBUG chip should disappear when debug is off")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read debug log: %v", err)
	}
	content := string(data)
	for _, want := range []string{
		"# kaxiom v",
		"debug mode enabled",
		"raw id=1 len=35803",
		"51.77.195.69:19132 failed after 12s",
		"connected to 51.77.195.140:19132",
		"debug mode disabled",
		"[DEBUG]",
		"[WARN ]",
		"[INFO ]",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("debug log missing %q", want)
		}
	}

	// Once debug is off, nothing else is appended.
	m.handleEvent(event{kind: "log", level: "info", text: "after-disable-marker"})
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), "after-disable-marker") {
		t.Error("log written to debug file after debug was disabled")
	}

	// Toggling on again opens a fresh file.
	m.typeText("/debug")
	m.press(tea.KeyEnter)
	if !m.debugOn.Load() || m.debugPath == "" || m.debugFile == nil {
		t.Error("debug mode did not re-enable")
	}
}

func TestMTUCommand(t *testing.T) {
	m, cfg := newTestModel(t)
	if cfg.RakNetMTU != config.DefaultRakNetMTU {
		t.Fatalf("default RakNetMTU = %d, want %d", cfg.RakNetMTU, config.DefaultRakNetMTU)
	}
	m.typeText("/mtu 1200")
	m.press(tea.KeyEnter)
	if cfg.RakNetMTU != 1200 || m.prx.RakNetMTU() != 1200 {
		t.Errorf("mtu not applied: cfg=%d proxy=%d", cfg.RakNetMTU, m.prx.RakNetMTU())
	}
	m.typeText("/mtu 0")
	m.press(tea.KeyEnter)
	if cfg.RakNetMTU != 0 || m.prx.RakNetMTU() != 0 {
		t.Errorf("mtu 0 (no cap) not applied: cfg=%d proxy=%d", cfg.RakNetMTU, m.prx.RakNetMTU())
	}
	m.typeText("/mtu abc")
	m.press(tea.KeyEnter)
	if cfg.RakNetMTU != 0 {
		t.Errorf("invalid mtu must not change config, got %d", cfg.RakNetMTU)
	}
	if last := m.chat[len(m.chat)-1]; last.role != "error" {
		t.Errorf("invalid mtu should report an error, got %+v", last)
	}
}

func lipglossHeight(s string) int { return strings.Count(s, "\n") + 1 }

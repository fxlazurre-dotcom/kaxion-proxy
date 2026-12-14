package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTestClickGUICommand(t *testing.T) {
	m, cfg := newTestModel(t)
	if cfg.Overlay || m.ovl.Enabled() {
		t.Fatal("overlay must be disabled by default")
	}
	m.typeText("/test-clickgui on")
	m.press(tea.KeyEnter)
	if !cfg.Overlay || !m.ovl.Enabled() {
		t.Fatalf("overlay not enabled: cfg=%v service=%v", cfg.Overlay, m.ovl.Enabled())
	}
	if last := m.chat[len(m.chat)-1]; !strings.Contains(last.text, "Overlay enabled") {
		t.Errorf("chat reply = %+v", last)
	}
	m.typeText("/test-clickgui off")
	m.press(tea.KeyEnter)
	if cfg.Overlay || m.ovl.Enabled() {
		t.Fatal("overlay must be disabled after /test-clickgui off")
	}
	m.typeText("/overlay on")
	m.press(tea.KeyEnter)
	if !cfg.Overlay || !m.ovl.Enabled() {
		t.Fatal("/overlay alias must enable the overlay")
	}
	m.typeText("/test-clickgui off")
	m.press(tea.KeyEnter)
	m.typeText("/test-clickgui bogus")
	m.press(tea.KeyEnter)
	if last := m.chat[len(m.chat)-1]; last.role != "error" || !strings.Contains(last.text, "Usage") {
		t.Errorf("invalid arg reply = %+v", last)
	}
	if cfg.Overlay {
		t.Fatal("invalid arg must not enable the overlay")
	}
}

func TestDeviceTabEditing(t *testing.T) {
	m, cfg := newTestModel(t)
	m.tab = tabDevice
	v := m.View()
	for _, want := range []string{"Device Spoofer", "Device Model", "samsung SM-S911B", "Device ID", "Stable ID Seed", "Language"} {
		if !strings.Contains(v, want) {
			t.Errorf("device view missing %q", want)
		}
	}
	if m.mods.Enabled("DeviceSpoofer") {
		t.Fatal("DeviceSpoofer should start disabled")
	}
	// Enter on the Enabled row toggles the module.
	m.press(tea.KeyEnter)
	if !m.mods.Enabled("DeviceSpoofer") {
		t.Fatal("Enter on Enabled must enable DeviceSpoofer")
	}
	if cfg.Modules["DeviceSpoofer"] != true {
		t.Error("module state was not persisted to config")
	}

	// Row 1 = Device Model (enum): Enter cycles to the next option.
	m.press(tea.KeyDown)
	m.press(tea.KeyEnter)
	if got := m.mods.Value("DeviceSpoofer", "device_model"); got != "Google Pixel 8" {
		t.Fatalf("device_model after cycle = %v, want Google Pixel 8", got)
	}

	// Device OS is row 3: cycle Android → Windows.
	m.press(tea.KeyDown)
	m.press(tea.KeyDown)
	m.press(tea.KeyEnter)
	if got := m.mods.Value("DeviceSpoofer", "device_os"); got != "Windows" {
		t.Fatalf("device_os after cycle = %v, want Windows", got)
	}

	// Move to Language (row 8: enabled, model, custom model, OS, id mode,
	// custom id, random id mode, seed, language, gui scale) and edit it.
	for i := 0; i < 5; i++ {
		m.press(tea.KeyDown)
	}
	m.press(tea.KeyEnter)
	if m.editMode != "device:language" {
		t.Fatalf("editMode = %q, want device:language", m.editMode)
	}
	m.input.SetValue("en_US")
	m.press(tea.KeyEnter)
	if m.editMode != "" {
		t.Fatalf("editMode after submit = %q", m.editMode)
	}
	if got := m.mods.Value("DeviceSpoofer", "language"); got != "en_US" {
		t.Fatalf("language after edit = %v", got)
	}
	if cfg.ModuleValues["DeviceSpoofer"]["language"] != "en_US" {
		t.Errorf("language not persisted: %v", cfg.ModuleValues["DeviceSpoofer"])
	}
	if last := m.chat[len(m.chat)-1]; !strings.Contains(last.text, "DeviceSpoofer.language = en_US") {
		t.Errorf("submit reply = %+v", last)
	}

	// GUI Scale (last row) is numeric: out-of-range values are clamped and
	// invalid ones are rejected with an error while keeping the old value.
	m.devIdx = 9
	m.press(tea.KeyEnter)
	if m.editMode != "device:gui_scale" {
		t.Fatalf("editMode = %q, want device:gui_scale", m.editMode)
	}
	m.input.SetValue("99")
	m.press(tea.KeyEnter)
	if got := m.mods.Value("DeviceSpoofer", "gui_scale"); got != 4 {
		t.Errorf("gui_scale clamp = %v, want 4", got)
	}
	m.devIdx = 9
	m.press(tea.KeyEnter)
	m.input.SetValue("not-a-number")
	m.press(tea.KeyEnter)
	if got := m.mods.Value("DeviceSpoofer", "gui_scale"); got != 4 {
		t.Errorf("invalid value must keep gui_scale 4, got %v", got)
	}
	if last := m.chat[len(m.chat)-1]; last.role != "error" {
		t.Errorf("invalid numeric edit reply = %+v, want error", last)
	}
}

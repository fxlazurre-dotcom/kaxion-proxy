package all

import (
	"testing"

	"kaxiom/internal/modules"
)

// allModules lists every module kaxiom ships with.
var allModules = []string{
	"Auto Respawn", "Chat Suffix", "Packet Logger", "SetTime", "Speed",
	"ChatBypass", "Velocity", "AirJump", "AimAssist", "ClickTP",
	"Disabler", "FastBreak", "AntiBadEffects", "FakeXP", "Animator", "WeatherChanger",
	"ESP", "NameTags", "HUD", "DeviceSpoofer",
}

func TestRegisterAll(t *testing.T) {
	m := modules.NewManager()
	Register(m)

	list := m.List()
	if len(list) != len(allModules) {
		t.Fatalf("expected %d modules, got %d", len(allModules), len(list))
	}
	names := map[string]modules.Info{}
	for _, it := range list {
		names[it.Name] = it
		if it.Enabled {
			t.Errorf("module %q should be off by default", it.Name)
		}
		if it.Description == "" || it.Category == "" {
			t.Errorf("module %q is missing a category or description", it.Name)
		}
	}
	for _, want := range allModules {
		if _, ok := names[want]; !ok {
			t.Errorf("missing module %q", want)
		}
	}

	// Aliases and case/spacing-insensitive resolution.
	for arg, want := range map[string]string{
		"settime": "SetTime", "TimeChanger": "SetTime", "time_changer": "SetTime", "Time Changer": "SetTime",
		"speed": "Speed", "antiknockback": "Velocity", "velocity": "Velocity",
		"aimassist": "AimAssist", "aim_assist": "AimAssist",
		"packetlogger": "Packet Logger", "chatbypass": "ChatBypass", "anti_bad_effects": "AntiBadEffects",
		"nope": "",
	} {
		got, ok := m.Resolve(arg)
		if want == "" {
			if ok {
				t.Errorf("Resolve(%q) = %q, want not found", arg, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("Resolve(%q) = %q,%v want %q", arg, got, ok, want)
		}
	}

	// Default values of every module with settings.
	for _, c := range []struct {
		module, key string
		want        any
	}{
		{"SetTime", "time", 6000},
		{"Speed", "mode", "Simple"},
		{"Speed", "speed", 0.1},
		{"Speed", "jump", 0.0},
		{"Speed", "fake_sprint", true},
		{"Speed", "reset_motion", true},
		{"Chat Suffix", "suffix", " ᴋᴀxɪᴏᴍ"},
		{"ChatBypass", "mode", "Unicode"},
		{"ChatBypass", "chance", 0.4},
		{"Velocity", "mode", "Cancel"},
		{"Velocity", "horizontal", 0.0},
		{"Velocity", "vertical", 0.0},
		{"Velocity", "threshold", 0.1},
		{"AirJump", "speed_multiplier", 1.0},
		{"AirJump", "max_base_speed", 0.25},
		{"AimAssist", "mode", "Silent"},
		{"AimAssist", "range", 12.0},
		{"AimAssist", "target_single", false},
		{"AimAssist", "raycast", true},
		{"AimAssist", "players_only", true},
		{"AimAssist", "aim_height_offset", -0.35},
		{"AimAssist", "smooth_motion", true},
		{"AimAssist", "smooth_speed", 15.0},
		{"Disabler", "mode", "CubeCraft"},
		{"Disabler", "auto_retoggle", false},
		{"Disabler", "retoggle_delay", 1},
		{"FastBreak", "level", 5},
		{"AntiBadEffects", "night_vision", true},
		{"AntiBadEffects", "no_hurt_cam", true},
		{"AntiBadEffects", "no_fire", true},
		{"AntiBadEffects", "remove_blindness", true},
		{"AntiBadEffects", "remove_darkness", true},
		{"AntiBadEffects", "remove_nausea", true},
		{"FakeXP", "interval", 1000},
		{"FakeXP", "levels", 1},
		{"Animator", "animation", "Totem Of Undying"},
		{"Animator", "interval", 1000},
		{"Animator", "server_bound", true},
		{"Animator", "client_bound", true},
		{"WeatherChanger", "weather", "Clear"},
		{"ESP", "mode", "Box"},
		{"ESP", "color", "Accent"},
		{"ESP", "fov", 60.0},
		{"ESP", "max_distance", 60.0},
		{"ESP", "line_width", 2},
		{"ESP", "fill", false},
		{"ESP", "show_name", true},
		{"ESP", "show_distance", true},
		{"NameTags", "scale", 100},
		{"NameTags", "color", "White"},
		{"NameTags", "show_distance", true},
		{"NameTags", "background", true},
		{"NameTags", "max_distance", 60.0},
		{"HUD", "watermark", true},
		{"HUD", "watermark_text", "kaxiom"},
		{"HUD", "array_list", true},
		{"HUD", "coords", true},
		{"HUD", "color", "Accent"},
		{"DeviceSpoofer", "device_model", "samsung SM-S911B"},
		{"DeviceSpoofer", "device_os", "Android"},
		{"DeviceSpoofer", "device_id_mode", "Stable random"},
		{"DeviceSpoofer", "random_id_mode", "Stable random"},
		{"DeviceSpoofer", "stable_seed", "kaxiom"},
		{"DeviceSpoofer", "language", "ru_RU"},
		{"DeviceSpoofer", "gui_scale", 0},
	} {
		if got := m.Value(c.module, c.key); got != c.want {
			t.Errorf("%s.%s default = %v (%T), want %v", c.module, c.key, got, got, c.want)
		}
	}
}

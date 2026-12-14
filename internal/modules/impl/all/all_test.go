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
	"ESP", "Watermark", "ArrayList", "Coordinates", "DeviceSpoofer",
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
		{"ESP", "mode", "Brackets"},
		{"ESP", "tracers", false},
		{"ESP", "tracer_position", "Bottom"},
		{"ESP", "fov", 60.0},
		{"ESP", "stroke_width", 2.0},
		{"ESP", "rainbow", false},
		{"ESP", "color", "#3D9ADC"},
		{"ESP", "all_objects", false},
		{"ESP", "hide_in_ui", true},
		{"ESP", "move_prediction", false},
		{"ESP", "name_tags", true},
		{"ESP", "name_tag_size", 13},
		{"Watermark", "color_mode", "Gradient"},
		{"Watermark", "rainbow_speed", 1.0},
		{"Watermark", "custom_color", "#D97757"},
		{"Watermark", "font_style", "Bold"},
		{"Watermark", "font_size", 14},
		{"Watermark", "pos_x", 20},
		{"Watermark", "pos_y", 20},
		{"ArrayList", "sort_mode", "Length"},
		{"ArrayList", "position", "Top Right"},
		{"ArrayList", "custom_x", 20},
		{"ArrayList", "custom_y", 20},
		{"ArrayList", "animations", true},
		{"ArrayList", "animation_speed", 300},
		{"ArrayList", "font_style", "Bold"},
		{"ArrayList", "font_size", 14},
		{"ArrayList", "spacing", 2},
		{"ArrayList", "color_mode", "Rainbow"},
		{"ArrayList", "rainbow_speed", 1.0},
		{"ArrayList", "hue", 0.5},
		{"ArrayList", "custom_color", "#6200EE"},
		{"ArrayList", "show_background", true},
		{"ArrayList", "background_color", "#B2000000"},
		{"ArrayList", "show_border", true},
		{"ArrayList", "border_top", false},
		{"ArrayList", "border_bottom", false},
		{"ArrayList", "border_left", true},
		{"ArrayList", "border_right", false},
		{"Coordinates", "show_rotation", true},
		{"Coordinates", "color", "Accent"},
		{"Coordinates", "font_size", 14},
		{"Coordinates", "offset_x", 12},
		{"Coordinates", "offset_y", 12},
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

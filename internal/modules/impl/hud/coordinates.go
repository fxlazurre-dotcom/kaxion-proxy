package hud

import (
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// Coordinates draws the local player's position (and optionally rotation) in
// the bottom-left corner of the overlay.
type Coordinates struct{}

func (*Coordinates) Name() string     { return "Coordinates" }
func (*Coordinates) Category() string { return "HUD" }
func (*Coordinates) Description() string {
	return "Overlay coordinates: XYZ position in the bottom-left corner, optionally with Yaw/Pitch (Show Rotation). Color picks the accent bar, Font Size the text size, Offset X/Y the distance from the bottom-left corner of the screen. Active only while the overlay is enabled (/test-clickgui on)."
}
func (*Coordinates) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "show_rotation", Label: "Show Rotation", Type: modules.TypeBool, Default: true},
		{Key: "color", Label: "Color", Type: modules.TypeEnum, Default: "Accent", Options: []string{"Accent", "White", "Green", "Aqua", "Yellow"}},
		{Key: "font_size", Label: "Font Size", Type: modules.TypeInt, Default: 14, Min: 8, Max: 24, Step: 1},
		{Key: "offset_x", Label: "Offset X", Type: modules.TypeInt, Default: 12, Min: 0, Max: 4000, Step: 1},
		{Key: "offset_y", Label: "Offset Y", Type: modules.TypeInt, Default: 12, Min: 0, Max: 4000, Step: 1},
	}
}
func (*Coordinates) Handle(modules.Env, modules.Direction, packet.Packet, modules.Values) ([]packet.Packet, modules.Verdict) {
	return nil, modules.Pass
}

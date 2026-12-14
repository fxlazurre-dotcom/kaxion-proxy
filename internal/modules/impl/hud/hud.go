// Package hud contains the HUD module that feeds the external overlay
// (watermark, enabled-module list and coordinates).
package hud

import (
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// Register adds the HUD module to m.
func Register(m *modules.Manager) {
	m.Register(&HUD{}, false)
}

// HUD carries the settings for the overlay HUD: a watermark in the top-left
// corner, the list of enabled modules (ArrayList) in the top-right corner and
// the player's coordinates. Drawing is done by the Windows overlay.
type HUD struct{}

func (*HUD) Name() string     { return "HUD" }
func (*HUD) Category() string { return "HUD" }
func (*HUD) Description() string {
	return "Overlay HUD: watermark with the client name in the top-left corner, the list of enabled modules in the top-right corner and your coordinates. Only active while the overlay is enabled (/test-clickgui on) and you are in a game session."
}
func (*HUD) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "watermark", Label: "Watermark", Type: modules.TypeBool, Default: true},
		{Key: "watermark_text", Label: "Watermark Text", Type: modules.TypeString, Default: "kaxiom"},
		{Key: "array_list", Label: "Module List", Type: modules.TypeBool, Default: true},
		{Key: "coords", Label: "Coordinates", Type: modules.TypeBool, Default: true},
		{Key: "color", Label: "Color", Type: modules.TypeEnum, Default: "Accent", Options: []string{"Accent", "White", "Green", "Aqua"}},
	}
}
func (*HUD) Handle(modules.Env, modules.Direction, packet.Packet, modules.Values) ([]packet.Packet, modules.Verdict) {
	return nil, modules.Pass
}

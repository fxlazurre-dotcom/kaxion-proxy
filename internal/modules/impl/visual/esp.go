package visual

import (
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
	"kaxiom/internal/modules"
)

// RegisterOverlay adds the modules that only feed the external overlay (ESP,
// NameTags) to m. They do not modify packets.
func RegisterOverlay(m *modules.Manager) {
	m.Register(&ESP{}, false)
	m.Register(&NameTags{}, false)
}

// ESP draws a 2D box (or corner brackets) around every player visible in the
// field of view. The drawing itself is done by the Windows overlay; the module
// only carries the settings.
type ESP struct{}

func (*ESP) Name() string     { return "ESP" }
func (*ESP) Category() string { return "Visual" }
func (*ESP) Description() string {
	return "Overlay ESP: draws a box or corner brackets around other players, optionally with their name and distance. Only active while the overlay is enabled (/test-clickgui on) and you are in a game session."
}
func (*ESP) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "mode", Label: "Mode", Type: modules.TypeEnum, Default: "Box", Options: []string{"Box", "Corners"}},
		{Key: "color", Label: "Color", Type: modules.TypeEnum, Default: "Accent", Options: []string{"Accent", "Red", "Green", "Aqua", "White", "Yellow"}},
		{Key: "fov", Label: "FOV", Type: modules.TypeFloat, Default: 60, Min: 40, Max: 110, Step: 1},
		{Key: "max_distance", Label: "Max Distance", Type: modules.TypeFloat, Default: 60, Min: 10, Max: 200, Step: 5},
		{Key: "line_width", Label: "Line Width", Type: modules.TypeInt, Default: 2, Min: 1, Max: 6, Step: 1},
		{Key: "fill", Label: "Fill", Type: modules.TypeBool, Default: false},
		{Key: "show_name", Label: "Show Name", Type: modules.TypeBool, Default: true},
		{Key: "show_distance", Label: "Show Distance", Type: modules.TypeBool, Default: true},
	}
}
func (*ESP) Handle(modules.Env, modules.Direction, packet.Packet, modules.Values) ([]packet.Packet, modules.Verdict) {
	return nil, modules.Pass
}

// NameTags draws the name of every player above their head in the overlay
// (with distance and a dark background plate), like the in-game name tags but
// with a configurable size.
type NameTags struct{}

func (*NameTags) Name() string     { return "NameTags" }
func (*NameTags) Category() string { return "Visual" }
func (*NameTags) Description() string {
	return "Overlay name tags: draws every player's name above their head with a dark plate, optional distance in metres. Size is a percentage (100 = 14 px). Only active while the overlay is enabled (/test-clickgui on)."
}
func (*NameTags) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "scale", Label: "Scale (%)", Type: modules.TypeInt, Default: 100, Min: 50, Max: 250, Step: 10},
		{Key: "color", Label: "Color", Type: modules.TypeEnum, Default: "White", Options: []string{"White", "Accent", "Green", "Aqua", "Yellow"}},
		{Key: "show_distance", Label: "Show Distance", Type: modules.TypeBool, Default: true},
		{Key: "background", Label: "Background", Type: modules.TypeBool, Default: true},
		{Key: "max_distance", Label: "Max Distance", Type: modules.TypeFloat, Default: 60, Min: 10, Max: 200, Step: 5},
	}
}
func (*NameTags) Handle(modules.Env, modules.Direction, packet.Packet, modules.Values) ([]packet.Packet, modules.Verdict) {
	return nil, modules.Pass
}

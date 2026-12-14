package visual

import (
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// RegisterOverlay adds the overlay-only visual modules (ESP) to m. ESP does
// not modify packets; the Windows overlay draws it from the tracked world.
func RegisterOverlay(m *modules.Manager) {
	m.Register(&ESP{}, false)
}

// ESP draws corner-bracket style boxes, tracers, movement prediction and name tags
// around tracked entities. The drawing itself is done by the Windows overlay;
// the module only carries the settings.
type ESP struct{}

func (*ESP) Name() string     { return "ESP" }
func (*ESP) Category() string { return "Visual" }
func (*ESP) Description() string {
	return "Overlay ESP (classic style): projects the full 3D box of other players (or all entities with All Objects) using the vertical FOV from the FOV setting (set it to your in-game FOV, default 60). Modes: None, Brackets (fill + dark outline + soft stroke + bright corner brackets), RoundBox (filled rounded box), Glow (glow + fill). Tracers draw a line from Top/Center/Bottom screen anchor to the box, Move Prediction draws the next-tick position line and circle, Name Tags show player names above the box with Name Tag Size. Rainbow cycles the colour, Color is #RRGGBB. Active only while the overlay is enabled (/test-clickgui on)."
}
func (*ESP) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "mode", Label: "Mode", Type: modules.TypeEnum, Default: "Brackets", Options: []string{"None", "Brackets", "RoundBox", "Glow"}},
		{Key: "tracers", Label: "Tracers", Type: modules.TypeBool, Default: false},
		{Key: "tracer_position", Label: "Tracer Position", Type: modules.TypeEnum, Default: "Bottom", Options: []string{"Top", "Center", "Bottom"}},
		{Key: "fov", Label: "FOV", Type: modules.TypeFloat, Default: 60.0, Min: 40, Max: 110, Step: 1},
		{Key: "stroke_width", Label: "Stroke Width", Type: modules.TypeFloat, Default: 2.0, Min: 1, Max: 10, Step: 0.5},
		{Key: "rainbow", Label: "Rainbow", Type: modules.TypeBool, Default: false},
		{Key: "color", Label: "Color (hex)", Type: modules.TypeString, Default: "#3D9ADC"},
		{Key: "all_objects", Label: "All Objects", Type: modules.TypeBool, Default: false},
		{Key: "hide_in_ui", Label: "Hide In UI", Type: modules.TypeBool, Default: true},
		{Key: "move_prediction", Label: "Move Prediction", Type: modules.TypeBool, Default: false},
		{Key: "name_tags", Label: "Name Tags", Type: modules.TypeBool, Default: true},
		{Key: "name_tag_size", Label: "Name Tag Size", Type: modules.TypeInt, Default: 13, Min: 8, Max: 28, Step: 1},
	}
}
func (*ESP) Handle(modules.Env, modules.Direction, packet.Packet, modules.Values) ([]packet.Packet, modules.Verdict) {
	return nil, modules.Pass
}

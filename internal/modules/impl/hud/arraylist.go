package hud

import (
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// ArrayList draws the list of enabled modules on the overlay in the classic
// ArrayList style, with sorting, anchoring, animation, background, per-side
// borders and rainbow/custom accent colour.
type ArrayList struct{}

func (*ArrayList) Name() string     { return "ArrayList" }
func (*ArrayList) Category() string { return "HUD" }
func (*ArrayList) Description() string {
	return "Overlay ArrayList (classic style): lists every enabled module except itself. Sort Mode Length/Alphabetical/Category; Position Top Right/Top Left/Bottom Right/Bottom Left/Custom (Custom X/Y are the margins, or the top-left corner in Custom mode). Animations slide rows in over Animation Speed ms. Text uses Font Style and Font Size, Spacing is the gap between rows. Color Mode Rainbow cycles the border colour (Rainbow Speed), Custom uses Custom Color, Hue uses the fixed Hue (0..1). Background, Background Color (#AARRGGBB), Show Border and Border Top/Bottom/Left/Right control the row plate and accent border. Active only while the overlay is enabled (/test-clickgui on)."
}
func (*ArrayList) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "sort_mode", Label: "Sort Mode", Type: modules.TypeEnum, Default: "Length", Options: []string{"Length", "Alphabetical", "Category"}},
		{Key: "position", Label: "Position", Type: modules.TypeEnum, Default: "Top Right", Options: []string{"Top Right", "Top Left", "Bottom Right", "Bottom Left", "Custom"}},
		{Key: "custom_x", Label: "Custom X", Type: modules.TypeInt, Default: 20, Min: 0, Max: 4000, Step: 1},
		{Key: "custom_y", Label: "Custom Y", Type: modules.TypeInt, Default: 20, Min: 0, Max: 4000, Step: 1},
		{Key: "animations", Label: "Animations", Type: modules.TypeBool, Default: true},
		{Key: "animation_speed", Label: "Animation Speed (ms)", Type: modules.TypeInt, Default: 300, Min: 100, Max: 2000, Step: 10},
		{Key: "font_style", Label: "Font Style", Type: modules.TypeEnum, Default: "Bold", Options: []string{"Bold", "Regular", "Italic", "Bold Italic"}},
		{Key: "font_size", Label: "Font Size", Type: modules.TypeInt, Default: 14, Min: 8, Max: 24, Step: 1},
		{Key: "spacing", Label: "Spacing", Type: modules.TypeInt, Default: 2, Min: 0, Max: 10, Step: 1},
		{Key: "color_mode", Label: "Color Mode", Type: modules.TypeEnum, Default: "Rainbow", Options: []string{"Rainbow", "Custom", "Hue"}},
		{Key: "rainbow_speed", Label: "Rainbow Speed", Type: modules.TypeFloat, Default: 1.0, Min: 0.1, Max: 5, Step: 0.1},
		{Key: "hue", Label: "Hue (0..1)", Type: modules.TypeFloat, Default: 0.5, Min: 0, Max: 1, Step: 0.01},
		{Key: "custom_color", Label: "Custom Color (hex)", Type: modules.TypeString, Default: "#6200EE"},
		{Key: "show_background", Label: "Show Background", Type: modules.TypeBool, Default: true},
		{Key: "background_color", Label: "Background Color (hex)", Type: modules.TypeString, Default: "#B2000000"},
		{Key: "show_border", Label: "Show Border", Type: modules.TypeBool, Default: true},
		{Key: "border_top", Label: "Border Top", Type: modules.TypeBool, Default: false},
		{Key: "border_bottom", Label: "Border Bottom", Type: modules.TypeBool, Default: false},
		{Key: "border_left", Label: "Border Left", Type: modules.TypeBool, Default: true},
		{Key: "border_right", Label: "Border Right", Type: modules.TypeBool, Default: false},
	}
}
func (*ArrayList) Handle(modules.Env, modules.Direction, packet.Packet, modules.Values) ([]packet.Packet, modules.Verdict) {
	return nil, modules.Pass
}

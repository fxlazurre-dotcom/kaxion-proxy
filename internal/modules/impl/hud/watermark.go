package hud

import (
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// Watermark draws the client name and version on the overlay at a configurable
// position, with the classic watermark settings: colour mode, rainbow speed,
// custom colour, font style, font size and position.
type Watermark struct{}

func (*Watermark) Name() string     { return "Watermark" }
func (*Watermark) Category() string { return "HUD" }
func (*Watermark) Description() string {
	return "Overlay watermark (classic style): draws \"kaxiom v0.1.0\" at Pos X / Pos Y. Color Mode Gradient renders an animated rainbow gradient (speed = Rainbow Speed), Custom uses the hex Custom Color. Font Style (Bold/Regular/Italic/Bold Italic) and Font Size control the text. Active only while the overlay is enabled (/test-clickgui on)."
}
func (*Watermark) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "color_mode", Label: "Color Mode", Type: modules.TypeEnum, Default: "Gradient", Options: []string{"Gradient", "Custom"}},
		{Key: "rainbow_speed", Label: "Rainbow Speed", Type: modules.TypeFloat, Default: 1.0, Min: 0.1, Max: 5, Step: 0.1},
		{Key: "custom_color", Label: "Custom Color (hex)", Type: modules.TypeString, Default: "#D97757"},
		{Key: "font_style", Label: "Font Style", Type: modules.TypeEnum, Default: "Bold", Options: []string{"Bold", "Regular", "Italic", "Bold Italic"}},
		{Key: "font_size", Label: "Font Size", Type: modules.TypeInt, Default: 14, Min: 8, Max: 48, Step: 1},
		{Key: "pos_x", Label: "Pos X", Type: modules.TypeInt, Default: 20, Min: 0, Max: 4000, Step: 1},
		{Key: "pos_y", Label: "Pos Y", Type: modules.TypeInt, Default: 20, Min: 0, Max: 4000, Step: 1},
	}
}
func (*Watermark) Handle(modules.Env, modules.Direction, packet.Packet, modules.Values) ([]packet.Packet, modules.Verdict) {
	return nil, modules.Pass
}

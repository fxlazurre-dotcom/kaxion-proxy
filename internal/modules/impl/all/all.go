// Package all registers every module implementation kaxiom ships with.
package all

import (
	"kaxiom/internal/modules"
	"kaxiom/internal/modules/impl/chat"
	"kaxiom/internal/modules/impl/combat"
	"kaxiom/internal/modules/impl/debug"
	"kaxiom/internal/modules/impl/hud"
	"kaxiom/internal/modules/impl/misc"
	"kaxiom/internal/modules/impl/motion"
	"kaxiom/internal/modules/impl/visual"
)

// Register adds all built-in modules to m. Registration order is the order of
// the module pipeline for every packet.
func Register(m *modules.Manager) {
	debug.Register(m)         // Packet Logger
	chat.Register(m)          // ChatBypass, ChatSuffix
	misc.Register(m)          // Auto Respawn, Disabler, FastBreak, Animator, DeviceSpoofer
	hud.Register(m)           // Watermark, ArrayList, Coordinates (overlay HUD elements)
	visual.Register(m)        // SetTime, AntiBadEffects, FakeXP, WeatherChanger
	visual.RegisterOverlay(m) // ESP (classic style overlay ESP with name tags)
	motion.Register(m)        // Speed, AirJump, ClickTP
	combat.Register(m)        // Velocity, AimAssist
}

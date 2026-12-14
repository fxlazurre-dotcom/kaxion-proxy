// Package misc contains general purpose modules (Auto Respawn, Disabler,
// FastBreak, Animator).
package misc

import (
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// Register adds the misc modules to m.
func Register(m *modules.Manager) {
	m.Register(&AutoRespawn{}, false)
	m.Register(&Disabler{}, false)
	m.Register(&FastBreak{}, false)
	m.Register(&Animator{}, false)
	RegisterDeviceSpoofer(m)
}

// AutoRespawn answers the server's "ready to respawn" request automatically.
type AutoRespawn struct{}

func (*AutoRespawn) Name() string                { return "Auto Respawn" }
func (*AutoRespawn) Category() string            { return "Misc" }
func (*AutoRespawn) Settings() []modules.Setting { return nil }
func (*AutoRespawn) Description() string {
	return "Immediately confirms respawning when the server offers it, skipping the death screen."
}

func (*AutoRespawn) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, _ modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir != modules.Clientbound {
		return nil, modules.Pass
	}
	r, ok := pk.(*packet.Respawn)
	if !ok || r.State != packet.RespawnStateReadyToSpawn {
		return nil, modules.Pass
	}
	if err := env.SendToServer(&packet.Respawn{
		Position:        r.Position,
		State:           packet.RespawnStateClientReadyToSpawn,
		EntityRuntimeID: r.EntityRuntimeID,
	}); err != nil {
		env.Logf("error", "auto respawn: send to server: %v", err)
	} else {
		env.Logf("info", "auto respawn: confirmed respawn for %s", env.PlayerName())
	}
	return nil, modules.Pass
}

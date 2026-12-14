// Package debug contains debugging modules.
package debug

import (
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
	"kaxiom/internal/modules"
)

// Register adds the debug modules to m.
func Register(m *modules.Manager) {
	m.Register(&PacketLogger{}, false)
}

// PacketLogger logs packets flowing through the relay. Extremely chatty movement
// and chunk packets are skipped so the log stays readable.
type PacketLogger struct{}

func (*PacketLogger) Name() string                { return "Packet Logger" }
func (*PacketLogger) Category() string            { return "Debug" }
func (*PacketLogger) Settings() []modules.Setting { return nil }
func (*PacketLogger) Description() string {
	return "Logs packets passing through the relay with a short summary. Skips movement and chunk streaming packets."
}

func (*PacketLogger) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, _ modules.Values) ([]packet.Packet, modules.Verdict) {
	switch pk.(type) {
	case *packet.PlayerAuthInput, *packet.MovePlayer, *packet.LevelChunk,
		*packet.NetworkChunkPublisherUpdate, *packet.InventoryTransaction,
		*packet.PlayerLocation, *packet.RequestChunkRadius:
		return nil, modules.Pass
	}
	env.Logf("debug", "%s %s", dir, modules.Describe(pk))
	return nil, modules.Pass
}

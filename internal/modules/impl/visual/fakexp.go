package visual

import (
	"sync"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// actorEventPlayerAddXPLevels is the wire ID of the PLAYER_ADD_XP_LEVELS actor
// event (same numeric value as packet.ActorEventAddPlayerLevels).
const actorEventPlayerAddXPLevels = 34

// FakeXP periodically sends the client a PLAYER_ADD_XP_LEVELS actor event so
// the experience level animation plays (client-side only).
type FakeXP struct {
	mu   sync.Mutex
	last time.Time
}

func (*FakeXP) Name() string     { return "FakeXP" }
func (*FakeXP) Category() string { return "Visual" }
func (*FakeXP) Description() string {
	return "Shows fake XP level-up pickups: every Interval milliseconds the client gets a PLAYER_ADD_XP_LEVELS event for the configured number of levels. Client-side visual only."
}
func (*FakeXP) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "interval", Label: "Interval (ms)", Type: modules.TypeInt, Default: 1000, Min: 100, Max: 10000, Step: 100},
		{Key: "levels", Label: "Levels", Type: modules.TypeInt, Default: 1, Min: 1, Max: 100, Step: 1},
	}
}

func (f *FakeXP) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir != modules.Serverbound {
		return nil, modules.Pass
	}
	if _, ok := pk.(*packet.PlayerAuthInput); !ok {
		return nil, modules.Pass
	}
	interval := time.Duration(vals.Int("interval", 1000)) * time.Millisecond
	if interval <= 0 {
		interval = time.Second
	}
	f.mu.Lock()
	if !f.last.IsZero() && time.Since(f.last) < interval {
		f.mu.Unlock()
		return nil, modules.Pass
	}
	f.last = time.Now()
	f.mu.Unlock()
	_ = env.SendToClient(&packet.ActorEvent{
		EntityRuntimeID: env.LocalRuntimeID(),
		EventType:       actorEventPlayerAddXPLevels,
		EventData:       int32(vals.Int("levels", 1)),
	})
	return nil, modules.Pass
}

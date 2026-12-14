package misc

import (
	"sync"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// FastBreak keeps a client-side Haste effect applied (re-sent every 20 ticks)
// so blocks break faster on the client.
type FastBreak struct {
	mu         sync.Mutex
	lastTick   uint64
	hasLastRun bool
}

func (*FastBreak) Name() string     { return "FastBreak" }
func (*FastBreak) Category() string { return "Misc" }
func (*FastBreak) Description() string {
	return "Applies a client-side Haste effect (level sets the amplifier, 5 = Haste IV, duration 420 ticks) and refreshes it every 20 ticks, so blocks break faster on your client. The effect expires by itself after the module is turned off."
}
func (*FastBreak) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "level", Label: "Level", Type: modules.TypeInt, Default: 5, Min: 1, Max: 50, Step: 1},
	}
}

func (f *FastBreak) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir != modules.Serverbound {
		return nil, modules.Pass
	}
	if _, ok := pk.(*packet.PlayerAuthInput); !ok {
		return nil, modules.Pass
	}
	tick := env.Local().Tick()
	f.mu.Lock()
	if f.hasLastRun && f.lastTick == tick {
		f.mu.Unlock()
		return nil, modules.Pass
	}
	f.lastTick = tick
	f.hasLastRun = true
	f.mu.Unlock()
	if tick%20 != 0 {
		return nil, modules.Pass
	}
	level := vals.Int("level", 5)
	amplifier := int32(level - 1)
	if amplifier < 0 {
		amplifier = 0
	}
	if err := env.SendToClient(&packet.MobEffect{
		EntityRuntimeID: env.LocalRuntimeID(),
		Operation:       packet.MobEffectAdd,
		EffectType:      packet.EffectHaste,
		Amplifier:       amplifier,
		Particles:       false,
		Duration:        420,
		Tick:            tick,
	}); err != nil {
		env.Logf("error", "fastbreak: send haste: %v", err)
	}
	return nil, modules.Pass
}

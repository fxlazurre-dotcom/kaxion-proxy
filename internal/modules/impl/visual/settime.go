// Package visual contains client-side visual modules (SetTime, AntiBadEffects,
// FakeXP, WeatherChanger).
package visual

import (
	"sync"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// Register adds the visual modules to m.
func Register(m *modules.Manager) {
	m.Register(&SetTime{}, false)
	m.AddAlias("timechanger", "SetTime")
	m.Register(&AntiBadEffects{}, false)
	m.Register(&FakeXP{}, false)
	m.Register(&WeatherChanger{}, false)
}

// ---------------------------------------------------------------------------
// SetTime (configurable time changer)
// ---------------------------------------------------------------------------

// SetTime forces a client-side time of day. Server SetTime packets are
// rewritten to the configured value, and the configured time is pushed to the
// client as soon as the module is enabled or the value changes (the value is
// re-sent on PlayerAuthInput, throttled).
type SetTime struct {
	mu       sync.Mutex
	hasSent  bool
	lastVal  int
	lastSent time.Time
}

func (*SetTime) Name() string     { return "SetTime" }
func (*SetTime) Category() string { return "Visual" }
func (*SetTime) Description() string {
	return "Client-side time of day: server SetTime packets are replaced with the configured value and re-sent to the client. 0 = sunrise, 6000 = noon, 13000 = sunset, 18000 = midnight. Client-side only."
}
func (*SetTime) Settings() []modules.Setting {
	return []modules.Setting{{
		Key: "time", Label: "Time (ticks)", Type: modules.TypeInt, Default: 6000, Min: 0, Max: 24000, Step: 1,
	}}
}

// setTimeKeepAlive is how often the configured time is pushed again even if
// nothing changed, in case the client's local clock drifted.
const setTimeKeepAlive = 3 * time.Second

func (m *SetTime) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	want := int32(vals.Int("time", 6000))

	switch p := pk.(type) {
	case *packet.SetTime:
		// Only rewrite server → client time updates.
		if dir != modules.Clientbound {
			return nil, modules.Pass
		}
		m.noteSent(want)
		if p.Time == want {
			return nil, modules.Pass
		}
		return []packet.Packet{&packet.SetTime{Time: want}}, modules.Replace

	case *packet.PlayerAuthInput:
		// PlayerAuthInput arrives ~20 times per second; use it as a tick source
		// to push the configured time right after enabling or changing it.
		if dir != modules.Serverbound {
			return nil, modules.Pass
		}
		if m.shouldInject(want) {
			m.noteSent(want)
			if err := env.SendToClient(&packet.SetTime{Time: want}); err != nil {
				env.Logf("error", "settime: send to client: %v", err)
			} else {
				env.Logf("info", "settime: client time set to %d for %s", want, env.PlayerName())
			}
		}
		return nil, modules.Pass
	}
	return nil, modules.Pass
}

func (m *SetTime) shouldInject(want int32) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.hasSent || m.lastVal != int(want) || time.Since(m.lastSent) > setTimeKeepAlive
}

func (m *SetTime) noteSent(want int32) {
	m.mu.Lock()
	m.hasSent = true
	m.lastVal = int(want)
	m.lastSent = time.Now()
	m.mu.Unlock()
}

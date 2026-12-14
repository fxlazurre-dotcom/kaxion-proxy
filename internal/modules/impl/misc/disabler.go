package misc

import (
	"sync"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

const disablerLifeboatJumpPhasePackets = 11

// Disabler desynchronises movement packets for specific servers.
//
//	CubeCraft: every PlayerAuthInput is swallowed and replaced with a
//	           NetworkStackLatency packet (timestamp = tick * 1e6), so the server
//	           stops seeing movement. Auto Retoggle briefly turns the module off
//	           and on again every Retoggle Delay seconds.
//	Lifeboat:  spoofs jump input flags and gradually lowers Y on the outgoing
//	           PlayerAuthInput unless the player stands still on the ground.
type Disabler struct {
	mu           sync.Mutex
	counter      int
	lastMode     string
	lastRetoggle time.Time
}

func (*Disabler) Name() string     { return "Disabler" }
func (*Disabler) Category() string { return "Misc" }
func (*Disabler) Description() string {
	return "Desyncs movement for a specific server. CubeCraft: PlayerAuthInput is replaced with a NetworkStackLatency packet (auto-retoggle briefly disables the module every Retoggle Delay). Lifeboat: outgoing PlayerAuthInput gets jump flags and a lowering Y offset while moving. Server-specific, expect to be kicked if it does not apply."
}
func (*Disabler) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "mode", Label: "Mode", Type: modules.TypeEnum, Default: "CubeCraft", Options: []string{"CubeCraft", "Lifeboat"}},
		{Key: "auto_retoggle", Label: "Auto Retoggle", Type: modules.TypeBool, Default: false},
		{Key: "retoggle_delay", Label: "Retoggle Delay (s)", Type: modules.TypeInt, Default: 1, Min: 1, Max: 120, Step: 1},
	}
}

func (d *Disabler) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	mode := vals.String("mode", "CubeCraft")

	d.mu.Lock()
	if d.lastMode != mode {
		d.lastMode = mode
		d.counter = 0
	}
	d.mu.Unlock()

	if dir != modules.Serverbound {
		return nil, modules.Pass
	}
	auth, ok := pk.(*packet.PlayerAuthInput)
	if !ok {
		return nil, modules.Pass
	}
	if mode == "Lifeboat" {
		return d.handleLifeboat(env, auth)
	}
	return d.handleCubeCraft(env, auth, vals)
}

func (d *Disabler) handleCubeCraft(env modules.Env, auth *packet.PlayerAuthInput, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	// The PlayerAuthInput is dropped and replaced by a latency packet that the
	// server treats as an acknowledgement, so it never sees the movement.
	latency := &packet.NetworkStackLatency{
		Timestamp:     int64(auth.Tick) * 1000000,
		NeedsResponse: true,
	}
	if err := env.SendToServer(latency); err != nil {
		env.Logf("error", "disabler: send latency: %v", err)
	}

	// Auto retoggle: every Retoggle Delay seconds flip the module off for a
	// moment and back on.
	if vals.Bool("auto_retoggle", false) {
		delay := time.Duration(vals.Int("retoggle_delay", 1)) * time.Second
		if delay < time.Second {
			delay = time.Second
		}
		d.mu.Lock()
		due := d.lastRetoggle.IsZero() || time.Since(d.lastRetoggle) >= delay
		if due {
			d.lastRetoggle = time.Now()
		}
		d.mu.Unlock()
		if due {
			env.Logf("debug", "disabler: auto retoggle (CubeCraft mode)")
			env.SetModuleEnabled("Disabler", false)
			time.AfterFunc(150*time.Millisecond, func() { env.SetModuleEnabled("Disabler", true) })
		}
	}
	return nil, modules.Drop
}

func (d *Disabler) handleLifeboat(env modules.Env, auth *packet.PlayerAuthInput) ([]packet.Packet, modules.Verdict) {
	d.mu.Lock()
	defer d.mu.Unlock()

	localPos, _ := env.Local().Position()
	pos := auth.Position
	matchesPlayerPosition := pos[0] == localPos[0] && pos[1] == localPos[1] && pos[2] == localPos[2]
	onGround := auth.InputData.Load(packet.InputFlagVerticalCollision) && auth.Delta.Y() <= 0
	if matchesPlayerPosition && onGround {
		return nil, modules.Pass
	}

	flags := auth.InputData
	flags = modules.WithInputFlag(flags, packet.InputFlagJumping, true)
	flags = modules.WithInputFlag(flags, packet.InputFlagWantUp, true)
	flags = modules.WithInputFlag(flags, packet.InputFlagJumpDown, true)
	if d.counter >= disablerLifeboatJumpPhasePackets {
		flags = modules.WithInputFlag(flags, packet.InputFlagStartJumping, false)
		d.counter = 0
	} else {
		flags = modules.WithInputFlag(flags, packet.InputFlagStartJumping, true)
		d.counter++
	}
	cp := *auth
	cp.InputData = flags
	if d.counter != 0 {
		cp.Position[1] = pos[1] - float32(d.counter)/float32(disablerLifeboatJumpPhasePackets)
	}
	return []packet.Packet{&cp}, modules.Replace
}

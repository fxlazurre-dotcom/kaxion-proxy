// Package combat contains combat-related modules (Velocity, AimAssist).
package combat

import (
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// Register adds the combat modules to m.
func Register(m *modules.Manager) {
	m.Register(&Velocity{}, false)
	m.AddAlias("antiknockback", "Velocity")
	m.Register(&AimAssist{}, false)
}

// Velocity is knockback control for SetActorMotion packets that target the
// local player. Cancel drops the knockback motion completely, Simple scales it
// by the horizontal/vertical multipliers, Threshold only drops a motion whose
// speed is more than Threshold above the previous one (knockback burst).
type Velocity struct {
	mu         sync.Mutex
	lastMotion mgl32.Vec3
}

func (*Velocity) Name() string     { return "Velocity" }
func (*Velocity) Category() string { return "Combat" }
func (*Velocity) Description() string {
	return "Knockback control for motion packets that target you. Cancel: ignore knockback. Simple: scale it by Horizontal/Vertical. Threshold: ignore only motion that raises your speed by more than the threshold over the previous one."
}
func (*Velocity) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "mode", Label: "Mode", Type: modules.TypeEnum, Default: "Cancel", Options: []string{"Cancel", "Simple", "Threshold"}},
		{Key: "horizontal", Label: "Horizontal", Type: modules.TypeFloat, Default: 0, Min: 0, Max: 1, Step: 0.05},
		{Key: "vertical", Label: "Vertical", Type: modules.TypeFloat, Default: 0, Min: 0, Max: 1, Step: 0.05},
		{Key: "threshold", Label: "Threshold", Type: modules.TypeFloat, Default: 0.1, Min: 0, Max: 2, Step: 0.01},
	}
}

func (v *Velocity) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	mode := vals.String("mode", "Cancel")

	if dir == modules.Serverbound {
		// Threshold mode: touching the ground resets the reference motion.
		if mode == "Threshold" {
			if p, ok := pk.(*packet.PlayerAuthInput); ok && p.Delta.Y() > -0.01 {
				v.mu.Lock()
				v.lastMotion = mgl32.Vec3{}
				v.mu.Unlock()
			}
		}
		return nil, modules.Pass
	}

	motion, ok := pk.(*packet.SetActorMotion)
	if !ok || motion.EntityRuntimeID != env.LocalRuntimeID() || env.LocalRuntimeID() == 0 {
		return nil, modules.Pass
	}
	switch mode {
	case "Simple":
		h := float32(vals.Float("horizontal", 0))
		vert := float32(vals.Float("vertical", 0))
		scaled := mgl32.Vec3{motion.Velocity[0] * h, motion.Velocity[1] * vert, motion.Velocity[2] * h}
		return []packet.Packet{&packet.SetActorMotion{
			EntityRuntimeID: motion.EntityRuntimeID,
			Velocity:        scaled,
			Tick:            motion.Tick,
		}}, modules.Replace

	case "Threshold":
		threshold := float32(vals.Float("threshold", 0.1))
		v.mu.Lock()
		defer v.mu.Unlock()
		delta := float32(motion.Velocity.Len()) - float32(v.lastMotion.Len())
		if delta > threshold {
			return nil, modules.Drop
		}
		v.lastMotion = motion.Velocity
		return nil, modules.Pass

	default: // Cancel
		return nil, modules.Drop
	}
}

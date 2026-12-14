package motion

import (
	"math"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// AirJump lets the player jump again in mid-air. While the jump input flag is
// held, the first tick injects an upward motion (0.42, or the current delta.Y
// while already jumping) and boosts the horizontal speed by the multiplier;
// following ticks keep the motion going.
type AirJump struct {
	mu                 sync.Mutex
	wasJumpingLastTick bool
}

func (*AirJump) Name() string     { return "AirJump" }
func (*AirJump) Category() string { return "Motion" }
func (*AirJump) Description() string {
	return "Jump again while in mid-air: while the jump input is held, injects upward motion (0.42, or delta.Y when already jumping) and scales horizontal speed. Multiplier applies on the first jump tick."
}
func (*AirJump) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "speed_multiplier", Label: "Speed Multiplier", Type: modules.TypeFloat, Default: 1, Min: 0.1, Max: 5, Step: 0.05},
	}
}

func (a *AirJump) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir != modules.Serverbound {
		return nil, modules.Pass
	}
	p, ok := pk.(*packet.PlayerAuthInput)
	if !ok {
		return nil, modules.Pass
	}
	jumping := p.InputData.Load(packet.InputFlagJumping)

	a.mu.Lock()
	if !jumping {
		a.wasJumpingLastTick = false
		a.mu.Unlock()
		return nil, modules.Pass
	}
	wasJumping := a.wasJumpingLastTick
	a.wasJumpingLastTick = true
	a.mu.Unlock()

	local := env.Local()
	motion := local.Motion()
	pos, _ := local.Position()

	multiplier := float32(vals.Float("speed_multiplier", 1))
	localSpeed := float32(math.Hypot(float64(motion[0]), float64(motion[2])))
	deltaSpeed := float32(math.Hypot(float64(p.Delta[0]), float64(p.Delta[2])))
	horizontalSpeed := localSpeed
	if deltaSpeed > horizontalSpeed {
		horizontalSpeed = deltaSpeed
	}
	if !wasJumping {
		horizontalSpeed *= multiplier
	}
	y := float32(0.42)
	if wasJumping {
		y = p.Delta.Y()
	}
	mx, mz := flatMotion(p, horizontalSpeed, motion)
	pkt := &packet.SetActorMotion{
		EntityRuntimeID: env.LocalRuntimeID(),
		Velocity:        mgl32.Vec3{mx, y, mz},
	}
	if !wasJumping {
		yRemainder := math.Mod(float64(pos.Y()), 1.0)
		inAir := yRemainder > 0.001 || p.Delta.Y() < -0.07
		if inAir {
			_ = env.SendToClient(pkt)
		}
		_ = env.SendToServer(pkt)
	} else {
		_ = env.SendToClient(pkt)
	}
	return nil, modules.Pass
}

// flatMotion computes horizontal motion from the movement input and yaw; with
// no input (or no speed) the current client-side motion is kept.
func flatMotion(p *packet.PlayerAuthInput, speed float32, localMotion mgl32.Vec3) (x, z float32) {
	mx, my, src := modules.MoveInput(p)
	if src == "" || speed <= 0 {
		return localMotion[0], localMotion[2]
	}
	direction := float32(float64(p.Yaw)*math.Pi/180) + float32(math.Atan2(float64(-mx), float64(my)))
	return -float32(math.Sin(float64(direction))) * speed, float32(math.Cos(float64(direction))) * speed
}

package motion

import (
	"math"
	"sync"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// AirJump lets the player jump again in mid-air. While the jump input flag is
// held, the first tick injects an upward motion (0.42, or the current delta.Y
// while already jumping) and boosts the horizontal speed by the multiplier;
// following ticks keep the motion going.
//
// The base horizontal speed for the multiplier is capped by Max Base Speed and,
// while chaining jumps without touching the ground, by the base speed of the
// previous boost, so the boost can never compound (jump, jump, jump, …) and the
// speed stays at base × multiplier instead of growing every jump.
type AirJump struct {
	mu                 sync.Mutex
	wasJumpingLastTick bool

	// Speed bookkeeping for the "do not compound" rule.
	hasBoost      bool
	lastBoostTime time.Time
	lastBase      float32 // base horizontal speed of the previous boost
	lastBoosted   float32 // boosted speed of the previous boost (held-phase cap)
	logTicks      int
}

// airJumpBoostWindow is how long after a boost the player still counts as
// "in the same airtime" for the no-compound rule.
const airJumpBoostWindow = 2 * time.Second

func (*AirJump) Name() string     { return "AirJump" }
func (*AirJump) Category() string { return "Motion" }
func (*AirJump) Description() string {
	return "Jump again while in mid-air: while the jump input is held, injects upward motion (0.42, or delta.Y when already jumping) and scales horizontal speed by the Speed Multiplier on the first jump tick. Max Base Speed caps the base horizontal speed used for the multiplier (blocks/tick), and chained air-jumps reuse the previous base instead of the already boosted speed, so the speed never compounds over time."
}
func (*AirJump) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "speed_multiplier", Label: "Speed Multiplier", Type: modules.TypeFloat, Default: 1, Min: 0.1, Max: 5, Step: 0.05},
		{Key: "max_base_speed", Label: "Max Base Speed", Type: modules.TypeFloat, Default: 0.25, Min: 0.1, Max: 1.0, Step: 0.05},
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
		a.logTicks = 0
		a.mu.Unlock()
		return nil, modules.Pass
	}
	wasJumping := a.wasJumpingLastTick
	a.wasJumpingLastTick = true
	now := time.Now()

	local := env.Local()
	motion := local.Motion()
	pos, _ := local.Position()

	multiplier := float32(vals.Float("speed_multiplier", 1))
	if multiplier <= 0 {
		multiplier = 1
	}
	maxBase := float32(vals.Float("max_base_speed", 0.25))
	if maxBase < 0.05 {
		maxBase = 0.05
	}
	localSpeed := float32(math.Hypot(float64(motion[0]), float64(motion[2])))
	deltaSpeed := float32(math.Hypot(float64(p.Delta[0]), float64(p.Delta[2])))
	natural := localSpeed
	if deltaSpeed > natural {
		natural = deltaSpeed
	}
	onGround := p.InputData.Load(packet.InputFlagVerticalCollision) && p.Delta.Y() <= 0

	var base, horizontalSpeed float32
	if !wasJumping {
		// First tick of a jump: base = natural horizontal speed, capped.
		base = natural
		if base > maxBase {
			base = maxBase
		}
		// Chained air-jumps (still in the air shortly after the previous boost)
		// must not compound: reuse the previous base at most.
		if !onGround && a.hasBoost && now.Sub(a.lastBoostTime) < airJumpBoostWindow && base > a.lastBase {
			base = a.lastBase
		}
		horizontalSpeed = base * multiplier
		a.hasBoost = true
		a.lastBoostTime = now
		a.lastBase = base
		a.lastBoosted = horizontalSpeed
	} else {
		// Jump held: keep the boosted speed, but never let it grow. A larger
		// motion injected by another source (e.g. Speed) is respected as a cap.
		holdCap := a.lastBoosted
		if holdCap < a.lastBase*multiplier {
			holdCap = a.lastBase * multiplier
		}
		if localSpeed > holdCap {
			holdCap = localSpeed
		}
		base = natural
		horizontalSpeed = natural
		if horizontalSpeed > holdCap {
			horizontalSpeed = holdCap
		}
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

	a.logTicks++
	if a.logTicks <= 2 || a.logTicks%40 == 0 {
		env.Logf("debug", "airjump: local=%.3f delta=%.3f base=%.3f → speed=%.3f (held=%v ground=%v multiplier=%.2f)",
			localSpeed, deltaSpeed, base, horizontalSpeed, wasJumping, onGround, multiplier)
	}
	a.mu.Unlock()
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

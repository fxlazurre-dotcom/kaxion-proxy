// Package motion contains movement modules (Speed, AirJump, ClickTP).
package motion

import (
	"math"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// Register adds the motion modules to m.
func Register(m *modules.Manager) {
	m.Register(&Speed{}, false)
	m.Register(&AirJump{}, false)
	m.Register(&ClickTP{}, false)
}

// ---------------------------------------------------------------------------
// Speed
// ---------------------------------------------------------------------------

const (
	speedIdleConfirmTicks = 3
	speedMotionEpsilon    = 0.001
)

// Speed boosts the local player's client-side velocity by injecting
// SetActorMotion packets for the local entity, computed from the current
// PlayerAuthInput (movement input + yaw):
//
//	direction = yawRadians + atan2(-mx, my)
//	velocity  = (-sin(direction) * speed, vertical, cos(direction) * speed)
//
// Modes:
//
//	Simple: vertical = jump when on ground, otherwise the client's current delta.Y.
//	Motion: vertical = jump when on ground, otherwise delta.Y - 0.05; when input
//	        stops for 3 ticks, horizontal velocity is reset to 0.
type Speed struct {
	mu             sync.Mutex
	sprinting      bool
	idleInputTicks int
	hasLastSent    bool
	lastX          float32
	lastY          float32
	lastZ          float32
	moveLogTicks   int
}

func (*Speed) Name() string     { return "Speed" }
func (*Speed) Category() string { return "Motion" }
func (*Speed) Description() string {
	return "Boosts the local player's client-side motion while moving. Simple mode keeps vertical delta (jump value on ground); Motion mode adds downward motion and resets horizontal motion when input stops. Fake Sprint adds sprint input flags. May be flagged by anti-cheats."
}
func (*Speed) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "mode", Label: "Mode", Type: modules.TypeEnum, Default: "Simple", Options: []string{"Simple", "Motion"}},
		{Key: "speed", Label: "Speed", Type: modules.TypeFloat, Default: 0.1, Min: 0.05, Max: 1.0, Step: 0.01},
		{Key: "jump", Label: "Jump", Type: modules.TypeFloat, Default: 0.0, Min: -1.0, Max: 2.0, Step: 0.01},
		{Key: "fake_sprint", Label: "Fake Sprint", Type: modules.TypeBool, Default: true},
		{Key: "reset_motion", Label: "Reset Motion", Type: modules.TypeBool, Default: true},
	}
}

func (s *Speed) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir != modules.Serverbound {
		return nil, modules.Pass
	}
	p, ok := pk.(*packet.PlayerAuthInput)
	if !ok {
		return nil, modules.Pass
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Movement input: X = strafe right, Y = forward (analogue stick, or WASD flags).
	mx, my, src := modules.MoveInput(p)
	hasInput := src != ""
	if hasInput {
		s.idleInputTicks = 0
	} else if s.idleInputTicks < speedIdleConfirmTicks {
		s.idleInputTicks++
	}

	// Fake Sprint: start sprinting when input begins, stop when it ends.
	inputData := p.InputData
	flagsChanged := false
	if vals.Bool("fake_sprint", true) {
		if hasInput && !s.sprinting {
			inputData = modules.WithInputFlag(inputData, packet.InputFlagStartSprinting, true)
			s.sprinting = true
			flagsChanged = true
		} else if !hasInput && s.sprinting {
			inputData = modules.WithInputFlag(inputData, packet.InputFlagStopSprinting, true)
			s.sprinting = false
			flagsChanged = true
		}
	}

	mode := vals.String("mode", "Simple")
	speed := float32(vals.Float("speed", 0.1))
	jump := float32(vals.Float("jump", 0.0))

	if !hasInput {
		s.moveLogTicks = 0
		// Motion mode: once input has stopped for a few ticks, kill horizontal motion.
		if mode == "Motion" && vals.Bool("reset_motion", true) && s.idleInputTicks >= speedIdleConfirmTicks {
			s.sendMotionIfChanged(env, env.LocalRuntimeID(), 0, p.Delta.Y(), 0)
		}
		if flagsChanged {
			cp := *p
			cp.InputData = inputData
			return []packet.Packet{&cp}, modules.Replace
		}
		return nil, modules.Pass
	}

	direction := float32(float64(p.Yaw)*math.Pi/180) + float32(math.Atan2(float64(-mx), float64(my)))
	motionX := -float32(math.Sin(float64(direction))) * speed
	motionZ := float32(math.Cos(float64(direction))) * speed

	onGround := p.InputData.Load(packet.InputFlagVerticalCollision)
	var motionY float32
	if mode == "Motion" {
		if onGround {
			motionY = jump
		} else {
			motionY = p.Delta.Y() - 0.05
		}
	} else {
		if onGround {
			motionY = jump
		} else {
			motionY = p.Delta.Y()
		}
	}
	s.moveLogTicks++
	if s.moveLogTicks <= 2 || s.moveLogTicks%40 == 0 {
		env.Logf("debug", "speed: input=%s (%.2f,%.2f) yaw=%.1f deltaY=%.2f ground=%v mode=%s → motion=(%.3f,%.3f,%.3f)",
			src, mx, my, p.Yaw, p.Delta.Y(), onGround, mode, motionX, motionY, motionZ)
	}
	s.sendMotionIfChanged(env, env.LocalRuntimeID(), motionX, motionY, motionZ)

	if flagsChanged {
		cp := *p
		cp.InputData = inputData
		return []packet.Packet{&cp}, modules.Replace
	}
	return nil, modules.Pass
}

// sendMotionIfChanged sends SetActorMotion for the local entity, skipping
// duplicates within speedMotionEpsilon. Tick is left at 0 so the client applies
// the motion immediately.
func (s *Speed) sendMotionIfChanged(env modules.Env, runtimeID uint64, x, y, z float32) {
	if s.hasLastSent &&
		modules.Abs32(s.lastX-x) <= speedMotionEpsilon &&
		modules.Abs32(s.lastY-y) <= speedMotionEpsilon &&
		modules.Abs32(s.lastZ-z) <= speedMotionEpsilon {
		return
	}
	if err := env.SendToClient(&packet.SetActorMotion{
		EntityRuntimeID: runtimeID,
		Velocity:        mgl32.Vec3{x, y, z},
	}); err != nil {
		env.Logf("error", "speed: send motion: %v", err)
		return
	}
	s.hasLastSent = true
	s.lastX, s.lastY, s.lastZ = x, y, z
}

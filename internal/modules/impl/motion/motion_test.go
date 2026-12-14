package motion

import (
	"math"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
	"kaxiom/internal/modules/moduletest"
)

func approx(a, b float32) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 1e-4
}

func setup(t *testing.T, enabled string) (*modules.Manager, *moduletest.Env) {
	t.Helper()
	m := modules.NewManager()
	Register(m)
	if !m.SetEnabled(enabled, true) {
		t.Fatalf("no module %q", enabled)
	}
	return m, moduletest.New("Steve", 100)
}

// --- Speed helpers ----------------------------------------------------------

func speedInput(yaw float32, moveX, moveY float32, deltaY float32, onGround bool) *packet.PlayerAuthInput {
	return &packet.PlayerAuthInput{
		Yaw:                yaw,
		Delta:              mgl32.Vec3{0, deltaY, 0},
		AnalogueMoveVector: mgl32.Vec2{moveX, moveY},
		InputData:          moduletest.Flags(onGround),
		Tick:               123,
	}
}

// motionFrom returns the velocity of the last SetActorMotion sent to the client.
func motionFrom(t *testing.T, env *moduletest.Env) (x, y, z float32) {
	t.Helper()
	pkts := env.ClientPackets()
	if len(pkts) == 0 {
		t.Fatalf("no SetActorMotion was injected")
	}
	pk, ok := pkts[len(pkts)-1].(*packet.SetActorMotion)
	if !ok {
		t.Fatalf("last injected packet is %T, want *packet.SetActorMotion", pkts[len(pkts)-1])
	}
	if pk.EntityRuntimeID != env.RuntimeID() {
		t.Errorf("motion targets entity %d, want local runtime id %d", pk.EntityRuntimeID, env.RuntimeID())
	}
	return pk.Velocity[0], pk.Velocity[1], pk.Velocity[2]
}

func TestSpeedSimpleMode(t *testing.T) {
	m, env := setup(t, "Speed")

	// Yaw 0, analogue forward (0,1): direction = 0 → motion (0, jump, speed) on ground.
	out := m.Process(env, modules.Serverbound, speedInput(0, 0, 1, 0, true))
	if len(out) != 1 {
		t.Fatalf("PlayerAuthInput must still be forwarded")
	}
	x, y, z := motionFrom(t, env)
	if !approx(x, 0) || !approx(y, 0) || !approx(z, 0.1) {
		t.Errorf("motion = (%v,%v,%v), want (0,0,0.1)", x, y, z)
	}

	// Airborne in Simple mode: vertical = delta.Y (no -0.05).
	env.ClearPackets()
	if _, err := m.SetValue("Speed", "speed", 0.2); err != nil {
		t.Fatal(err)
	}
	m.Process(env, modules.Serverbound, speedInput(0, 0, 1, 0.08, false))
	x, y, z = motionFrom(t, env)
	if !approx(x, 0) || !approx(y, 0.08) || !approx(z, 0.2) {
		t.Errorf("airborne motion = (%v,%v,%v), want (0,0.08,0.2)", x, y, z)
	}

	// Jump setting is used on ground.
	if _, err := m.SetValue("Speed", "jump", 0.42); err != nil {
		t.Fatal(err)
	}
	env.ClearPackets()
	m.Process(env, modules.Serverbound, speedInput(0, 0, 1, 0.08, true))
	if _, y, _ := motionFrom(t, env); !approx(y, 0.42) {
		t.Errorf("jump motion Y = %v, want 0.42", y)
	}

	// Strafing right (moveX=1, moveY=0) with yaw 0: direction = atan2(-1, 0) = -pi/2
	// → (speed, .., 0).
	if _, err := m.SetValue("Speed", "jump", 0); err != nil {
		t.Fatal(err)
	}
	env.ClearPackets()
	m.Process(env, modules.Serverbound, speedInput(0, 1, 0, 0, true))
	x, _, z = motionFrom(t, env)
	if !approx(x, 0.2) || !approx(z, 0) {
		t.Errorf("strafe motion = (%v,..,%v), want (0.2,..,0)", x, z)
	}

	// Facing yaw 90 with forward input: direction = 90° → (-0.2, 0, 0).
	env.ClearPackets()
	if _, err := m.SetValue("Speed", "speed", 0.3); err != nil {
		t.Fatal(err)
	}
	m.Process(env, modules.Serverbound, speedInput(90, 0, 1, 0, true))
	if x, _, z := motionFrom(t, env); !approx(x, -0.3) || !approx(z, 0) {
		t.Errorf("yaw 90° → motion = (%v,..,%v), want (-0.3,..,0)", x, z)
	}
}

func TestSpeedKeyboardInputFallback(t *testing.T) {
	m, env := setup(t, "Speed")

	// W pressed (InputFlagUp), yaw 0, on ground → forward motion (0, 0, 0.1).
	out := m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{Yaw: 0, InputData: moduletest.Flags(true, packet.InputFlagUp)})
	if len(out) != 1 {
		t.Fatalf("PlayerAuthInput must be forwarded")
	}
	x, y, z := motionFrom(t, env)
	if !approx(x, 0) || !approx(y, 0) || !approx(z, 0.1) {
		t.Errorf("keyboard W motion = (%v,%v,%v), want (0,0,0.1)", x, y, z)
	}
	if logs := strings.Join(env.Logs(), "\n"); !strings.Contains(logs, "input=keys") {
		t.Errorf("expected a debug line mentioning input=keys, got %v", env.Logs())
	}

	// W while facing yaw 90° → (-0.1, 0, 0).
	env.ClearPackets()
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{Yaw: 90, InputData: moduletest.Flags(true, packet.InputFlagUp)})
	if x, y, z := motionFrom(t, env); !approx(x, -0.1) || !approx(y, 0) || !approx(z, 0) {
		t.Errorf("yaw 90° → motion = (%v,%v,%v), want (-0.1,0,0)", x, y, z)
	}

	// Use speed 0.2 from here on so the expected motions differ from the
	// previous ones and are not skipped as duplicates.
	if _, err := m.SetValue("Speed", "speed", 0.2); err != nil {
		t.Fatal(err)
	}
	// D (right) = -X: motion (-0.2, 0, 0); A (left) = +X: (0.2, 0, 0).
	env.ClearPackets()
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{Yaw: 0, InputData: moduletest.Flags(true, packet.InputFlagRight)})
	if x, y, z := motionFrom(t, env); !approx(x, -0.2) || !approx(y, 0) || !approx(z, 0) {
		t.Errorf("D (right) motion = (%v,%v,%v), want (-0.2,0,0)", x, y, z)
	}
	env.ClearPackets()
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{Yaw: 0, InputData: moduletest.Flags(true, packet.InputFlagLeft)})
	if x, y, z := motionFrom(t, env); !approx(x, 0.2) || !approx(y, 0) || !approx(z, 0) {
		t.Errorf("A (left) motion = (%v,%v,%v), want (0.2,0,0)", x, y, z)
	}

	// Diagonal W+D: normalised, right = -X → direction +45° → (-0.1414, 0, +0.1414).
	env.ClearPackets()
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{Yaw: 0, InputData: moduletest.Flags(true, packet.InputFlagUp, packet.InputFlagRight)})
	if x, y, z := motionFrom(t, env); !approx(x, -0.1414) || !approx(y, 0) || !approx(z, 0.1414) {
		t.Errorf("W+D diagonal motion = (%v,%v,%v), want (-0.1414,0,0.1414)", x, y, z)
	}

	// Idle: no motion is injected in Simple mode.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{Yaw: 0, InputData: moduletest.Flags(true)})
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("idle keyboard input must not inject motion in Simple mode, got %d packets", len(pkts))
	}
}

func TestSpeedMotionModeAndReset(t *testing.T) {
	m, env := setup(t, "Speed")
	if _, err := m.SetValue("Speed", "mode", "Motion"); err != nil {
		t.Fatal(err)
	}

	// Airborne in Motion mode: vertical = delta.Y - 0.05.
	m.Process(env, modules.Serverbound, speedInput(0, 0, 1, 0.3, false))
	if x, y, z := motionFrom(t, env); !approx(x, 0) || !approx(y, 0.25) || !approx(z, 0.1) {
		t.Errorf("motion-mode airborne motion = (%v,%v,%v), want (0,0.25,0.1)", x, y, z)
	}

	// Input stops: horizontal motion is reset after 3 idle ticks.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, speedInput(0, 0, 1, 0.3, false)) // moving again resets the idle counter
	env.ClearPackets()
	idle := speedInput(0, 0, 0, 0.05, false)
	for i := 0; i < 3; i++ {
		m.Process(env, modules.Serverbound, idle)
	}
	if x, y, z := motionFrom(t, env); !approx(x, 0) || !approx(y, 0.05) || !approx(z, 0) {
		t.Errorf("idle reset motion = (%v,%v,%v), want (0,0.05,0)", x, y, z)
	}

	// Reset Motion off: no horizontal reset when input stops.
	if _, err := m.SetValue("Speed", "reset_motion", false); err != nil {
		t.Fatal(err)
	}
	env.ClearPackets()
	for i := 0; i < 6; i++ {
		m.Process(env, modules.Serverbound, idle)
	}
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("reset_motion=false must not inject motion while idle, got %d packets", len(pkts))
	}
}

func TestSpeedFakeSprint(t *testing.T) {
	m, env := setup(t, "Speed")

	// Input starts: START_SPRINTING flag added to the forwarded PlayerAuthInput.
	out := m.Process(env, modules.Serverbound, speedInput(0, 0, 1, 0, true))
	pai, ok := out[0].(*packet.PlayerAuthInput)
	if !ok {
		t.Fatalf("expected PlayerAuthInput, got %T", out[0])
	}
	if !pai.InputData.Load(packet.InputFlagStartSprinting) {
		t.Errorf("START_SPRINTING flag not set when input began")
	}
	if !pai.InputData.Load(packet.InputFlagVerticalCollision) {
		t.Errorf("existing flags must be preserved")
	}

	// Input stops: STOP_SPRINTING added, and no motion is injected in Simple mode.
	env.ClearPackets()
	out = m.Process(env, modules.Serverbound, speedInput(0, 0, 0, 0, true))
	pai = out[0].(*packet.PlayerAuthInput)
	if !pai.InputData.Load(packet.InputFlagStopSprinting) {
		t.Errorf("STOP_SPRINTING flag not set when input stopped")
	}
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("idle input in Simple mode should not inject motion, got %d", len(pkts))
	}

	// Fake Sprint off: packets pass through untouched.
	if _, err := m.SetValue("Speed", "fake_sprint", false); err != nil {
		t.Fatal(err)
	}
	in := speedInput(0, 0, 1, 0, true)
	if out := m.Process(env, modules.Serverbound, in); out[0] != in {
		t.Errorf("fake_sprint=false must not modify the packet")
	}
	// Clientbound PlayerAuthInput is never touched.
	env.ClearPackets()
	cb := speedInput(0, 0, 1, 0, true)
	if out := m.Process(env, modules.Clientbound, cb); out[0] != cb {
		t.Error("clientbound PlayerAuthInput must pass through")
	}
}

// --- AirJump -----------------------------------------------------------------

func TestAirJump(t *testing.T) {
	m, env := setup(t, "AirJump")
	env.ObserveTick(10, mgl32.Vec3{0, 10.5, 0}, 0, 0) // local Y has a fraction → in the air
	// Client currently has a horizontal motion of 0.2 on Z.
	env.Local().ObserveClientbound(&packet.SetActorMotion{EntityRuntimeID: 100, Velocity: mgl32.Vec3{0, 0, 0.2}}, 100)

	jump := &packet.PlayerAuthInput{
		Yaw:                0,
		Position:           mgl32.Vec3{0, 10.5, 0},
		AnalogueMoveVector: mgl32.Vec2{0, 1},
		Delta:              mgl32.Vec3{0, 0.2, 0},
		InputData:          moduletest.Flags(false, packet.InputFlagJumping),
	}
	// First jump tick: in the air → client + server get (0, 0.42, 0.2).
	if out := m.Process(env, modules.Serverbound, jump); len(out) != 1 || out[0] != jump {
		t.Fatalf("PlayerAuthInput must be forwarded unchanged")
	}
	cl, sv := env.ClientPackets(), env.ServerPackets()
	if len(cl) != 1 || len(sv) != 1 {
		t.Fatalf("first air-jump tick: toClient=%d toServer=%d, want 1 and 1", len(cl), len(sv))
	}
	for name, pk := range map[string]packet.Packet{"client": cl[0], "server": sv[0]} {
		motion, ok := pk.(*packet.SetActorMotion)
		if !ok || motion.EntityRuntimeID != 100 {
			t.Fatalf("%s packet = %#v", name, pk)
		}
		if !approx(motion.Velocity[0], 0) || !approx(motion.Velocity[1], 0.42) || !approx(motion.Velocity[2], 0.2) {
			t.Errorf("%s motion = %v, want (0, 0.42, 0.2)", name, motion.Velocity)
		}
	}

	// Second tick while the jump flag is still held: vertical = delta.Y, only client.
	env.ClearPackets()
	jump.Delta = mgl32.Vec3{0, 0.3, 0}
	m.Process(env, modules.Serverbound, jump)
	if len(env.ServerPackets()) != 0 || len(env.ClientPackets()) != 1 {
		t.Fatalf("held jump tick: toClient=%d toServer=%d, want 1 and 0", len(env.ClientPackets()), len(env.ServerPackets()))
	}
	if motion := env.ClientPackets()[0].(*packet.SetActorMotion); !approx(motion.Velocity[1], 0.3) {
		t.Errorf("held jump motion Y = %v, want delta.Y 0.3", motion.Velocity[1])
	}

	// Releasing the flag, then jumping on the ground: no client motion (not in
	// the air), but the server packet is still sent; multiplier scales speed.
	if _, err := m.SetValue("AirJump", "speed_multiplier", 2.0); err != nil {
		t.Fatal(err)
	}
	env.ClearPackets()
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{AnalogueMoveVector: mgl32.Vec2{0, 0}})
	// The released tick's own packet may have been recorded; clear again.
	env.ClearPackets()
	env.ObserveTick(12, mgl32.Vec3{0, 10, 0}, 0, 0) // exactly on a block: not in the air
	env.Local().ObserveClientbound(&packet.SetActorMotion{EntityRuntimeID: 100, Velocity: mgl32.Vec3{0, 0, 0.2}}, 100)
	// Note: the motion above is recorded in the local state only, not in ClientPackets.
	groundJump := &packet.PlayerAuthInput{Yaw: 0, AnalogueMoveVector: mgl32.Vec2{0, 1}, Delta: mgl32.Vec3{0, 0.1, 0}, InputData: moduletest.Flags(false, packet.InputFlagJumping)}
	m.Process(env, modules.Serverbound, groundJump)
	if len(env.ClientPackets()) != 0 || len(env.ServerPackets()) != 1 {
		t.Fatalf("ground jump tick: toClient=%d toServer=%d, want 0 and 1", len(env.ClientPackets()), len(env.ServerPackets()))
	}
	if motion := env.ServerPackets()[0].(*packet.SetActorMotion); !approx(motion.Velocity[2], 0.4) {
		t.Errorf("multiplier 2 × speed 0.2 → Z motion = %v, want 0.4", motion.Velocity[2])
	}

	// Release the jump flag, then jump again with no movement input: flatMotion
	// falls back to the local motion, which is zero here > (0, 0.42, 0).
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{AnalogueMoveVector: mgl32.Vec2{0, 0}})
	env.ClearPackets()
	env.Local().ObserveClientbound(&packet.SetActorMotion{EntityRuntimeID: 100, Velocity: mgl32.Vec3{}}, 100)
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{AnalogueMoveVector: mgl32.Vec2{0, 0}, Delta: mgl32.Vec3{0, 0.1, 0}, InputData: moduletest.Flags(false, packet.InputFlagJumping)})
	sv = env.ServerPackets()
	if len(sv) != 1 {
		t.Fatalf("first tick of a new jump must send a server motion, got %d packets", len(sv))
	}
	if motion := sv[0].(*packet.SetActorMotion); motion.Velocity[0] != 0 || motion.Velocity[2] != 0 || !approx(motion.Velocity[1], 0.42) {
		t.Errorf("no input should keep zero horizontal motion and jump 0.42, got %v", motion.Velocity)
	}
}

// --- ClickTP -----------------------------------------------------------------

func TestClickTP(t *testing.T) {
	m, env := setup(t, "ClickTP")
	env.ObserveTick(5, mgl32.Vec3{0, 64, 0}, 90, -15)

	click := func(action uint32, pos protocol.BlockPos) *packet.InventoryTransaction {
		return &packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{ActionType: action, BlockPosition: pos}}
	}
	// Click on a block: teleport above the block centre with local rotation.
	tx := click(protocol.UseItemActionClickBlock, protocol.BlockPos{10, 64, -3})
	if out := m.Process(env, modules.Serverbound, tx); len(out) != 1 || out[0] != tx {
		t.Fatal("the transaction itself must still be forwarded")
	}
	cl := env.ClientPackets()
	if len(cl) != 1 {
		t.Fatalf("expected one MovePlayer teleport, got %d packets", len(cl))
	}
	move, ok := cl[0].(*packet.MovePlayer)
	if !ok {
		t.Fatalf("teleport packet = %T, want *packet.MovePlayer", cl[0])
	}
	if move.EntityRuntimeID != 100 || move.Mode != packet.MoveModeTeleport || !move.OnGround {
		t.Errorf("teleport header = %+v", move)
	}
	if !approx(move.Position[0], 10.5) || !approx(move.Position[1], 66.62) || !approx(move.Position[2], -2.5) {
		t.Errorf("teleport position = %v, want (10.5, 66.62, -2.5)", move.Position)
	}
	if move.Yaw != 90 || move.Pitch != -15 || move.HeadYaw != 90 {
		t.Errorf("teleport rotation = yaw %v pitch %v head %v, want 90/-15/90", move.Yaw, move.Pitch, move.HeadYaw)
	}
	if td, ok := move.TeleportData.Value(); !ok || td.TeleportCause != packet.TeleportCauseCommand {
		t.Errorf("teleport cause = %+v (present=%v), want command", td, ok)
	}

	// Clicking air / breaking a block: no teleport.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, click(protocol.UseItemActionClickAir, protocol.BlockPos{1, 2, 3}))
	m.Process(env, modules.Serverbound, click(protocol.UseItemActionBreakBlock, protocol.BlockPos{1, 2, 3}))
	// Other inventory transactions and clientbound packets: nothing.
	m.Process(env, modules.Serverbound, &packet.InventoryTransaction{TransactionData: &protocol.NormalTransactionData{}})
	m.Process(env, modules.Clientbound, click(protocol.UseItemActionClickBlock, protocol.BlockPos{1, 2, 3}))
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("non-click-block interactions must not teleport, got %d packets", len(pkts))
	}
	// No local runtime ID: no teleport.
	noID := moduletest.New("Steve", 0)
	m.Process(noID, modules.Serverbound, click(protocol.UseItemActionClickBlock, protocol.BlockPos{1, 2, 3}))
	if pkts := noID.ClientPackets(); len(pkts) != 0 {
		t.Error("without a local runtime ID ClickTP must not send a teleport")
	}
	_ = math.MaxFloat32
}

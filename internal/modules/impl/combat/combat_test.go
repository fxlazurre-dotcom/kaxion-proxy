package combat

import (
	"math"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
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

func TestVelocityModes(t *testing.T) {
	m, env := setup(t, "Velocity")
	knockback := func(rid uint64, v mgl32.Vec3) *packet.SetActorMotion {
		return &packet.SetActorMotion{EntityRuntimeID: rid, Velocity: v, Tick: 9}
	}

	// Default mode Cancel: local knockback is dropped, other entities pass.
	local := knockback(100, mgl32.Vec3{0.4, 0.4, 0})
	if out := m.Process(env, modules.Clientbound, local); len(out) != 0 {
		t.Errorf("Cancel mode should drop local knockback, got %d packets", len(out))
	}
	other := knockback(999, mgl32.Vec3{0.4, 0.4, 0})
	if out := m.Process(env, modules.Clientbound, other); len(out) != 1 || out[0] != other {
		t.Error("Cancel mode must not touch other entities' motion")
	}

	// Simple: scale horizontal axes and Y by the configured factors.
	if _, err := m.SetValue("Velocity", "mode", "Simple"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetValue("Velocity", "horizontal", 0.5); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetValue("Velocity", "vertical", 0.25); err != nil {
		t.Fatal(err)
	}
	out := m.Process(env, modules.Clientbound, knockback(100, mgl32.Vec3{0.4, 0.8, -0.2}))
	got := out[0].(*packet.SetActorMotion)
	if !approx(got.Velocity[0], 0.2) || !approx(got.Velocity[1], 0.2) || !approx(got.Velocity[2], -0.1) || got.Tick != 9 {
		t.Errorf("Simple scaled motion = %v tick=%d, want (0.2,0.2,-0.1) tick 9", got.Velocity, got.Tick)
	}

	// Threshold: drop only a motion that raises the speed by more than the threshold.
	if _, err := m.SetValue("Velocity", "mode", "Threshold"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetValue("Velocity", "threshold", 0.1); err != nil {
		t.Fatal(err)
	}
	// First motion: |0.2| - |0| = 0.2 > 0.1 → dropped.
	if out := m.Process(env, modules.Clientbound, knockback(100, mgl32.Vec3{0.2, 0, 0})); len(out) != 0 {
		t.Errorf("Threshold should drop a burst above the threshold")
	}
	// Reference is still zero, so a small one passes and becomes the reference.
	if out := m.Process(env, modules.Clientbound, knockback(100, mgl32.Vec3{0.05, 0, 0})); len(out) != 1 {
		t.Errorf("Threshold should pass a motion below the threshold")
	}
	// Slightly different motion: delta ~0 → passes.
	if out := m.Process(env, modules.Clientbound, knockback(100, mgl32.Vec3{0.06, 0, 0})); len(out) != 1 {
		t.Errorf("Threshold should pass a small increase")
	}
	// Big jump: |0.5| - |0.06| = 0.44 > 0.1 → dropped.
	if out := m.Process(env, modules.Clientbound, knockback(100, mgl32.Vec3{0.5, 0, 0})); len(out) != 0 {
		t.Errorf("Threshold should drop a big speed increase")
	}
	// With threshold 0.5, |0.2| passes and becomes the reference...
	if _, err := m.SetValue("Velocity", "threshold", 0.5); err != nil {
		t.Fatal(err)
	}
	if out := m.Process(env, modules.Clientbound, knockback(100, mgl32.Vec3{0.2, 0, 0})); len(out) != 1 {
		t.Errorf("Threshold 0.5 should pass |0.2|")
	}
	// ...and touching the ground (delta.Y > -0.01) resets it to zero.
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{Delta: mgl32.Vec3{0, 0, 0}})
	// With the reference reset, |0.6| - |0| > 0.5 → dropped.
	if out := m.Process(env, modules.Clientbound, knockback(100, mgl32.Vec3{0.6, 0, 0})); len(out) != 0 {
		t.Errorf("after ground reset a 0.6 burst should be dropped with threshold 0.5")
	}
	// A falling delta (delta.Y <= -0.01) does not reset: |0.2| now passes again
	// (reference is still zero because 0.6 was dropped) and becomes the reference.
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{Delta: mgl32.Vec3{0, -0.08, 0}})
	if out := m.Process(env, modules.Clientbound, knockback(100, mgl32.Vec3{0.2, 0, 0})); len(out) != 1 {
		t.Error("small motion after a falling tick should pass")
	}
}

// aimInput builds a serverbound PlayerAuthInput at the given tick and position.
func aimInput(tick uint64, pos mgl32.Vec3, yaw, pitch float32, delta mgl32.Vec3, flags ...int) *packet.PlayerAuthInput {
	return &packet.PlayerAuthInput{
		Tick:      tick,
		Position:  pos,
		Yaw:       yaw,
		Pitch:     pitch,
		HeadYaw:   yaw,
		Delta:     delta,
		InputData: moduletest.Flags(true, flags...),
	}
}

// aimPackets splits the packets sent to the client into the teleport and the
// motion packet AimAssist emits per aimed tick.
func aimPackets(t *testing.T, env *moduletest.Env) (*packet.MovePlayer, *packet.SetActorMotion) {
	t.Helper()
	pkts := env.ClientPackets()
	if len(pkts) != 2 {
		t.Fatalf("expected MovePlayer + SetActorMotion, got %d packets: %#v", len(pkts), pkts)
	}
	move, ok := pkts[0].(*packet.MovePlayer)
	if !ok {
		t.Fatalf("first packet is %T, want *packet.MovePlayer", pkts[0])
	}
	motion, ok := pkts[1].(*packet.SetActorMotion)
	if !ok {
		t.Fatalf("second packet is %T, want *packet.SetActorMotion", pkts[1])
	}
	return move, motion
}

func approxDeg(a, b float32) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 0.05
}

func TestAimAssistDirect(t *testing.T) {
	m, env := setup(t, "AimAssist")
	// The target stands 5 blocks straight ahead (+Z) of the player at (0, 64, 0).
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Alex", EntityRuntimeID: 555, Position: mgl32.Vec3{0, 64, 5}}, 100)

	// Player looks 30° to the side and stands still on the ground.
	in := aimInput(20, mgl32.Vec3{0, 64, 0}, 30, 0, mgl32.Vec3{})
	out := m.Process(env, modules.Serverbound, in)
	if len(out) != 1 || out[0] != in {
		t.Fatal("PlayerAuthInput must still be forwarded unchanged")
	}
	move, motion := aimPackets(t, env)

	// Aim point = target position + aim_height_offset (-0.35) → pitch = atan(0.35/5) ≈ 4.004°.
	wantYaw, wantPitch := float32(0), float32(4.004)
	if move.EntityRuntimeID != 100 || move.Mode != packet.MoveModeTeleport || !move.OnGround {
		t.Errorf("teleport header = %+v", move)
	}
	if !approxDeg(move.Yaw, wantYaw) || !approxDeg(move.Pitch, wantPitch) || !approxDeg(move.HeadYaw, wantYaw) {
		t.Errorf("teleport rotation = yaw %.3f pitch %.3f head %.3f, want yaw %.3f pitch %.3f", move.Yaw, move.Pitch, move.HeadYaw, wantYaw, wantPitch)
	}
	if td, ok := move.TeleportData.Value(); !ok || td.TeleportCause != packet.TeleportCauseCommand {
		t.Errorf("teleport cause = %+v (present=%v), want command", td, ok)
	}
	if move.Tick != 21 || motion.Tick != 21 {
		t.Errorf("tick = %d / %d, want 21 (client tick + 1)", move.Tick, motion.Tick)
	}
	// Standing still on the ground: predicted position stays, velocity is zero.
	if !approx(move.Position[0], 0) || !approx(move.Position[1], 64) || !approx(move.Position[2], 0) {
		t.Errorf("predicted position = %v, want (0,64,0)", move.Position)
	}
	if motion.EntityRuntimeID != 100 || motion.Velocity != (mgl32.Vec3{}) {
		t.Errorf("motion = %#v, want zero velocity for the local player", motion)
	}
	// Debug log mentions the target.
	logs := env.Logs()
	if len(logs) == 0 || !containsStr(logs[0], "aimassist: target=Alex dist=5.01") {
		t.Errorf("expected an aimassist debug log, got %v", logs)
	}

	// Same tick again (duplicate PlayerAuthInput): nothing is sent.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, aimInput(20, mgl32.Vec3{0, 64, 0}, 30, 0, mgl32.Vec3{}))
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("duplicate tick must not aim again, got %d packets", len(pkts))
	}

	// Next tick, now moving forward on the ground (delta 0.1): the predicted
	// position advances by delta and the velocity is scaled by ground drag 0.546.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, aimInput(21, mgl32.Vec3{0, 64, 0}, 0, 4, mgl32.Vec3{0, 0, 0.1}))
	move, motion = aimPackets(t, env)
	if !approx(move.Position[2], 0.1) || !approx(move.Position[1], 64) {
		t.Errorf("predicted position = %v, want z +0.1 and unchanged y", move.Position)
	}
	if !approx(motion.Velocity[2], float32(0.1*0.546)) || !approx(motion.Velocity[1], 0) {
		t.Errorf("predicted velocity = %v, want z %.4f", motion.Velocity, 0.1*0.546)
	}
	if move.Tick != 22 {
		t.Errorf("tick = %d, want 22", move.Tick)
	}

	// Steady movement (forward input held): the displacement between the two
	// positions equals the previous delta, so there is no acceleration correction.
	env.ClearPackets()
	steady := aimInput(22, mgl32.Vec3{0, 64, 0.1}, 0, 4, mgl32.Vec3{0, 0, 0.04})
	steady.AnalogueMoveVector = mgl32.Vec2{0, 1}
	m.Process(env, modules.Serverbound, steady)
	move, motion = aimPackets(t, env)
	if !approx(move.Position[2], 0.14) || !approx(motion.Velocity[2], float32(0.04*0.546)) {
		t.Errorf("steady tick: pos z = %v vel z = %v, want 0.14 and %.4f", move.Position[2], motion.Velocity[2], 0.04*0.546)
	}

	// Accelerating: the player moved 0.05 since the last position (previous
	// delta was 0.04), so the 0.01 acceleration is added to this tick's delta.
	env.ClearPackets()
	accel := aimInput(23, mgl32.Vec3{0, 64, 0.15}, 0, 4, mgl32.Vec3{0, 0, 0.08})
	accel.AnalogueMoveVector = mgl32.Vec2{0, 1}
	m.Process(env, modules.Serverbound, accel)
	move, motion = aimPackets(t, env)
	vz := float32(0.08 + 0.01)
	if !approx(move.Position[2], 0.15+vz) || !approx(motion.Velocity[2], vz*0.546) {
		t.Errorf("accelerating tick: pos z = %v vel z = %v, want %.4f and %.4f", move.Position[2], motion.Velocity[2], 0.15+vz, vz*0.546)
	}

	// Airborne: position gains the vertical delta, gravity is applied to the
	// predicted velocity, drag is 0.91. No VERTICAL_COLLISION flag here.
	env.ClearPackets()
	air := &packet.PlayerAuthInput{Tick: 30, Position: mgl32.Vec3{0, 70, 0}, Yaw: 0, Pitch: 8, Delta: mgl32.Vec3{0.2, 0.3, 0}}
	m.Process(env, modules.Serverbound, air)
	move, motion = aimPackets(t, env)
	if move.OnGround {
		t.Error("airborne tick must not be marked on ground")
	}
	if !approx(move.Position[1], 70.3) || !approx(move.Position[0], 0.2) {
		t.Errorf("airborne predicted position = %v, want (0.2, 70.3, 0)", move.Position)
	}
	if !approx(motion.Velocity[0], float32(0.2*0.91)) || !approx(motion.Velocity[1], float32((0.3-0.08)*0.98)) {
		t.Errorf("airborne velocity = %v, want x %.4f y %.4f", motion.Velocity, 0.2*0.91, (0.3-0.08)*0.98)
	}

	// The pitch is clamped to ±89.9°: target straight above.
	env.Entities().Clear()
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Above", EntityRuntimeID: 556, Position: mgl32.Vec3{0, 75, 0}}, 100)
	env.ClearPackets()
	m.Process(env, modules.Serverbound, aimInput(31, mgl32.Vec3{0, 64, 0}, 0, 0, mgl32.Vec3{}))
	move, _ = aimPackets(t, env)
	if move.Pitch != -89.9 {
		t.Errorf("pitch = %v, want clamped -89.9", move.Pitch)
	}
}

func TestAimAssistGuards(t *testing.T) {
	m, env := setup(t, "AimAssist")
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Alex", EntityRuntimeID: 555, Position: mgl32.Vec3{0, 64, 5}}, 100)

	// HANDLE_TELEPORT: the client confirms a teleport → no aim for this tick.
	m.Process(env, modules.Serverbound, aimInput(20, mgl32.Vec3{0, 64, 0}, 30, 0, mgl32.Vec3{}, packet.InputFlagHandledTeleport))
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("HANDLE_TELEPORT tick must not aim, got %d packets", len(pkts))
	}
	// Horizontal collision: skipped.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, aimInput(21, mgl32.Vec3{0, 64, 0}, 30, 0, mgl32.Vec3{}, packet.InputFlagHorizontalCollision))
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("horizontal collision tick must not aim, got %d packets", len(pkts))
	}
	// Swimming / flying / gliding: skipped.
	for i, flag := range []int{packet.InputFlagStartSwimming, packet.InputFlagStartFlying, packet.InputFlagStartGliding} {
		env.ClearPackets()
		m.Process(env, modules.Serverbound, aimInput(uint64(30+i), mgl32.Vec3{0, 64, 0}, 30, 0, mgl32.Vec3{}, flag))
		if pkts := env.ClientPackets(); len(pkts) != 0 {
			t.Errorf("flag %d tick must not aim, got %d packets", flag, len(pkts))
		}
	}
	// Tick 0 (not yet in game) and clientbound packets: untouched.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, aimInput(0, mgl32.Vec3{0, 64, 0}, 30, 0, mgl32.Vec3{}))
	cb := aimInput(40, mgl32.Vec3{0, 64, 0}, 30, 0, mgl32.Vec3{})
	if out := m.Process(env, modules.Clientbound, cb); out[0] != cb {
		t.Error("clientbound packets must pass through")
	}
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("tick 0 / clientbound must not aim, got %d packets", len(pkts))
	}
	// Teleport too far behind (predicted step > 1.5 blocks): skipped.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, aimInput(50, mgl32.Vec3{0, 64, 0}, 30, 0, mgl32.Vec3{2, 0, 0}))
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("oversized predicted step must not aim, got %d packets", len(pkts))
	}
	// Knockback-sized deltas are not predicted either (horizontal > 0.7, vertical > 1.0).
	for i, delta := range []mgl32.Vec3{{0.9, 0, 0}, {0, 0, -0.8}, {0, 1.5, 0}} {
		env.ClearPackets()
		m.Process(env, modules.Serverbound, aimInput(uint64(52+i), mgl32.Vec3{0, 64, 0}, 30, 0, delta))
		if pkts := env.ClientPackets(); len(pkts) != 0 {
			t.Errorf("knockback delta %v must not be aimed at, got %d packets", delta, len(pkts))
		}
	}
	// No target in range: nothing sent, packet passes through.
	env.Entities().Clear()
	env.ClearPackets()
	noTarget := aimInput(51, mgl32.Vec3{0, 64, 0}, 30, 0, mgl32.Vec3{})
	if out := m.Process(env, modules.Serverbound, noTarget); out[0] != noTarget {
		t.Error("PlayerAuthInput must pass through")
	}
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("no target: expected no packets, got %d", len(pkts))
	}
	// Step-up detection: on the ground but Y rose since the previous tick
	// (yesterday's position was lower) → treated as airborne (drag 0.91).
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Alex", EntityRuntimeID: 555, Position: mgl32.Vec3{0, 65, 5}}, 100)
	env.ClearPackets()
	m.Process(env, modules.Serverbound, aimInput(60, mgl32.Vec3{0, 64, 0}, 0, 0, mgl32.Vec3{0.1, 0, 0}))
	step := aimInput(61, mgl32.Vec3{0.1, 65, 0}, 0, 0, mgl32.Vec3{0.1, 0, 0})
	env.ClearPackets()
	m.Process(env, modules.Serverbound, step)
	if pkts := env.ClientPackets(); len(pkts) == 2 {
		if move, motion := aimPackets(t, env); move.OnGround || !approx(motion.Velocity[0]*1, float32(0.1*0.91)) {
			t.Errorf("step-up tick should be treated as airborne: onGround=%v vx=%v", move.OnGround, motion.Velocity[0])
		}
	} else {
		t.Fatalf("step-up tick: expected 2 packets, got %d", len(pkts))
	}
}

func TestAimAssistRangeAndSelection(t *testing.T) {
	m, env := setup(t, "AimAssist")
	tick := uint64(10)
	next := func() uint64 { tick++; return tick }
	look := func(yaw, pitch float32) *packet.PlayerAuthInput {
		return aimInput(next(), mgl32.Vec3{0, 64, 0}, yaw, pitch, mgl32.Vec3{})
	}
	clearAll := func() { env.Entities().Clear(); env.ClearPackets() }

	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Far", EntityRuntimeID: 558, Position: mgl32.Vec3{0, 64, 9}}, 100)
	// Range 6 (an old default) is too short for a target 9 blocks away.
	if _, err := m.SetValue("AimAssist", "range", 6.0); err != nil {
		t.Fatal(err)
	}
	m.Process(env, modules.Serverbound, look(2, 4))
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("target beyond range 6 must not be aimed at, got %d packets", len(pkts))
	}
	// Range 12 (the default) reaches it (9 < 12).
	if _, err := m.SetValue("AimAssist", "range", 12.0); err != nil {
		t.Fatal(err)
	}
	m.Process(env, modules.Serverbound, look(2, 4))
	move, _ := aimPackets(t, env)
	if !approxDeg(move.Yaw, 0) {
		t.Errorf("far target within range: yaw = %.2f, want 0", move.Yaw)
	}

	// Targets behind the player are valid too (there is no FOV cone).
	clearAll()
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Behind", EntityRuntimeID: 557, Position: mgl32.Vec3{0, 64, -5}}, 100)
	m.Process(env, modules.Serverbound, look(0, 0))
	move, _ = aimPackets(t, env)
	if !approx(float32(math.Abs(float64(move.Yaw))), 180) {
		t.Errorf("target behind: yaw = %.2f, want ±180", move.Yaw)
	}

	// A tick with no targets resets the throttled debug log.
	clearAll()
	m.Process(env, modules.Serverbound, look(0, 0))

	// Angular error decides first, not distance: a player 3.5° off at 8 blocks
	// beats one 45° off at 4.2 blocks.
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Ahead", EntityRuntimeID: 600, Position: mgl32.Vec3{0, 64, 8}}, 100)
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Side", EntityRuntimeID: 601, Position: mgl32.Vec3{3, 64, 3}}, 100)
	m.Process(env, modules.Serverbound, look(0, 6))
	move, _ = aimPackets(t, env)
	if !approxDeg(move.Yaw, 0) {
		t.Errorf("angular error should win: yaw = %.2f, want 0 (Ahead)", move.Yaw)
	}
	if joined := strings.Join(env.Logs(), "\n"); !containsStr(joined, "aimassist: target=Ahead") {
		t.Errorf("expected Ahead to be chosen, logs: %v", env.Logs())
	}

	// Hysteresis: the cached target stays while it is within 2° of the best.
	if _, err := m.SetValue("AimAssist", "target_single", false); err != nil {
		t.Fatal(err)
	}
	clearAll()
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "A", EntityRuntimeID: 610, Position: mgl32.Vec3{0, 64, 8}}, 100)   // yaw 0
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "B", EntityRuntimeID: 611, Position: mgl32.Vec3{0.7, 64, 8}}, 100) // yaw ≈ -5°
	// Look at yaw 2 → A error 2°, B error 7° → A is chosen and cached.
	m.Process(env, modules.Serverbound, look(2, 4))
	move, _ = aimPackets(t, env)
	if !approxDeg(move.Yaw, 0) {
		t.Errorf("A should be chosen first: yaw %.2f", move.Yaw)
	}
	// Look at yaw -3 → A error 3°, B error 2° → best is B, but cached A is only
	// 1° worse → A stays.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, look(-3, 4))
	move, _ = aimPackets(t, env)
	if !approxDeg(move.Yaw, 0) {
		t.Errorf("hysteresis: cached A should stay, yaw %.2f", move.Yaw)
	}
	// Look at yaw -6 → A error 6°, B error 1° → A is 5° worse → switches to B.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, look(-6, 4))
	move, _ = aimPackets(t, env)
	if !approxDeg(move.Yaw, -5) {
		t.Errorf("hysteresis: should switch to B (~-5°), yaw %.2f", move.Yaw)
	}

	// Target Single: the cached target is kept even when another one is much
	// closer to the crosshair.
	if _, err := m.SetValue("AimAssist", "target_single", true); err != nil {
		t.Fatal(err)
	}
	clearAll()
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "A", EntityRuntimeID: 620, Position: mgl32.Vec3{0, 64, 8}}, 100) // yaw 0
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "B", EntityRuntimeID: 621, Position: mgl32.Vec3{3, 64, 3}}, 100) // yaw -45
	m.Process(env, modules.Serverbound, look(0, 4))
	move, _ = aimPackets(t, env)
	if !approxDeg(move.Yaw, 0) {
		t.Fatalf("target_single: A expected first, yaw %.2f", move.Yaw)
	}
	env.ClearPackets()
	m.Process(env, modules.Serverbound, look(-44, 4))
	move, _ = aimPackets(t, env)
	if !approxDeg(move.Yaw, 0) {
		t.Errorf("target_single: must keep A (yaw 0) even when B is 1° from the crosshair, got %.2f", move.Yaw)
	}

	// Once the target is removed from the tracker, aiming stops.
	clearAll()
	noTarget := look(0, 4)
	if out := m.Process(env, modules.Serverbound, noTarget); out[0] != noTarget {
		t.Error("PlayerAuthInput must pass through")
	}
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("no targets: expected no packets, got %d", len(pkts))
	}
}

func TestAimAssistSmoothMotion(t *testing.T) {
	m, env := setup(t, "AimAssist")
	if _, err := m.SetValue("AimAssist", "smooth_motion", true); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetValue("AimAssist", "smooth_speed", 15.0); err != nil {
		t.Fatal(err)
	}
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Alex", EntityRuntimeID: 555, Position: mgl32.Vec3{0, 64, 5}}, 100)

	// Looking 60° away from the target (aim yaw 0, pitch 4.004): one tick turns
	// at most 15° along the angular error vector.
	in := aimInput(20, mgl32.Vec3{0, 64, 0}, 60, 0, mgl32.Vec3{})
	m.Process(env, modules.Serverbound, in)
	move, _ := aimPackets(t, env)
	dy := float32(-60)
	dp := float32(4.004)
	errLen := float32(math.Hypot(float64(dy), float64(dp)))
	k := 15 / errLen
	wantYaw := 60 + dy*k
	wantPitch := 0 + dp*k
	if !approxDeg(move.Yaw, wantYaw) || !approxDeg(move.Pitch, wantPitch) {
		t.Errorf("smooth step = yaw %.3f pitch %.3f, want yaw %.3f pitch %.3f", move.Yaw, move.Pitch, wantYaw, wantPitch)
	}
	if move.Yaw >= 60 || move.Yaw <= 0 {
		t.Errorf("smooth step should move partway toward the target, got yaw %.2f", move.Yaw)
	}
	// Keep ticking: the aim converges onto the target.
	yaw := move.Yaw
	tick := uint64(21)
	for i := 0; i < 10; i++ {
		env.ClearPackets()
		m.Process(env, modules.Serverbound, aimInput(tick, mgl32.Vec3{0, 64, 0}, yaw, 0, mgl32.Vec3{}))
		pkts := env.ClientPackets()
		if len(pkts) == 0 {
			break // converged: rotation already within 0.05° of the target
		}
		yaw = pkts[0].(*packet.MovePlayer).Yaw
		tick++
	}
	if !approxDeg(yaw, 0) {
		t.Errorf("smooth motion did not converge: yaw %.3f", yaw)
	}
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

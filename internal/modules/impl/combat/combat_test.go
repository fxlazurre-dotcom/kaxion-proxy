package combat

import (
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

func TestAimAssist(t *testing.T) {
	m, env := setup(t, "AimAssist")
	env.ObserveTick(1, mgl32.Vec3{0, 0, 0}, 30, 10) // currently looking 30° off

	// Another player 5 blocks straight ahead (+Z).
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Alex", EntityRuntimeID: 555, Position: mgl32.Vec3{0, 0, 5}}, 100)

	in := &packet.PlayerAuthInput{Yaw: 30, Pitch: 10, HeadYaw: 30, InputData: moduletest.Flags(true)}
	out := m.Process(env, modules.Serverbound, in)
	got := out[0].(*packet.PlayerAuthInput)
	if !approx(got.Yaw, 0) || !approx(got.Pitch, 0) || !approx(got.HeadYaw, 0) {
		t.Errorf("aimed rotation = yaw %.2f pitch %.2f head %.2f, want 0/0/0", got.Yaw, got.Pitch, got.HeadYaw)
	}
	if got.InteractYaw != got.Yaw || got.InteractPitch != got.Pitch {
		t.Errorf("interact rotation should follow the aim")
	}
	if in.Yaw != 30 || in.Pitch != 10 {
		t.Errorf("original packet was mutated")
	}
	// The debug log mentions the target.
	logs := env.Logs()
	if len(logs) == 0 || !contains(logs[0], "aimassist: target=Alex") {
		t.Errorf("expected an aimassist debug log, got %v", logs)
	}

	// Target behind the player: outside the 60° FOV → untouched.
	env.Entities().Clear()
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Behind", EntityRuntimeID: 557, Position: mgl32.Vec3{0, 0, -5}}, 100)
	if out := m.Process(env, modules.Serverbound, in); out[0] != in {
		t.Error("target outside the FOV must not change the rotation")
	}

	// Target beyond the range: untouched. Then widen the range → it aims.
	env.Entities().Clear()
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Far", EntityRuntimeID: 558, Position: mgl32.Vec3{0, 0, 9}}, 100)
	looking := &packet.PlayerAuthInput{Yaw: 2, Pitch: 0, HeadYaw: 2, InputData: moduletest.Flags(true)}
	if out := m.Process(env, modules.Serverbound, looking); out[0] != looking {
		t.Error("target beyond the range must not change the rotation")
	}
	if _, err := m.SetValue("AimAssist", "range", 12.0); err != nil {
		t.Fatal(err)
	}
	out = m.Process(env, modules.Serverbound, looking)
	if aimed := out[0].(*packet.PlayerAuthInput); !approx(aimed.Yaw, 0) {
		t.Errorf("far target within the widened range: yaw = %.2f, want 0", aimed.Yaw)
	}

	// Nearest target wins: two players ahead, the closer one is at +X.
	env.Entities().Clear()
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Near", EntityRuntimeID: 600, Position: mgl32.Vec3{3, 0, 3}}, 100)    // dist ≈ 4.2, yaw -45
	env.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Farther", EntityRuntimeID: 601, Position: mgl32.Vec3{0, 0, 8}}, 100) // dist 8, yaw 0
	aimed := m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{Yaw: -20, InputData: moduletest.Flags(true)})[0].(*packet.PlayerAuthInput)
	if !approx(aimed.Yaw, -45) {
		t.Errorf("nearest target: yaw = %.2f, want -45 (Near)", aimed.Yaw)
	}
	// Removing the nearer player: the farther one becomes the target.
	env.Entities().ObserveClientbound(&packet.RemoveActor{EntityUniqueID: 600}, 100)
	aimed = m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{Yaw: -20, InputData: moduletest.Flags(true)})[0].(*packet.PlayerAuthInput)
	if !approx(aimed.Yaw, 0) {
		t.Errorf("after removing Near: yaw = %.2f, want 0 (Farther)", aimed.Yaw)
	}

	// No local position known yet: pass through.
	fresh := modules.NewManager()
	Register(fresh)
	fresh.SetEnabled("AimAssist", true)
	freshEnv := moduletest.New("Steve", 100)
	freshEnv.Entities().ObserveClientbound(&packet.AddPlayer{Username: "Alex", EntityRuntimeID: 555, Position: mgl32.Vec3{0, 0, 5}}, 100)
	noPos := &packet.PlayerAuthInput{Yaw: 30}
	if out := fresh.Process(freshEnv, modules.Serverbound, noPos); out[0] != noPos {
		t.Error("without a known local position AimAssist must pass through")
	}
	// Clientbound packets are never touched by AimAssist.
	freshEnv.ObserveTick(1, mgl32.Vec3{}, 0, 0)
	if out := fresh.Process(freshEnv, modules.Clientbound, noPos); out[0] != noPos {
		t.Error("clientbound packets must pass through")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

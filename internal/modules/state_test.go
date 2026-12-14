package modules

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func approx(a, b float32) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 1e-3
}

func TestRotationTo(t *testing.T) {
	from := mgl32.Vec3{0, 0, 0}
	cases := []struct {
		name       string
		to         mgl32.Vec3
		pitch, yaw float32
	}{
		{"straight ahead +Z", mgl32.Vec3{0, 0, 10}, 0, 0},
		{"east +X is yaw -90", mgl32.Vec3{10, 0, 0}, 0, -90},
		{"west -X is yaw 90", mgl32.Vec3{-10, 0, 0}, 0, 90},
		{"behind -Z is yaw ±180", mgl32.Vec3{0, 0, -10}, 0, -180},
		{"straight up is pitch -90", mgl32.Vec3{0, 10, 0}, -90, 0},
		{"straight down is pitch 90", mgl32.Vec3{0, -10, 0}, 90, 0},
		{"diagonal +X+Z", mgl32.Vec3{10, 0, 10}, 0, -45},
		{"up and forward 45deg", mgl32.Vec3{0, 10, 10}, -45, 0},
	}
	for _, c := range cases {
		pitch, yaw, head := RotationTo(from, c.to)
		if !approx(pitch, c.pitch) || !approx(yaw, c.yaw) || head != yaw {
			t.Errorf("%s: RotationTo = (%.2f, %.2f, %.2f), want (%.2f, %.2f, %.2f)", c.name, pitch, yaw, head, c.pitch, c.yaw, c.yaw)
		}
	}
	// Shooter eye offset: target 3 blocks above the eye, same column.
	pitch, yaw, _ := RotationTo(mgl32.Vec3{5, 1.62, 5}, mgl32.Vec3{5, 4.62, 8})
	if !approx(pitch, -45) || !approx(yaw, 0) {
		t.Errorf("offset eye: pitch=%.2f yaw=%.2f, want -45, 0", pitch, yaw)
	}
}

func TestMoveInputAnalogueAndKeyboard(t *testing.T) {
	// Analogue vector has priority, exactly as reported (no normalisation).
	p := &packet.PlayerAuthInput{AnalogueMoveVector: mgl32.Vec2{0.5, 0.5}, InputData: Flags(false, packet.InputFlagUp)}
	if mx, my, src := MoveInput(p); mx != 0.5 || my != 0.5 || src != "analogue" {
		t.Errorf("analogue input = (%v,%v) %q", mx, my, src)
	}
	// Keyboard: W = forward (+Y).
	p = &packet.PlayerAuthInput{InputData: Flags(false, packet.InputFlagUp)}
	if mx, my, src := MoveInput(p); mx != 0 || my != 1 || src != "keys" {
		t.Errorf("W = (%v,%v) %q, want (0,1) keys", mx, my, src)
	}
	// D = right = negative X; A = left = positive X (same convention as the analogue vector).
	p = &packet.PlayerAuthInput{InputData: Flags(false, packet.InputFlagRight)}
	if mx, my, _ := MoveInput(p); mx != -1 || my != 0 {
		t.Errorf("D = (%v,%v), want (-1,0)", mx, my)
	}
	p = &packet.PlayerAuthInput{InputData: Flags(false, packet.InputFlagLeft)}
	if mx, my, _ := MoveInput(p); mx != 1 || my != 0 {
		t.Errorf("A = (%v,%v), want (1,0)", mx, my)
	}
	// Diagonal W+D is normalised to length 1: (-0.7071, 0.7071).
	p = &packet.PlayerAuthInput{InputData: Flags(false, packet.InputFlagUp, packet.InputFlagRight)}
	if mx, my, src := MoveInput(p); !approx(mx, -0.7071) || !approx(my, 0.7071) || src != "keys" {
		t.Errorf("W+D = (%v,%v) %q", mx, my, src)
	}
	// Combined diagonal flag UpLeft: up + left.
	p = &packet.PlayerAuthInput{InputData: Flags(false, packet.InputFlagUpLeft)}
	if mx, my, _ := MoveInput(p); !approx(mx, 0.7071) || !approx(my, 0.7071) {
		t.Errorf("UpLeft = (%v,%v), want (0.7071,0.7071)", mx, my)
	}
	// No flags, no analogue: no input.
	p = &packet.PlayerAuthInput{InputData: Flags(false)}
	if _, _, src := MoveInput(p); src != "" {
		t.Errorf("idle input reported source %q", src)
	}
}

func TestWithInputFlag(t *testing.T) {
	f := Flags(false, packet.InputFlagUp)
	if !f.Load(packet.InputFlagUp) || f.Load(packet.InputFlagJumping) {
		t.Fatal("bad initial flags")
	}
	f2 := WithInputFlag(f, packet.InputFlagJumping, true)
	if !f2.Load(packet.InputFlagJumping) || !f2.Load(packet.InputFlagUp) {
		t.Error("set did not keep existing flags / add the new one")
	}
	if f.Load(packet.InputFlagJumping) {
		t.Error("original flags were mutated")
	}
	f3 := WithInputFlag(f2, packet.InputFlagUp, false)
	if f3.Load(packet.InputFlagUp) || !f3.Load(packet.InputFlagJumping) {
		t.Error("unset failed")
	}
	// Zero-value flags (no size) can still be set.
	var zero protocol.InputFlags
	f4 := WithInputFlag(zero, packet.InputFlagJumping, true)
	if !f4.Load(packet.InputFlagJumping) {
		t.Error("WithInputFlag on zero flags failed")
	}
}

func TestPlayerState(t *testing.T) {
	s := NewPlayerState()
	if _, ok := s.Position(); ok {
		t.Error("fresh state must not report a position")
	}
	s.ObserveServerbound(&packet.PlayerAuthInput{
		Tick: 7, Position: mgl32.Vec3{1, 2, 3}, Yaw: 10, Pitch: 20, HeadYaw: 30,
		Delta: mgl32.Vec3{0, -0.08, 0}, InputData: Flags(true),
	})
	if pos, ok := s.Position(); !ok || pos != (mgl32.Vec3{1, 2, 3}) {
		t.Errorf("pos = %v ok=%v", pos, ok)
	}
	if pitch, yaw, head := s.Rotation(); pitch != 20 || yaw != 10 || head != 30 {
		t.Errorf("rotation = %v / %v / %v", pitch, yaw, head)
	}
	if s.Tick() != 7 || s.Delta()[1] != -0.08 || !s.OnGround() {
		t.Errorf("tick/delta/ground = %d %v %v", s.Tick(), s.Delta(), s.OnGround())
	}
	// A serverbound MovePlayer teleport updates position and rotation.
	s.ObserveServerbound(&packet.MovePlayer{Position: mgl32.Vec3{4, 5, 6}, Yaw: 90, Pitch: -5, HeadYaw: 90})
	if pos, _ := s.Position(); pos != (mgl32.Vec3{4, 5, 6}) {
		t.Errorf("pos after MovePlayer = %v", pos)
	}
	if _, yaw, _ := s.Rotation(); yaw != 90 {
		t.Errorf("yaw after MovePlayer = %v", yaw)
	}
	// SetActorMotion only affects the local runtime ID.
	s.ObserveClientbound(&packet.SetActorMotion{EntityRuntimeID: 55, Velocity: mgl32.Vec3{9, 9, 9}}, 100)
	if s.Motion() != (mgl32.Vec3{}) {
		t.Error("motion of another entity must be ignored")
	}
	s.ObserveClientbound(&packet.SetActorMotion{EntityRuntimeID: 100, Velocity: mgl32.Vec3{0.1, 0.2, 0.3}}, 100)
	if s.Motion() != (mgl32.Vec3{0.1, 0.2, 0.3}) {
		t.Errorf("motion = %v", s.Motion())
	}
	// Clientbound MovePlayer for the local player (teleport) updates position/rotation too.
	s.ObserveClientbound(&packet.MovePlayer{EntityRuntimeID: 100, Position: mgl32.Vec3{7, 8, 9}, Yaw: 45, Pitch: 10, HeadYaw: 45}, 100)
	if pos, _ := s.Position(); pos != (mgl32.Vec3{7, 8, 9}) {
		t.Errorf("pos after clientbound teleport = %v", pos)
	}
}

func TestEntityTracker(t *testing.T) {
	tr := NewEntityTracker()
	tr.ObserveClientbound(&packet.AddPlayer{Username: "Local", EntityRuntimeID: 100, Position: mgl32.Vec3{0, 0, 0}}, 100)
	tr.ObserveClientbound(&packet.AddPlayer{Username: "Alex", EntityRuntimeID: 200, Position: mgl32.Vec3{0, 0, 5}}, 100)
	tr.ObserveClientbound(&packet.AddPlayer{Username: "Bob", EntityRuntimeID: 300, Position: mgl32.Vec3{0, 0, 20}}, 100)
	players := tr.Players()
	if len(players) != 2 {
		t.Fatalf("tracked players = %d, want 2 (local player excluded)", len(players))
	}
	// Alex moves closer.
	tr.ObserveClientbound(&packet.MovePlayer{EntityRuntimeID: 200, Position: mgl32.Vec3{0, 0, 3}}, 100)
	target, ok := tr.BestTarget(mgl32.Vec3{0, 1.62, 0}, 0, 10, 60)
	if !ok || target.Username != "Alex" || !approx(target.Pos[2], 3) {
		t.Errorf("BestTarget = %+v ok=%v, want moved Alex at z=3", target, ok)
	}
	// 80° off to the side: outside the 60° FOV cone (half angle 30°).
	if _, ok := tr.BestTarget(mgl32.Vec3{0, 1.62, 0}, 80, 10, 60); ok {
		t.Error("target 80° off must not be selected with fov 60")
	}
	// A wider FOV (180° → half angle 90°) sees it again.
	if _, ok := tr.BestTarget(mgl32.Vec3{0, 1.62, 0}, 80, 10, 180); !ok {
		t.Error("fov 180 should include a target 80° off")
	}
	// Directly behind (180° off) is never inside a cone narrower than 360°.
	if _, ok := tr.BestTarget(mgl32.Vec3{0, 1.62, 0}, 180, 10, 180); ok {
		t.Error("target directly behind must not be selected")
	}
	// Range: nothing within 2 blocks.
	if _, ok := tr.BestTarget(mgl32.Vec3{0, 1.62, 0}, 0, 2, 60); ok {
		t.Error("target beyond range must not be selected")
	}
	tr.ObserveClientbound(&packet.RemoveActor{EntityUniqueID: 200}, 100)
	if len(tr.Players()) != 1 {
		t.Errorf("tracked players after remove = %d, want 1", len(tr.Players()))
	}
	tr.Clear()
	if len(tr.Players()) != 0 {
		t.Error("Clear should forget everyone")
	}
	// Fresh instance has no entities at all.
	if _, ok := tr.BestTarget(mgl32.Vec3{}, 0, 100, 360); ok {
		t.Error("empty tracker should have no target")
	}
}

// TestEntityTrackerMoveActor covers the packets that actually move other
// players in the current protocol: MoveActorAbsolute (full position) and
// MoveActorDelta (only the changed position components).
func TestEntityTrackerMoveActor(t *testing.T) {
	tr := NewEntityTracker()
	tr.ObserveClientbound(&packet.AddPlayer{Username: "Alex", EntityRuntimeID: 200, Position: mgl32.Vec3{0, 64, 5}}, 100)
	// MoveActorAbsolute moves the tracked player.
	tr.ObserveClientbound(&packet.MoveActorAbsolute{EntityRuntimeID: 200, Position: mgl32.Vec3{4, 65, 9}}, 100)
	players := tr.Players()
	if len(players) != 1 || players[0].Pos != (mgl32.Vec3{4, 65, 9}) {
		t.Fatalf("MoveActorAbsolute did not update the tracked player: %+v", players)
	}
	// MoveActorDelta only applies the components that are present.
	delta := &packet.MoveActorDelta{
		EntityRuntimeID: 200,
		PositionX:       protocol.Option(float32(1.5)),
		PositionZ:       protocol.Option(float32(2.5)),
	}
	tr.ObserveClientbound(delta, 100)
	if got := tr.Players()[0].Pos; got != (mgl32.Vec3{1.5, 65, 2.5}) {
		t.Errorf("MoveActorDelta position = %v, want (1.5, 65, 2.5)", got)
	}
	// An empty MoveActorDelta keeps the position.
	tr.ObserveClientbound(&packet.MoveActorDelta{EntityRuntimeID: 200}, 100)
	if got := tr.Players()[0].Pos; got != (mgl32.Vec3{1.5, 65, 2.5}) {
		t.Errorf("empty MoveActorDelta changed position: %v", got)
	}
	// Packets for the local player or unknown entities are ignored.
	tr.ObserveClientbound(&packet.MoveActorAbsolute{EntityRuntimeID: 100, Position: mgl32.Vec3{9, 9, 9}}, 100)
	tr.ObserveClientbound(&packet.MoveActorAbsolute{EntityRuntimeID: 999, Position: mgl32.Vec3{9, 9, 9}}, 100)
	tr.ObserveClientbound(&packet.MoveActorDelta{EntityRuntimeID: 100, PositionX: protocol.Option(float32(9))}, 100)
	tr.ObserveClientbound(&packet.MoveActorDelta{EntityRuntimeID: 999, PositionX: protocol.Option(float32(9))}, 100)
	if got := tr.Players()[0].Pos; got != (mgl32.Vec3{1.5, 65, 2.5}) {
		t.Errorf("unrelated MoveActor packets changed the tracked player: %v", got)
	}
	// A full MovePlayer still works as well.
	tr.ObserveClientbound(&packet.MovePlayer{EntityRuntimeID: 200, Position: mgl32.Vec3{0, 64, 3}}, 100)
	if got := tr.Players()[0].Pos; got != (mgl32.Vec3{0, 64, 3}) {
		t.Errorf("MovePlayer position = %v, want (0, 64, 3)", got)
	}
}

func TestPlayerStatePrefersCameraOrientation(t *testing.T) {
	s := NewPlayerState()
	// Camera pointing east (+X): yaw = -90, pitch = 0. The rotation fields
	// carry a different (body) yaw and must be ignored when the camera vector
	// is present.
	s.ObserveServerbound(&packet.PlayerAuthInput{
		Position: mgl32.Vec3{1, 2, 3},
		Yaw:      170, Pitch: 12, HeadYaw: 160,
		CameraOrientation: mgl32.Vec3{1, 0, 0},
	})
	pitch, yaw, _ := s.Rotation()
	if !approx(yaw, -90) || !approx(pitch, 0) {
		t.Fatalf("camera orientation (1,0,0) → yaw %.2f pitch %.2f, want -90/0", yaw, pitch)
	}
	// Looking down 45° toward +Z: pitch = 45 (positive = down).
	s.ObserveServerbound(&packet.PlayerAuthInput{
		Position:          mgl32.Vec3{1, 2, 3},
		CameraOrientation: mgl32.Vec3{0, -0.70710678, 0.70710678},
	})
	pitch, yaw, _ = s.Rotation()
	if !approx(yaw, 0) || !approx(pitch, 45) {
		t.Fatalf("camera orientation down 45° → yaw %.2f pitch %.2f, want 0/45", yaw, pitch)
	}
	// Missing (zero) camera vector falls back to the rotation fields.
	s.ObserveServerbound(&packet.PlayerAuthInput{
		Position: mgl32.Vec3{1, 2, 3},
		Yaw:      33, Pitch: -7, HeadYaw: 33,
	})
	pitch, yaw, _ = s.Rotation()
	if !approx(yaw, 33) || !approx(pitch, -7) {
		t.Fatalf("fallback rotation → yaw %.2f pitch %.2f, want 33/-7", yaw, pitch)
	}
}

package combat

import (
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// AimAssist silently points the server-side rotation (PlayerAuthInput sent
// upstream) at the nearest player inside the range and FOV cone. The camera of
// the Minecraft client is not moved. The aim maths is modules.RotationTo.
type AimAssist struct {
	mu       sync.Mutex
	logTicks int
}

func (*AimAssist) Name() string     { return "AimAssist" }
func (*AimAssist) Category() string { return "Combat" }
func (*AimAssist) Description() string {
	return "Silently aims your server-side rotation at the nearest player within Range and FOV (yaw = atan2(-dx, dz), pitch = -atan2(dy, horizontal)). Your own camera is not moved. May be detected by anti-cheats."
}
func (*AimAssist) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "range", Label: "Range", Type: modules.TypeFloat, Default: 6, Min: 1, Max: 20, Step: 0.5},
		{Key: "fov", Label: "FOV", Type: modules.TypeFloat, Default: 60, Min: 5, Max: 180, Step: 1},
	}
}

func (a *AimAssist) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir != modules.Serverbound {
		return nil, modules.Pass
	}
	p, ok := pk.(*packet.PlayerAuthInput)
	if !ok {
		return nil, modules.Pass
	}
	pos, hasPos := env.Local().Position()
	if !hasPos {
		return nil, modules.Pass
	}
	eye := pos.Add(mgl32.Vec3{0, 1.62, 0})
	target, found := env.Entities().BestTarget(eye, p.Yaw, float32(vals.Float("range", 6)), float32(vals.Float("fov", 60)))
	if !found {
		a.mu.Lock()
		a.logTicks = 0
		a.mu.Unlock()
		return nil, modules.Pass
	}
	targetEye := target.Pos.Add(mgl32.Vec3{0, 1.62, 0})
	pitch, yaw, headYaw := modules.RotationTo(eye, targetEye)

	cp := *p
	cp.Pitch, cp.Yaw, cp.HeadYaw = pitch, yaw, headYaw
	cp.InteractPitch, cp.InteractYaw = pitch, yaw

	a.mu.Lock()
	a.logTicks++
	if a.logTicks <= 2 || a.logTicks%40 == 0 {
		env.Logf("debug", "aimassist: target=%s dist=%.2f yaw %.1f→%.1f pitch %.1f→%.1f", target.Username, targetEye.Sub(eye).Len(), p.Yaw, yaw, p.Pitch, pitch)
	}
	a.mu.Unlock()
	return []packet.Packet{&cp}, modules.Replace
}

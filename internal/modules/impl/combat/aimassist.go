package combat

import (
	"math"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// AimAssist aims at the nearest target. There are two ways to apply the aim,
// selected by the "mode" setting:
//
//	Silent (default): the rotation of the outgoing PlayerAuthInput is rewritten
//	    (Pitch/Yaw/HeadYaw) so the server sees you aiming at the target while
//	    your own camera does not move. Movement (position, delta, input flags)
//	    is not touched at all and no extra packets are sent, so the server sees
//	    perfectly normal movement.
//
//	Camera: the aim is applied on the client by predicting the next movement
//	    tick and sending the Minecraft client a teleport (MovePlayer TELEPORT
//	    with the COMMAND cause, predicted position + aim rotation) followed by
//	    a SetActorMotion with the predicted velocity. The client's camera turns
//	    to the target and its next PlayerAuthInput carries the rotation to the
//	    server. This changes the client-side movement for the aimed ticks.
//
// Target selection, the aim formula (modules.RotationTo) and the optional
// Smooth Motion rate limit (Smooth Speed degrees per tick instead of snapping)
// are shared by both modes.
type AimAssist struct {
	mu sync.Mutex

	lastTick uint64 // tick of the PlayerAuthInput handled last
	aimTick  uint64 // tick for which a camera teleport was already sent

	cachedID  uint64
	hasCached bool

	// Previous tick state, used by Camera mode for the movement correction and
	// the step-up check.
	prevTick     uint64
	hasPrev      bool
	lastPos      mgl32.Vec3
	lastDelta    mgl32.Vec3
	lastOnGround bool

	logTicks int
}

func (*AimAssist) Name() string     { return "AimAssist" }
func (*AimAssist) Category() string { return "Combat" }
func (*AimAssist) Description() string {
	return "Aims at the nearest player inside Range (smallest angular error, 2° hysteresis, optional Target Single). Mode Silent rewrites the rotation of your outgoing PlayerAuthInput only: the server sees you aiming at the target, your camera does not move and movement packets stay untouched. Mode Camera turns your client camera by sending it a teleport (MovePlayer TELEPORT + SetActorMotion with the predicted position and velocity). Smooth Motion limits the turn to Smooth Speed deg/tick instead of snapping. Raycast needs world block data and is currently ignored."
}
func (*AimAssist) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "mode", Label: "Mode", Type: modules.TypeEnum, Default: "Silent", Options: []string{"Silent", "Camera"}},
		{Key: "range", Label: "Range", Type: modules.TypeFloat, Default: 12, Min: 2, Max: 32, Step: 0.5},
		{Key: "target_single", Label: "Target Single", Type: modules.TypeBool, Default: false},
		{Key: "raycast", Label: "Raycast", Type: modules.TypeBool, Default: true},
		{Key: "players_only", Label: "Players Only", Type: modules.TypeBool, Default: true},
		{Key: "aim_height_offset", Label: "Aim Height Offset", Type: modules.TypeFloat, Default: -0.35, Min: -1.2, Max: 0.4, Step: 0.05},
		{Key: "smooth_motion", Label: "Smooth Motion", Type: modules.TypeBool, Default: true},
		{Key: "smooth_speed", Label: "Smooth Speed (deg/tick)", Type: modules.TypeFloat, Default: 15, Min: 1, Max: 45, Step: 1},
	}
}

const (
	aimDragGround         = 0.546
	aimDragAir            = 0.91
	aimGravity            = 0.08
	aimDragY              = 0.98
	aimMaxPredictLength   = 1.5  // max predicted distance per tick, blocks
	aimMaxDeltaHorizontal = 0.7  // larger horizontal deltas (knockback) are not predicted
	aimMaxDeltaVertical   = 1.0  // larger vertical deltas are not predicted
	aimMinAngleChange     = 0.05 // degrees; smaller changes are skipped
	aimCacheBonus         = 2.0  // degrees; hysteresis that keeps the current target
	aimMaxPitch           = 89.9
)

// wrapDegrees wraps an angle in degrees into [-180, 180).
func wrapDegrees(d float32) float32 {
	d = float32(math.Mod(float64(d)+180, 360))
	if d < 0 {
		d += 360
	}
	return d - 180
}

func wrap180(a float32) float32 { return wrapDegrees(a) }

func isBadAimState(in protocol.InputFlags) bool {
	// Skipped while swimming, gliding, flying or riding a vehicle.
	for _, f := range []int{
		packet.InputFlagStartSwimming, packet.InputFlagStopSwimming,
		packet.InputFlagStartGliding, packet.InputFlagStopGliding,
		packet.InputFlagStartFlying, packet.InputFlagStopFlying,
		packet.InputFlagClientPredictedVehicle, packet.InputFlagPaddlingLeft, packet.InputFlagPaddlingRight,
	} {
		if f < in.Len() && in.Load(f) {
			return true
		}
	}
	return false
}

// aimCandidate is one possible target with its angular error and distance².
type aimCandidate struct {
	entity modules.TrackedEntity
	angle  float32
	distSq float32
	pitch  float32
	yaw    float32
}

// aimAt computes the rotation from from to the target's aim point
// (target position + aim height offset), or nil when the target is out of range.
func aimAt(from mgl32.Vec3, target modules.TrackedEntity, aimHeightOffset, maxRange float32) *aimCandidate {
	aimPoint := target.Pos.Add(mgl32.Vec3{0, aimHeightOffset, 0})
	d := aimPoint.Sub(from)
	distSq := d.LenSqr()
	if distSq < 1e-4 || distSq > maxRange*maxRange {
		return nil
	}
	pitch, yaw, _ := modules.RotationTo(from, aimPoint)
	return &aimCandidate{entity: target, distSq: distSq, pitch: pitch, yaw: yaw}
}

// angleError returns the angular distance between the aim candidate's rotation
// and the given rotation, in degrees.
func angleError(c *aimCandidate, yaw, pitch float32) float32 {
	dy := wrapDegrees(c.yaw - yaw)
	dp := c.pitch - pitch
	return float32(math.Hypot(float64(dy), float64(dp)))
}

// betterCandidate reports whether a is preferred over b: smaller angular error
// first, then smaller distance.
func betterCandidate(a, b *aimCandidate) bool {
	if b == nil {
		return true
	}
	if a.angle != b.angle {
		return a.angle < b.angle
	}
	return a.distSq < b.distSq
}

// remember stores the tick state of the current PlayerAuthInput (Camera mode).
func (a *AimAssist) remember(auth *packet.PlayerAuthInput, onGround bool) {
	a.prevTick = auth.Tick
	a.hasPrev = true
	a.lastPos = auth.Position
	a.lastDelta = auth.Delta
	a.lastOnGround = onGround
}

// correction returns the horizontal acceleration between the previous tick and
// this one: the actual displacement between the two auth positions minus the
// delta reported on the previous tick. It is zero while the velocity is steady
// and non-zero while accelerating, and only applies to consecutive ticks with
// movement input and the same ground state.
func (a *AimAssist) correction(auth *packet.PlayerAuthInput, onGround bool) (corrX, corrZ float32) {
	if !a.hasPrev || auth.Tick != a.prevTick+1 || onGround != a.lastOnGround {
		return 0, 0
	}
	dx := auth.Position.X() - a.lastPos.X()
	dz := auth.Position.Z() - a.lastPos.Z()
	dispSq := dx*dx + dz*dz
	if dispSq > 1.0 || dispSq <= 1e-5 {
		return 0, 0
	}
	if _, _, src := modules.MoveInput(auth); src == "" {
		return 0, 0
	}
	cx := dx - a.lastDelta.X()
	cz := dz - a.lastDelta.Z()
	if cx*cx+cz*cz > 0.09 {
		return 0, 0
	}
	return cx, cz
}

// selectTarget picks the target for this tick using the current client rotation
// for the angular error and applies the Target Single / hysteresis rules.
func (a *AimAssist) selectTarget(env modules.Env, from mgl32.Vec3, yaw, pitch float32, vals modules.Values) *aimCandidate {
	maxRange := float32(vals.Float("range", 12))
	aimHeight := float32(vals.Float("aim_height_offset", -0.35))
	targetSingle := vals.Bool("target_single", false)

	var cached, best *aimCandidate
	for _, p := range env.Entities().Players() {
		c := aimAt(from, p, aimHeight, maxRange)
		if c == nil {
			continue
		}
		if a.hasCached && p.RuntimeID == a.cachedID {
			cached = c
		}
		c.angle = angleError(c, yaw, pitch)
		if betterCandidate(c, best) {
			best = c
		}
	}
	if best == nil {
		a.hasCached = false
		a.logTicks = 0
		return nil
	}
	if cached != nil {
		cached.angle = angleError(cached, yaw, pitch)
	}
	chosen := best
	if cached != nil && (targetSingle || cached.angle <= best.angle+aimCacheBonus) {
		chosen = cached
	}
	a.cachedID, a.hasCached = chosen.entity.RuntimeID, true
	return chosen
}

// limitTurn applies the Smooth Motion rate limit: the rotation moves at most
// maxStep degrees per tick toward the aim.
func limitTurn(authYaw, authPitch, yaw, pitch, maxStep float32) (float32, float32) {
	dy := wrapDegrees(yaw - authYaw)
	dp := pitch - authPitch
	if err := float32(math.Hypot(float64(dy), float64(dp))); err > maxStep {
		k := maxStep / err
		yaw = wrap180(authYaw + dy*k)
		pitch = clampF(authPitch+dp*k, -aimMaxPitch, aimMaxPitch)
	}
	return yaw, pitch
}

func (a *AimAssist) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir != modules.Serverbound {
		return nil, modules.Pass
	}
	auth, ok := pk.(*packet.PlayerAuthInput)
	if !ok || auth.Tick == 0 || !finiteVec3(auth.Position) || !finiteVec3(auth.Delta) {
		return nil, modules.Pass
	}
	localID := env.LocalRuntimeID()
	if localID == 0 {
		return nil, modules.Pass
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if auth.Tick <= a.lastTick {
		return nil, modules.Pass
	}
	a.lastTick = auth.Tick

	if vals.String("mode", "Silent") == "Camera" {
		return a.handleCamera(env, auth, vals, localID)
	}
	return a.handleSilent(env, auth, vals)
}

// handleSilent rewrites the rotation of the outgoing PlayerAuthInput. Movement
// fields are left untouched and no clientbound packets are sent.
func (a *AimAssist) handleSilent(env modules.Env, auth *packet.PlayerAuthInput, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	if isBadAimState(auth.InputData) {
		a.logTicks = 0
		return nil, modules.Pass
	}
	chosen := a.selectTarget(env, auth.Position, auth.Yaw, auth.Pitch, vals)
	if chosen == nil {
		return nil, modules.Pass
	}
	aim := aimAt(auth.Position, chosen.entity, float32(vals.Float("aim_height_offset", -0.35)), float32(vals.Float("range", 12)))
	if aim == nil {
		a.hasCached = false
		return nil, modules.Pass
	}
	pitch := clampF(aim.pitch, -aimMaxPitch, aimMaxPitch)
	yaw := wrap180(aim.yaw)
	if vals.Bool("smooth_motion", true) {
		maxStep := float32(vals.Float("smooth_speed", 15))
		if maxStep < 1 {
			maxStep = 1
		}
		yaw, pitch = limitTurn(auth.Yaw, auth.Pitch, yaw, pitch, maxStep)
	}

	dyaw := wrapDegrees(yaw - auth.Yaw)
	dpitch := pitch - auth.Pitch
	if absF(dyaw) < aimMinAngleChange && absF(dpitch) < aimMinAngleChange {
		return nil, modules.Pass
	}

	cp := *auth
	cp.Pitch, cp.Yaw, cp.HeadYaw = pitch, yaw, yaw
	cp.InteractPitch, cp.InteractYaw = pitch, yaw

	a.logTicks++
	if a.logTicks <= 2 || a.logTicks%40 == 0 {
		env.Logf("debug", "aimassist(silent): target=%s dist=%.2f yaw %.1f→%.1f pitch %.1f→%.1f (tick %d)",
			chosen.entity.Username, math.Sqrt(float64(aim.distSq)), auth.Yaw, yaw, auth.Pitch, pitch, auth.Tick)
	}
	return []packet.Packet{&cp}, modules.Replace
}

// handleCamera aims by teleporting the client: predicted next-tick position +
// aim rotation (MovePlayer TELEPORT) and predicted velocity (SetActorMotion).
func (a *AimAssist) handleCamera(env modules.Env, auth *packet.PlayerAuthInput, vals modules.Values, localID uint64) ([]packet.Packet, modules.Verdict) {
	// A teleport was already sent for this tick (or an older one is still the
	// newest): wait for the next client tick.
	if a.aimTick != 0 && auth.Tick <= a.aimTick {
		return nil, modules.Pass
	}
	// Teleport acknowledgements from the client are not aimed at.
	if auth.InputData.Load(packet.InputFlagHandledTeleport) {
		a.remember(auth, false)
		return nil, modules.Pass
	}

	drag := float32(aimDragAir)
	onGround := auth.InputData.Load(packet.InputFlagVerticalCollision) && auth.Delta.Y() <= 0 &&
		!auth.InputData.Load(packet.InputFlagStartJumping)
	if onGround && a.hasPrev && auth.Position.Y() > a.lastPos.Y()+0.001 {
		onGround = false // stepping up a block
	}
	if onGround {
		drag = aimDragGround
	}
	// Horizontal collision or swimming/flying: skip this tick.
	if auth.InputData.Load(packet.InputFlagHorizontalCollision) || isBadAimState(auth.InputData) {
		a.remember(auth, onGround)
		return nil, modules.Pass
	}
	// Very large deltas (knockback, explosions, server-side pushes) are not
	// predicted: let the client handle such a tick on its own.
	if math.Hypot(float64(auth.Delta.X()), float64(auth.Delta.Z())) > aimMaxDeltaHorizontal || absF(auth.Delta.Y()) > aimMaxDeltaVertical {
		a.remember(auth, onGround)
		return nil, modules.Pass
	}

	// Horizontal acceleration since the previous tick (absorbs prediction drift).
	corrX, corrZ := a.correction(auth, onGround)
	a.remember(auth, onGround)

	chosen := a.selectTarget(env, auth.Position, auth.Yaw, auth.Pitch, vals)
	if chosen == nil {
		return nil, modules.Pass
	}

	// Predict the next movement tick: position += velocity, then velocity is
	// updated with drag and gravity, the same way the client integrates it.
	vx := corrX + auth.Delta.X()
	vz := corrZ + auth.Delta.Z()
	vy := auth.Delta.Y()
	predPos := auth.Position
	if onGround {
		predPos = predPos.Add(mgl32.Vec3{vx, 0, vz})
	} else {
		predPos = predPos.Add(mgl32.Vec3{vx, vy, vz})
		vy = (vy - aimGravity) * aimDragY
	}
	predVel := mgl32.Vec3{vx * drag, vy, vz * drag}
	if !finiteVec3(predPos) || !finiteVec3(predVel) || predPos.Sub(auth.Position).Len() > aimMaxPredictLength {
		return nil, modules.Pass
	}

	maxRange := float32(vals.Float("range", 12))
	aimHeight := float32(vals.Float("aim_height_offset", -0.35))
	aim := aimAt(predPos, chosen.entity, aimHeight, maxRange)
	if aim == nil {
		a.hasCached = false
		return nil, modules.Pass
	}
	_ = vals.Bool("raycast", true) // needs world block data; targets count as visible

	pitch := clampF(aim.pitch, -aimMaxPitch, aimMaxPitch)
	yaw := wrap180(aim.yaw)
	if vals.Bool("smooth_motion", false) {
		maxStep := float32(vals.Float("smooth_speed", 15))
		if maxStep < 1 {
			maxStep = 1
		}
		yaw, pitch = limitTurn(auth.Yaw, auth.Pitch, yaw, pitch, maxStep)
	}

	dyaw := wrapDegrees(yaw - auth.Yaw)
	dpitch := pitch - auth.Pitch
	if absF(dyaw) < aimMinAngleChange && absF(dpitch) < aimMinAngleChange {
		return nil, modules.Pass
	}

	nextTick := auth.Tick + 1
	teleport := &packet.MovePlayer{
		EntityRuntimeID:       localID,
		Position:              predPos,
		Pitch:                 pitch,
		Yaw:                   yaw,
		HeadYaw:               yaw,
		Mode:                  packet.MoveModeTeleport,
		OnGround:              onGround,
		RiddenEntityRuntimeID: 0,
		TeleportData:          protocol.Option(protocol.TeleportData{TeleportCause: packet.TeleportCauseCommand}),
		Tick:                  nextTick,
	}
	motion := &packet.SetActorMotion{
		EntityRuntimeID: localID,
		Velocity:        predVel,
		Tick:            nextTick,
	}
	if err := env.SendToClient(teleport); err != nil {
		env.Logf("error", "aimassist: send teleport: %v", err)
		return nil, modules.Pass
	}
	if err := env.SendToClient(motion); err != nil {
		env.Logf("error", "aimassist: send motion: %v", err)
	}
	a.aimTick = auth.Tick

	a.logTicks++
	if a.logTicks <= 2 || a.logTicks%40 == 0 {
		env.Logf("debug", "aimassist(camera): target=%s dist=%.2f me=(%.2f,%.2f,%.2f) target=(%.2f,%.2f,%.2f) yaw %.1f→%.1f pitch %.1f→%.1f (tick %d)",
			chosen.entity.Username, math.Sqrt(float64(aim.distSq)),
			auth.Position[0], auth.Position[1], auth.Position[2],
			chosen.entity.Pos[0], chosen.entity.Pos[1], chosen.entity.Pos[2],
			auth.Yaw, yaw, auth.Pitch, pitch, auth.Tick)
	}
	return nil, modules.Pass
}

func finiteVec3(v mgl32.Vec3) bool {
	return !math.IsNaN(float64(v[0])) && !math.IsInf(float64(v[0]), 0) &&
		!math.IsNaN(float64(v[1])) && !math.IsInf(float64(v[1]), 0) &&
		!math.IsNaN(float64(v[2])) && !math.IsInf(float64(v[2]), 0)
}

func clampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func absF(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

package combat

import (
	"math"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// AimAssist silently aims the player at the nearest visible target.
//
// It works the way the client itself would: every serverbound PlayerAuthInput
// is used to predict the next movement tick, and a client-side teleport is sent
// back to the Minecraft client (MovePlayer TELEPORT with the COMMAND cause and
// the predicted position + aim rotation, immediately followed by a
// SetActorMotion with the predicted velocity). The client's camera turns to the
// target and the client's next PlayerAuthInput carries that rotation to the
// server, so the server sees a normal, consistent movement update.
//
// With Smooth Motion off the rotation snaps to the target on the next tick.
// With Smooth Motion on the turn is rate-limited (Smooth Speed degrees per
// tick) instead of snapping.
type AimAssist struct {
	mu sync.Mutex

	lastTick uint64 // tick of the PlayerAuthInput handled last
	aimTick  uint64 // tick for which a client teleport was already sent

	cachedID  uint64
	hasCached bool

	// Previous tick state, used for the movement correction and the step-up check.
	prevTick     uint64
	hasPrev      bool
	lastPos      mgl32.Vec3
	lastDelta    mgl32.Vec3
	lastOnGround bool

	logTicks int
}

// remember stores the tick state of the current PlayerAuthInput.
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

func (*AimAssist) Name() string     { return "AimAssist" }
func (*AimAssist) Category() string { return "Combat" }
func (*AimAssist) Description() string {
	return "Aims at the nearest player inside Range: predicts your next movement tick and sends the Minecraft client a teleport (MovePlayer TELEPORT + SetActorMotion) with the predicted position and the rotation to the target, so the server sees a normal movement update. Target Single keeps the current target; Smooth Motion limits the turn to Smooth Speed deg/tick instead of snapping. Raycast needs world block data and is currently ignored (assumes a clear line of sight)."
}
func (*AimAssist) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "range", Label: "Range", Type: modules.TypeFloat, Default: 12, Min: 2, Max: 32, Step: 0.5},
		{Key: "target_single", Label: "Target Single", Type: modules.TypeBool, Default: false},
		{Key: "raycast", Label: "Raycast", Type: modules.TypeBool, Default: true},
		{Key: "players_only", Label: "Players Only", Type: modules.TypeBool, Default: true},
		{Key: "aim_height_offset", Label: "Aim Height Offset", Type: modules.TypeFloat, Default: -0.35, Min: -1.2, Max: 0.4, Step: 0.05},
		{Key: "smooth_motion", Label: "Smooth Motion", Type: modules.TypeBool, Default: false},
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
	aimMinAngleChange     = 0.05 // degrees; smaller changes do not send a teleport
	aimCacheBonus         = 2.0  // degrees; hysteresis that keeps the current target
	aimMaxPitch           = 89.9
)

// wrap180 wraps an angle in degrees into [-180, 180).
func wrap180(a float32) float32 {
	return wrapDegrees(a)
}

func wrapDegrees(d float32) float32 {
	d = float32(math.Mod(float64(d)+180, 360))
	if d < 0 {
		d += 360
	}
	return d - 180
}

func isBadAimState(in protocol.InputFlags) bool {
	// Arlen skips aiming while swimming, gliding, flying or riding a vehicle.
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
	return &aimCandidate{entity: target, angle: 0, distSq: distSq, pitch: pitch, yaw: yaw}
}

// angleError returns the angular distance between the aim candidate's rotation
// and the client's current rotation, in degrees.
func angleError(c *aimCandidate, yaw, pitch float32) float32 {
	dy := wrapDegrees(c.yaw - yaw)
	dp := c.pitch - pitch
	return float32(math.Hypot(float64(dy), float64(dp)))
}

// betterCandidate reports whether a is preferred over b: smaller angular error
// first, then smaller distance (same ordering as the reference implementation).
func betterCandidate(a, b *aimCandidate) bool {
	if b == nil {
		return true
	}
	if a.angle != b.angle {
		return a.angle < b.angle
	}
	return a.distSq < b.distSq
}

func (a *AimAssist) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir != modules.Serverbound {
		return nil, modules.Pass
	}
	auth, ok := pk.(*packet.PlayerAuthInput)
	if !ok {
		return nil, modules.Pass
	}
	localID := env.LocalRuntimeID()
	if localID == 0 || auth.Tick == 0 || !finiteVec3(auth.Position) || !finiteVec3(auth.Delta) {
		return nil, modules.Pass
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if auth.Tick <= a.lastTick {
		return nil, modules.Pass
	}
	a.lastTick = auth.Tick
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
	// predicted: let the client handle such a tick on its own instead of
	// fighting it with a teleport.
	if math.Hypot(float64(auth.Delta.X()), float64(auth.Delta.Z())) > aimMaxDeltaHorizontal || absF(auth.Delta.Y()) > aimMaxDeltaVertical {
		a.remember(auth, onGround)
		return nil, modules.Pass
	}

	// Horizontal acceleration since the previous tick (absorbs prediction drift).
	corrX, corrZ := a.correction(auth, onGround)
	a.remember(auth, onGround)

	// --- target selection -------------------------------------------------
	maxRange := float32(vals.Float("range", 12))
	aimHeight := float32(vals.Float("aim_height_offset", -0.35))
	targetSingle := vals.Bool("target_single", false)
	players := env.Entities().Players()

	var cached *aimCandidate
	var best *aimCandidate
	for _, p := range players {
		c := aimAt(auth.Position, p, aimHeight, maxRange)
		if c == nil {
			continue
		}
		if a.hasCached && p.RuntimeID == a.cachedID {
			cached = c
		}
		c.angle = angleError(c, auth.Yaw, auth.Pitch)
		if betterCandidate(c, best) {
			best = c
		}
	}
	if best == nil {
		a.hasCached = false
		a.logTicks = 0
		return nil, modules.Pass
	}
	if cached != nil {
		cached.angle = angleError(cached, auth.Yaw, auth.Pitch)
	}
	chosen := best
	if cached != nil && (targetSingle || cached.angle <= best.angle+aimCacheBonus) {
		chosen = cached
	}
	a.cachedID, a.hasCached = chosen.entity.RuntimeID, true

	// --- predict the next movement tick -----------------------------------
	// One tick (k = 1): position += velocity, then velocity is updated with
	// drag and gravity, the same way the client integrates its movement.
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
	if !finiteVec3(predPos) || !finiteVec3(predVel) {
		return nil, modules.Pass
	}
	if predPos.Sub(auth.Position).Len() > aimMaxPredictLength {
		return nil, modules.Pass
	}

	// Aim from the predicted position at the target's aim point.
	aim := aimAt(predPos, chosen.entity, aimHeight, maxRange)
	if aim == nil {
		a.hasCached = false
		return nil, modules.Pass
	}
	// Raycast would need world block data; without it the target counts as
	// visible (rays through walls are not filtered).
	_ = vals.Bool("raycast", true)

	pitch := clampF(aim.pitch, -aimMaxPitch, aimMaxPitch)
	yaw := wrap180(aim.yaw)

	// Smooth Motion: limit how far the aim may turn per tick.
	if vals.Bool("smooth_motion", false) {
		maxStep := float32(vals.Float("smooth_speed", 15))
		if maxStep < 1 {
			maxStep = 1
		}
		dy := wrapDegrees(yaw - auth.Yaw)
		dp := pitch - auth.Pitch
		if err := float32(math.Hypot(float64(dy), float64(dp))); err > maxStep {
			k := maxStep / err
			yaw = wrap180(auth.Yaw + dy*k)
			pitch = clampF(auth.Pitch+dp*k, -aimMaxPitch, aimMaxPitch)
		}
	}

	// Nothing to do when the client already looks (almost) there.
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
		env.Logf("debug", "aimassist: target=%s dist=%.2f me=(%.2f,%.2f,%.2f) target=(%.2f,%.2f,%.2f) yaw %.1f→%.1f pitch %.1f→%.1f (tick %d)",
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

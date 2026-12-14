package modules

import (
	"math"
	"sync"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// PlayerState is the shared, thread-safe view of the local player's latest
// state. The relay updates it from the packets that actually go over the wire
// (after the module pipeline for serverbound packets, after injection for
// clientbound ones), so "position" and "rotation" mean "what the server/client
// currently knows".
type PlayerState struct {
	mu       sync.Mutex
	pos      mgl32.Vec3
	hasPos   bool
	pitch    float32
	yaw      float32
	headYaw  float32
	motion   mgl32.Vec3
	delta    mgl32.Vec3
	tick     uint64
	seq      uint64
	onGround bool
	sneaking bool
	swimming bool
}

// NewPlayerState returns an empty state.
func NewPlayerState() *PlayerState { return &PlayerState{} }

// ObserveServerbound updates the state from a raw packet sent by the Minecraft
// client (PlayerAuthInput or a serverbound MovePlayer teleport), before any
// module rewrites it.
func (s *PlayerState) ObserveServerbound(pk packet.Packet) {
	switch p := pk.(type) {
	case *packet.PlayerAuthInput:
		s.mu.Lock()
		s.pos = p.Position
		s.hasPos = true
		// CameraOrientation is the authoritative camera forward vector. On
		// Bedrock the Pitch/Yaw fields can be the body rotation (which lags
		// behind the camera / differs from the actual view), so prefer the
		// camera vector whenever it is present and non-zero; fall back to the
		// rotation fields otherwise.
		cam := p.CameraOrientation
		if finiteVec3(cam) && cam.LenSqr() > 1e-8 {
			horiz := float32(math.Sqrt(float64(cam.X()*cam.X() + cam.Z()*cam.Z())))
			yaw := float32(math.Atan2(float64(-cam.X()), float64(cam.Z())) * 180 / math.Pi)
			pitch := float32(-math.Atan2(float64(cam.Y()), float64(horiz)) * 180 / math.Pi)
			s.pitch, s.yaw, s.headYaw = pitch, yaw, yaw
		} else {
			s.pitch, s.yaw, s.headYaw = p.Pitch, p.Yaw, p.HeadYaw
		}
		s.delta = p.Delta
		s.tick = p.Tick
		s.seq++
		s.onGround = p.InputData.Load(packet.InputFlagVerticalCollision) &&
			p.Delta.Y() <= 0.001 && !p.InputData.Load(packet.InputFlagStartJumping)
		s.sneaking = p.InputData.Load(packet.InputFlagSneaking)
		if p.InputData.Load(packet.InputFlagStopSwimming) {
			s.swimming = false
		}
		if p.InputData.Load(packet.InputFlagStartSwimming) {
			s.swimming = true
		}
		s.mu.Unlock()
	case *packet.MovePlayer:
		s.mu.Lock()
		s.pos = p.Position
		s.hasPos = true
		s.pitch, s.yaw, s.headYaw = p.Pitch, p.Yaw, p.HeadYaw
		s.seq++
		s.mu.Unlock()
	}
}

func finiteVec3(v mgl32.Vec3) bool {
	for i := 0; i < 3; i++ {
		f := float64(v[i])
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
	}
	return true
}

// ObserveClientbound updates the state from a packet sent to the Minecraft
// client (SetActorMotion of the local player, or a MovePlayer teleport).
func (s *PlayerState) ObserveClientbound(pk packet.Packet, localRuntimeID uint64) {
	switch p := pk.(type) {
	case *packet.SetActorMotion:
		if p.EntityRuntimeID != localRuntimeID || localRuntimeID == 0 {
			return
		}
		s.mu.Lock()
		s.motion = p.Velocity
		s.mu.Unlock()
	case *packet.MovePlayer:
		if p.EntityRuntimeID != localRuntimeID || localRuntimeID == 0 {
			return
		}
		s.mu.Lock()
		s.pos = p.Position
		s.hasPos = true
		s.pitch, s.yaw, s.headYaw = p.Pitch, p.Yaw, p.HeadYaw
		s.mu.Unlock()
	}
}

// Position returns the last known position of the local player.
func (s *PlayerState) Position() (mgl32.Vec3, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pos, s.hasPos
}

// Rotation returns the last known pitch, yaw and head yaw (degrees).
func (s *PlayerState) Rotation() (pitch, yaw, headYaw float32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pitch, s.yaw, s.headYaw
}

// Motion returns the client-side velocity last applied to the local player.
func (s *PlayerState) Motion() mgl32.Vec3 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.motion
}

// Delta returns the last PlayerAuthInput delta (movement since the previous tick).
func (s *PlayerState) Delta() mgl32.Vec3 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.delta
}

// Tick returns the last PlayerAuthInput tick (the server tick echoed by the client).
func (s *PlayerState) Tick() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tick
}

// OnGround reports whether the last forwarded PlayerAuthInput had the vertical
// collision flag set.
func (s *PlayerState) OnGround() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.onGround
}

// Sneaking reports whether the last PlayerAuthInput had the sneaking flag set.
func (s *PlayerState) Sneaking() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sneaking
}

// Swimming reports whether the player is currently swimming (tracks the
// START_SWIMMING / STOP_SWIMMING input flags like the game does).
func (s *PlayerState) Swimming() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.swimming
}

// Seq returns a counter that increments on every local movement/rotation
// sample (PlayerAuthInput / serverbound MovePlayer). The overlay uses it to
// tell a real local tick sample from snapshots published for entity packets.
func (s *PlayerState) Seq() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seq
}

// EntityStaleAfter is how long a tracked entity may go without an update before
// it is ignored as a target.
const EntityStaleAfter = 15 * time.Second

// TrackedEntity is another entity (player or mob/item actor) seen by the client.
type TrackedEntity struct {
	RuntimeID uint64
	Username  string
	IsPlayer  bool
	Pos       mgl32.Vec3
	// Velocity is the last observed per-tick movement delta (blocks/tick).
	Velocity mgl32.Vec3
	Pitch    float32
	Yaw      float32
	// UpdateSeq increments whenever the position is updated by a packet, so
	// the overlay can feed only real samples into its smoothing.
	UpdateSeq uint64
	lastSeen  time.Time
}

// EntityTracker follows the entities around the local player using the
// clientbound AddPlayer / AddActor / MovePlayer / MoveActorAbsolute /
// MoveActorDelta / RemoveActor packets.
type EntityTracker struct {
	mu       sync.Mutex
	entities map[uint64]*TrackedEntity
}

// NewEntityTracker returns an empty tracker.
func NewEntityTracker() *EntityTracker {
	return &EntityTracker{entities: map[uint64]*TrackedEntity{}}
}

// moveEntity updates an entity's position and records its per-tick velocity.
func (t *EntityTracker) moveEntity(id uint64, pos mgl32.Vec3, now time.Time) {
	e, ok := t.entities[id]
	if !ok {
		return
	}
	e.Velocity = pos.Sub(e.Pos)
	e.Pos = pos
	e.UpdateSeq++
	e.lastSeen = now
}

// ObserveClientbound feeds a clientbound packet into the tracker. The local
// player's own entity is ignored.
func (t *EntityTracker) ObserveClientbound(pk packet.Packet, localRuntimeID uint64) {
	switch p := pk.(type) {
	case *packet.AddPlayer:
		if p.EntityRuntimeID == localRuntimeID || p.EntityRuntimeID == 0 {
			return
		}
		t.mu.Lock()
		// AddPlayer carries the spawn position at the player's feet, while
		// all later player movement packets (MovePlayer / MoveActor*) carry the
		// eye position. Store players uniformly at eye level so ESP can place
		// their 1.8-block box from eye-1.62 to eye+0.18.
		pos := p.Position.Add(mgl32.Vec3{0, 1.62, 0})
		t.entities[p.EntityRuntimeID] = &TrackedEntity{
			RuntimeID: p.EntityRuntimeID,
			Username:  p.Username,
			IsPlayer:  true,
			Pos:       pos,
			Pitch:     p.Pitch,
			Yaw:       p.Yaw,
			UpdateSeq: 1,
			lastSeen:  time.Now(),
		}
		t.mu.Unlock()
	case *packet.AddActor:
		if p.EntityRuntimeID == localRuntimeID || p.EntityRuntimeID == 0 {
			return
		}
		now := time.Now()
		t.mu.Lock()
		t.entities[p.EntityRuntimeID] = &TrackedEntity{
			RuntimeID: p.EntityRuntimeID,
			Pos:       p.Position,
			Velocity:  p.Velocity,
			Pitch:     p.Pitch,
			Yaw:       p.Yaw,
			UpdateSeq: 1,
			lastSeen:  now,
		}
		t.mu.Unlock()
	case *packet.MovePlayer:
		if p.EntityRuntimeID == localRuntimeID || p.EntityRuntimeID == 0 {
			return
		}
		t.mu.Lock()
		if e, ok := t.entities[p.EntityRuntimeID]; ok {
			e.Velocity = p.Position.Sub(e.Pos)
			e.Pos = p.Position
			e.Pitch = p.Pitch
			e.Yaw = p.Yaw
			e.UpdateSeq++
			e.lastSeen = time.Now()
		}
		t.mu.Unlock()
	case *packet.MoveActorAbsolute:
		// Current protocol versions move other players and entities with
		// MoveActorAbsolute rather than MovePlayer.
		if p.EntityRuntimeID == localRuntimeID || p.EntityRuntimeID == 0 {
			return
		}
		t.mu.Lock()
		t.moveEntity(p.EntityRuntimeID, p.Position, time.Now())
		t.mu.Unlock()
	case *packet.MoveActorDelta:
		// MoveActorDelta carries only the position components that changed.
		if p.EntityRuntimeID == localRuntimeID || p.EntityRuntimeID == 0 {
			return
		}
		t.mu.Lock()
		if e, ok := t.entities[p.EntityRuntimeID]; ok {
			pos := e.Pos
			if v, has := p.PositionX.Value(); has {
				pos[0] = v
			}
			if v, has := p.PositionY.Value(); has {
				pos[1] = v
			}
			if v, has := p.PositionZ.Value(); has {
				pos[2] = v
			}
			t.moveEntity(p.EntityRuntimeID, pos, time.Now())
		}
		t.mu.Unlock()
	case *packet.RemoveActor:
		t.mu.Lock()
		delete(t.entities, uint64(p.EntityUniqueID))
		t.mu.Unlock()
	}
}

// Clear forgets every tracked entity.
func (t *EntityTracker) Clear() {
	t.mu.Lock()
	t.entities = map[uint64]*TrackedEntity{}
	t.mu.Unlock()
}

// Players returns a snapshot of the currently known, non-stale players.
func (t *EntityTracker) Players() []TrackedEntity {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	out := make([]TrackedEntity, 0, len(t.entities))
	for _, e := range t.entities {
		if !e.IsPlayer || now.Sub(e.lastSeen) > EntityStaleAfter {
			continue
		}
		out = append(out, *e)
	}
	return out
}

// Entities returns a snapshot of every currently known, non-stale entity
// (players and non-player actors), used by the overlay ESP All Objects mode.
func (t *EntityTracker) Entities() []TrackedEntity {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	out := make([]TrackedEntity, 0, len(t.entities))
	for _, e := range t.entities {
		if now.Sub(e.lastSeen) > EntityStaleAfter {
			continue
		}
		out = append(out, *e)
	}
	return out
}

// BestTarget returns the nearest player whose eye position is inside the given
// FOV cone (full angle in degrees) around yaw, within maxRange blocks of eye.
func (t *EntityTracker) BestTarget(eye mgl32.Vec3, yaw, maxRange, fov float32) (TrackedEntity, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	var (
		best     TrackedEntity
		bestDist = float32(math.MaxFloat32)
		found    bool
	)
	for _, e := range t.entities {
		if !e.IsPlayer || e.Username == "" || now.Sub(e.lastSeen) > EntityStaleAfter {
			continue
		}
		targetEye := e.Pos.Add(mgl32.Vec3{0, 1.62, 0})
		dist := float32(targetEye.Sub(eye).Len())
		if dist < 0.01 || dist > maxRange {
			continue
		}
		_, targetYaw, _ := RotationTo(eye, targetEye)
		if Abs32(angleDiff(yaw, targetYaw)) > fov/2 {
			continue
		}
		if dist < bestDist {
			best, bestDist, found = *e, dist, true
		}
	}
	return best, found
}

// RotationTo is the aim maths used by AimAssist: given the eye position of the
// shooter and the position to aim at, it returns the pitch, yaw and head yaw
// (in degrees) that look from one to the other.
func RotationTo(from, to mgl32.Vec3) (pitch, yaw, headYaw float32) {
	dx := to[0] - from[0]
	dy := to[1] - from[1]
	dz := to[2] - from[2]
	horizontal := math.Sqrt(float64(dx*dx + dz*dz))
	yaw = float32(math.Atan2(float64(-dx), float64(dz)) * 180 / math.Pi)
	pitch = float32(-math.Atan2(float64(dy), horizontal) * 180 / math.Pi)
	return pitch, yaw, yaw
}

// angleDiff returns a-b wrapped into [-180, 180].
func angleDiff(a, b float32) float32 {
	d := math.Mod(float64(b-a), 360)
	if d > 180 {
		d -= 360
	}
	if d < -180 {
		d += 360
	}
	return float32(d)
}

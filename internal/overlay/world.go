// Package overlay implements the external transparent Windows overlay that is
// drawn on top of the Minecraft window: ESP boxes (classic style), HUD elements
// (Watermark, ArrayList, Coordinates). The overlay reads the world snapshot
// published by the relay (local player position / rotation and tracked
// entities) and the module manager (settings and enabled modules); it never
// modifies game packets.
package overlay

import (
	"math"
	"sync"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"kaxiom/internal/modules"
)

// World is the snapshot of one relay session rendered by the overlay.
type World struct {
	HasLocal bool
	Pos      mgl32.Vec3
	Yaw      float32
	Pitch    float32
	// Players holds all tracked entities (players and non-player actors).
	Players []modules.TrackedEntity
}

// tickDuration is the expected time between two movement updates (20 TPS).
const tickDuration = 50 * time.Millisecond

type vecChannel struct {
	prev, cur mgl32.Vec3
	prevT     time.Time
	curT      time.Time
	inited    bool
}

type angleChannel struct {
	prev, cur float32
	prevT     time.Time
	curT      time.Time
	inited    bool
}

type localTrack struct {
	pos   vecChannel
	yaw   angleChannel
	pitch angleChannel
}

type entityTrack struct {
	ent   modules.TrackedEntity
	pos   vecChannel
	vel   mgl32.Vec3
	velT  time.Time
	hasVe bool
}

// Store is the thread-safe hand-off between the relay goroutines (writers) and
// the overlay render loop (reader). It smooths movement between network ticks:
// every position and rotation channel keeps its previous and current value with
// timestamps, and GetAt extrapolates slightly past the latest sample so the
// 60 fps overlay stays glued to the game camera instead of stepping at 20 Hz.
type Store struct {
	mu      sync.Mutex
	hasLoc  bool
	local   localTrack
	players map[uint64]*entityTrack
}

// NewStore returns an empty world store.
func NewStore() *Store { return &Store{players: map[uint64]*entityTrack{}} }

// Set replaces the current snapshot using the current time.
func (s *Store) Set(w World) { s.SetAt(w, time.Now()) }

// SetAt replaces the current snapshot with an explicit timestamp (tests).
func (s *Store) SetAt(w World, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players == nil {
		s.players = map[uint64]*entityTrack{}
	}
	if !w.HasLocal {
		s.hasLoc = false
		s.local = localTrack{}
	} else {
		if !s.hasLoc {
			s.hasLoc = true
			s.local = localTrack{
				pos:   initVec(w.Pos, now),
				yaw:   initAngle(w.Yaw, now),
				pitch: initAngle(w.Pitch, now),
			}
		} else {
			updateVec(&s.local.pos, w.Pos, now)
			updateAngle(&s.local.yaw, w.Yaw, now)
			updateAngle(&s.local.pitch, w.Pitch, now)
		}
	}

	next := make(map[uint64]*entityTrack, len(w.Players))
	for _, p := range w.Players {
		tr := s.players[p.RuntimeID]
		if tr == nil {
			tr = &entityTrack{pos: initVec(p.Pos, now)}
			next[p.RuntimeID] = tr
		} else {
			updateVec(&tr.pos, p.Pos, now)
			next[p.RuntimeID] = tr
		}
		tr.ent = p
	}
	s.players = next
}

// Clear forgets the snapshot (no session).
func (s *Store) Clear() {
	s.mu.Lock()
	s.hasLoc = false
	s.local = localTrack{}
	s.players = map[uint64]*entityTrack{}
	s.mu.Unlock()
}

// Get returns the interpolated snapshot for the current time.
func (s *Store) Get() World { return s.GetAt(time.Now()) }

// GetAt returns the snapshot extrapolated to now from the last two samples of
// every channel.
func (s *Store) GetAt(now time.Time) World {
	s.mu.Lock()
	defer s.mu.Unlock()
	var w World
	if s.hasLoc {
		w.HasLocal = true
		w.Pos = sampleVec(&s.local.pos, now)
		w.Yaw = sampleAngle(&s.local.yaw, now)
		w.Pitch = sampleAngle(&s.local.pitch, now)
	}
	if len(s.players) > 0 {
		w.Players = make([]modules.TrackedEntity, 0, len(s.players))
		for _, tr := range s.players {
			e := tr.ent
			e.Pos = sampleVec(&tr.pos, now)
			if tr.pos.inited {
				dt := tr.pos.curT.Sub(tr.pos.prevT)
				if dt > 0 {
					// Per-tick velocity derived from the last two samples
					// (scale to a 50 ms tick).
					v := tr.pos.cur.Sub(tr.pos.prev).Mul(float32(tickDuration) / float32(dt))
					e.Velocity = v
				} else {
					e.Velocity = mgl32.Vec3{}
				}
			}
			w.Players = append(w.Players, e)
		}
	}
	return w
}

func initVec(v mgl32.Vec3, now time.Time) vecChannel {
	return vecChannel{prev: v, cur: v, prevT: now, curT: now, inited: true}
}

func initAngle(v float32, now time.Time) angleChannel {
	return angleChannel{prev: v, cur: v, prevT: now, curT: now, inited: true}
}

// updateVec records a new sample. A changed value shifts prev→cur; an
// unchanged value arriving at least 0.6 of the last interval later counts as a
// new stationary tick, which zeroes the velocity (so a player that stopped
// moving does not keep drifting in the extrapolated render).
func updateVec(c *vecChannel, v mgl32.Vec3, now time.Time) {
	if !c.inited {
		*c = initVec(v, now)
		return
	}
	if vecDiff(c.cur, v) > 1e-5 {
		c.prev, c.prevT = c.cur, c.curT
		c.cur, c.curT = v, now
		return
	}
	dt := c.curT.Sub(c.prevT)
	if dt > 0 && now.Sub(c.curT) > dt*3/5 {
		c.prev, c.prevT = c.cur, c.curT
		c.curT = now
	}
}

func updateAngle(c *angleChannel, v float32, now time.Time) {
	if !c.inited {
		*c = initAngle(v, now)
		return
	}
	if math.Abs(wrapDeg(float64(v-c.cur))) > 0.01 {
		c.prev, c.prevT = c.cur, c.curT
		c.cur, c.curT = v, now
		return
	}
	dt := c.curT.Sub(c.prevT)
	if dt > 0 && now.Sub(c.curT) > dt*3/5 {
		c.prev, c.prevT = c.cur, c.curT
		c.curT = now
	}
}

func vecDiff(a, b mgl32.Vec3) float32 {
	d := a.Sub(b)
	if d[0] < 0 {
		d[0] = -d[0]
	}
	if d[1] < 0 {
		d[1] = -d[1]
	}
	if d[2] < 0 {
		d[2] = -d[2]
	}
	return d[0] + d[1] + d[2]
}

// extrapolationFraction returns how far past the current sample to
// extrapolate, in units of the last interval. It is 0 when there is no
// previous sample yet, grows linearly with time since curT up to 1.0, and
// returns -1 when the stream went silent for too long (then the current value
// is held without extrapolation).
func extrapolationFraction(cPrevT, cCurT, now time.Time) (float32, bool) {
	if cPrevT.IsZero() || cCurT.IsZero() || !now.After(cCurT) {
		return 0, true
	}
	dt := cCurT.Sub(cPrevT)
	if dt <= 0 {
		return 0, true
	}
	f := float32(now.Sub(cCurT)) / float32(dt)
	if f > 1.25 {
		return 0, false // stream stopped: hold the current value
	}
	if f > 1 {
		f = 1
	}
	return f, true
}

func sampleVec(c *vecChannel, now time.Time) mgl32.Vec3 {
	if !c.inited {
		return c.cur
	}
	f, ok := extrapolationFraction(c.prevT, c.curT, now)
	if !ok || f <= 0 {
		return c.cur
	}
	return c.cur.Add(c.cur.Sub(c.prev).Mul(f))
}

func sampleAngle(c *angleChannel, now time.Time) float32 {
	if !c.inited {
		return c.cur
	}
	f, ok := extrapolationFraction(c.prevT, c.curT, now)
	if !ok || f <= 0 {
		return c.cur
	}
	dyaw := wrapDeg(float64(c.cur - c.prev))
	return c.cur + float32(dyaw)*f
}

// Camera projects 3D world points onto the 2D overlay.
type Camera struct {
	Eye        mgl32.Vec3
	Yaw, Pitch float32
	W, H       int
	VFOV       float64 // vertical field of view in degrees
}

const (
	eyeHeight   = 1.62
	defaultVFOV = 60.0 // Bedrock default vertical FOV
	cameraFar   = 128.0
	cameraNear  = 0.05
)

// NewCamera builds the camera for a world snapshot, an overlay size and the
// vertical field of view from the ESP module (Bedrock's FOV slider value).
func NewCamera(w World, width, height int, vfov float64) Camera {
	if vfov < 5 {
		vfov = defaultVFOV
	}
	if vfov > 130 {
		vfov = 130
	}
	return Camera{
		Eye:   w.Pos.Add(mgl32.Vec3{0, eyeHeight, 0}),
		Yaw:   w.Yaw,
		Pitch: w.Pitch,
		W:     width,
		H:     height,
		VFOV:  vfov,
	}
}

// axes returns the camera basis: right, up and forward unit vectors.
func (c Camera) axes() (right, up, forward mgl32.Vec3) {
	yaw := float64(c.Yaw) * math.Pi / 180
	pitch := float64(c.Pitch) * math.Pi / 180
	sy, cy := float32(math.Sin(yaw)), float32(math.Cos(yaw))
	sp, cp := float32(math.Sin(pitch)), float32(math.Cos(pitch))
	forward = mgl32.Vec3{-sy * cp, -sp, cy * cp}
	right = mgl32.Vec3{-cy, 0, -sy}
	up = mgl32.Vec3{-sy * sp, cp, cy * sp}
	return
}

// Project returns the overlay pixel coordinates of p and its depth along the
// view direction. ok is false when p is behind the camera or beyond the far
// plane (128 blocks, matching the ESP projection matrix).
func (c Camera) Project(p mgl32.Vec3) (sx, sy, depth float64, ok bool) {
	if c.W <= 0 || c.H <= 0 {
		return 0, 0, 0, false
	}
	right, up, forward := c.axes()
	rel := p.Sub(c.Eye)
	xr := float64(rel.Dot(right))
	yr := float64(rel.Dot(up))
	zf := float64(rel.Dot(forward))
	if zf <= cameraNear || zf > cameraFar {
		return 0, 0, zf, false
	}
	tanV := math.Tan(c.VFOV * math.Pi / 360)
	aspect := float64(c.W) / float64(c.H)
	tanH := tanV * aspect
	ndcX := xr / (zf * tanH)
	ndcY := yr / (zf * tanV)
	return (0.5 + 0.5*ndcX) * float64(c.W), (0.5 - 0.5*ndcY) * float64(c.H), zf, true
}

// wrapDeg wraps an angle in degrees into [-180, 180).
func wrapDeg(d float64) float64 {
	d = math.Mod(d+180, 360)
	if d < 0 {
		d += 360
	}
	return d - 180
}

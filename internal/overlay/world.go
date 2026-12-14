// Package overlay implements the external transparent Windows overlay that is
// drawn on top of the Minecraft window: ESP boxes, name tags, HUD (watermark,
// enabled module list, coordinates) and an interactive ClickGUI opened with
// Right Shift. The overlay reads the world snapshot published by the relay
// (local player position / rotation and tracked other players) and the module
// manager (settings and enabled modules); it never modifies game packets.
package overlay

import (
	"math"
	"sync"

	"github.com/go-gl/mathgl/mgl32"

	"kaxiom/internal/modules"
)

// World is the snapshot of one relay session rendered by the overlay.
type World struct {
	HasLocal bool
	Pos      mgl32.Vec3
	Yaw      float32
	Pitch    float32
	Players  []modules.TrackedEntity
}

// Store is the thread-safe hand-off between the relay goroutines (writers) and
// the overlay render loop (reader).
type Store struct {
	mu sync.RWMutex
	w  World
}

// NewStore returns an empty world store.
func NewStore() *Store { return &Store{} }

// Set replaces the current snapshot.
func (s *Store) Set(w World) {
	s.mu.Lock()
	s.w = w
	s.mu.Unlock()
}

// Clear forgets the snapshot (no session).
func (s *Store) Clear() { s.Set(World{}) }

// Get returns the current snapshot without copying Players (the slice is
// treated as immutable once stored).
func (s *Store) Get() World {
	s.mu.RLock()
	w := s.w
	s.mu.RUnlock()
	return w
}

// Camera projects 3D world points onto the 2D overlay.
type Camera struct {
	Eye        mgl32.Vec3
	Yaw, Pitch float32
	W, H       int
	VFOV       float64 // vertical field of view in degrees
}

const eyeHeight = 1.62

// defaultVFOV is Minecraft's default vertical field of view (70°).
const defaultVFOV = 70.0

// NewCamera builds the camera for a world snapshot and an overlay size.
func NewCamera(w World, width, height int) Camera {
	return Camera{
		Eye:   w.Pos.Add(mgl32.Vec3{0, eyeHeight, 0}),
		Yaw:   w.Yaw,
		Pitch: w.Pitch,
		W:     width,
		H:     height,
		VFOV:  defaultVFOV,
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
// view direction. ok is false when p is behind (or too close to) the camera.
func (c Camera) Project(p mgl32.Vec3) (sx, sy, depth float64, ok bool) {
	if c.W <= 0 || c.H <= 0 {
		return 0, 0, 0, false
	}
	right, up, forward := c.axes()
	rel := p.Sub(c.Eye)
	xr := float64(rel.Dot(right))
	yr := float64(rel.Dot(up))
	zf := float64(rel.Dot(forward))
	if zf <= 0.05 {
		return 0, 0, zf, false
	}
	tanV := math.Tan(c.VFOV * math.Pi / 360)
	aspect := float64(c.W) / float64(c.H)
	tanH := tanV * aspect
	ndcX := xr / (zf * tanH)
	ndcY := yr / (zf * tanV)
	return (0.5 + 0.5*ndcX) * float64(c.W), (0.5 - 0.5*ndcY) * float64(c.H), zf, true
}

// Right returns the horizontal camera right vector (unit length).
func (c Camera) Right() mgl32.Vec3 {
	right, _, _ := c.axes()
	return right
}

// wrapDeg wraps an angle in degrees into [-180, 180).
func wrapDeg(d float64) float64 {
	d = math.Mod(d+180, 360)
	if d < 0 {
		d += 360
	}
	return d - 180
}

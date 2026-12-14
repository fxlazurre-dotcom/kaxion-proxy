// Package moduletest provides a fake modules.Env for tests of module
// implementations. It mirrors the behaviour of the relay's session environment:
// packets sent to the client/server are recorded and update the shared local
// player state, and SetModuleEnabled calls are recorded.
package moduletest

import (
	"fmt"
	"sync"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// Env is a recording modules.Env.
type Env struct {
	mu sync.Mutex

	name      string
	runtimeID uint64
	toServer  []packet.Packet
	toClient  []packet.Packet
	logs      []string
	toggled   []string

	local    *modules.PlayerState
	entities *modules.EntityTracker

	// OnSetEnabled, when set, is called from SetModuleEnabled.
	OnSetEnabled func(name string, on bool)
}

// New returns an Env for a player with the given name and runtime ID.
func New(name string, runtimeID uint64) *Env {
	return &Env{
		name:      name,
		runtimeID: runtimeID,
		local:     modules.NewPlayerState(),
		entities:  modules.NewEntityTracker(),
	}
}

func (e *Env) SendToServer(pk packet.Packet) error {
	e.mu.Lock()
	e.toServer = append(e.toServer, pk)
	e.mu.Unlock()
	e.local.ObserveServerbound(pk)
	return nil
}

func (e *Env) SendToClient(pk packet.Packet) error {
	e.mu.Lock()
	e.toClient = append(e.toClient, pk)
	e.mu.Unlock()
	e.local.ObserveClientbound(pk, e.runtimeID)
	return nil
}

func (e *Env) Logf(level, format string, args ...any) {
	e.mu.Lock()
	e.logs = append(e.logs, level+": "+fmt.Sprintf(format, args...))
	e.mu.Unlock()
}

func (e *Env) PlayerName() string     { return e.name }
func (e *Env) LocalRuntimeID() uint64 { return e.runtimeID }

// RuntimeID returns the runtime ID passed to New.
func (e *Env) RuntimeID() uint64 { return e.runtimeID }
func (e *Env) Local() *modules.PlayerState {
	return e.local
}
func (e *Env) Entities() *modules.EntityTracker { return e.entities }

func (e *Env) SetModuleEnabled(name string, on bool) {
	state := "off"
	if on {
		state = "on"
	}
	e.mu.Lock()
	e.toggled = append(e.toggled, name+"="+state)
	hook := e.OnSetEnabled
	e.mu.Unlock()
	if hook != nil {
		hook(name, on)
	}
}

// Clear forgets recorded packets and logs (the player state is kept).
func (e *Env) Clear() {
	e.mu.Lock()
	e.toServer, e.toClient, e.logs = nil, nil, nil
	e.mu.Unlock()
}

// ClearPackets forgets recorded packets but keeps logs.
func (e *Env) ClearPackets() {
	e.mu.Lock()
	e.toServer, e.toClient = nil, nil
	e.mu.Unlock()
}

// ClientPackets returns a copy of the packets sent to the client.
func (e *Env) ClientPackets() []packet.Packet {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]packet.Packet(nil), e.toClient...)
}

// ServerPackets returns a copy of the packets sent to the server.
func (e *Env) ServerPackets() []packet.Packet {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]packet.Packet(nil), e.toServer...)
}

// Logs returns a copy of the log lines.
func (e *Env) Logs() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.logs...)
}

// ToggleCalls returns a copy of the SetModuleEnabled calls.
func (e *Env) ToggleCalls() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.toggled...)
}

// WaitToggleCalls waits up to timeout for at least n SetModuleEnabled calls.
func (e *Env) WaitToggleCalls(n int, timeout time.Duration) []string {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if calls := e.ToggleCalls(); len(calls) >= n {
			return calls
		}
		time.Sleep(5 * time.Millisecond)
	}
	return e.ToggleCalls()
}

// ObserveTick pushes a serverbound PlayerAuthInput into the local state as if
// it had been forwarded upstream (tick, position, rotation).
func (e *Env) ObserveTick(tick uint64, pos mgl32.Vec3, yaw, pitch float32) {
	e.local.ObserveServerbound(&packet.PlayerAuthInput{Tick: tick, Position: pos, Yaw: yaw, Pitch: pitch, HeadYaw: yaw})
}

// Flags builds InputFlags with the vertical collision flag (when onGround is
// true) and the extra flag IDs.
func Flags(onGround bool, flags ...int) protocol.InputFlags {
	f := protocol.NewInputFlags(packet.InputFlagCount)
	if onGround {
		f.Set(packet.InputFlagVerticalCollision)
	}
	for _, idx := range flags {
		f.Set(idx)
	}
	return f
}

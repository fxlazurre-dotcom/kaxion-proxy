// Package modules is the core of the kaxiom module pipeline: it defines what a
// module is (Module, Setting, Values, Env), keeps the registry of all modules
// with their on/off state and setting values (Manager), and runs every packet
// through the enabled modules (Manager.Process).
//
// The module implementations live in sub-packages under internal/modules/impl;
// this package has no dependencies on them.
package modules

import (
	"fmt"
	"math"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Direction is the direction a packet travels through the proxy.
type Direction uint8

const (
	// Serverbound packets go from the Minecraft client to the upstream server.
	Serverbound Direction = iota
	// Clientbound packets go from the upstream server to the Minecraft client.
	Clientbound
)

func (d Direction) String() string {
	if d == Serverbound {
		return "C→S"
	}
	return "S→C"
}

// Verdict tells the pipeline what to do with a packet after a module handled it.
type Verdict uint8

const (
	// Pass keeps the packet untouched.
	Pass Verdict = iota
	// Replace substitutes the packet with the returned slice (empty = drop).
	Replace
	// Drop removes the packet.
	Drop
)

// Env is the per-connection environment handed to modules.
type Env interface {
	// SendToServer injects a packet towards the upstream server.
	SendToServer(pk packet.Packet) error
	// SendToClient injects a packet towards the Minecraft client.
	SendToClient(pk packet.Packet) error
	// Logf writes a line into the kaxiom log.
	Logf(level, format string, args ...any)
	// PlayerName is the display name of the client connected to the relay.
	PlayerName() string
	// LocalRuntimeID is the runtime ID of the player's own entity, needed for
	// packets such as SetActorMotion that target the local player.
	LocalRuntimeID() uint64
	// Local returns the shared state of the local player (position, rotation,
	// client-side motion, tick), updated by the relay from the packets that
	// actually go over the wire.
	Local() *PlayerState
	// Entities returns the tracker of the other players seen by the client.
	Entities() *EntityTracker
	// SetModuleEnabled turns a module on or off (used for auto-retoggle).
	SetModuleEnabled(name string, on bool)
}

// SettingType describes the kind of a module setting.
type SettingType uint8

const (
	TypeBool SettingType = iota
	TypeInt
	TypeFloat
	TypeEnum
	TypeString
)

func (t SettingType) String() string {
	switch t {
	case TypeBool:
		return "bool"
	case TypeInt:
		return "int"
	case TypeFloat:
		return "float"
	case TypeEnum:
		return "enum"
	default:
		return "string"
	}
}

// Setting describes one configurable value of a module.
type Setting struct {
	// Key is the stable identifier used by commands (".set speed speed 0.3").
	Key string
	// Label is the human readable name shown in the TUI and the in-game form.
	Label string
	// Type selects the editor: toggle, slider, dropdown or text input.
	Type SettingType
	// Default is the initial value (bool, int, float64, string).
	Default any
	// Min, Max, Step bound numeric settings. Clamping applies when Max > Min.
	Min, Max, Step float64
	// Options lists the allowed values of an enum setting.
	Options []string
}

// Values is a snapshot of a module's settings, passed to Handle for every packet.
type Values map[string]any

// Bool returns the bool setting key or def.
func (v Values) Bool(key string, def bool) bool {
	if b, ok := v[key].(bool); ok {
		return b
	}
	return def
}

// Float returns the numeric setting key as float64 or def.
func (v Values) Float(key string, def float64) float64 {
	switch n := v[key].(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	}
	return def
}

// Int returns the numeric setting key rounded to int or def.
func (v Values) Int(key string, def int) int {
	return int(math.Round(v.Float(key, float64(def))))
}

// String returns the string setting key or def.
func (v Values) String(key string, def string) string {
	if s, ok := v[key].(string); ok {
		return s
	}
	return def
}

// Module transforms packets. Implementations must be safe for concurrent use:
// the two relay directions call Handle from different goroutines.
type Module interface {
	// Name is the unique, human readable module name.
	Name() string
	// Category groups modules in the UI (Combat, Motion, Visual, Misc, Debug…).
	Category() string
	// Description explains what the module does.
	Description() string
	// Settings lists configurable values. It may return nil.
	Settings() []Setting
	// Handle is called for each packet while the module is enabled. vals is a
	// snapshot of the module's current settings.
	Handle(env Env, dir Direction, pk packet.Packet, vals Values) (out []packet.Packet, verdict Verdict)
}

// Info is a snapshot of a module for the UI, chat commands and the config file.
type Info struct {
	Name        string
	Category    string
	Description string
	Enabled     bool
	Default     bool
	Settings    []Setting
	Values      map[string]any
}

// describeValue renders any value for error messages.
func describeValue(v any) string {
	return fmt.Sprintf("%v (%T)", v, v)
}

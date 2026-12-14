package modules

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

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

// testEnv is a minimal modules.Env used by the core tests.
type testEnv struct {
	toServer, toClient []packet.Packet
	logs               []string
	runtimeID          uint64
	local              *PlayerState
	entities           *EntityTracker
	toggled            []string
}

func (e *testEnv) SendToServer(pk packet.Packet) error {
	e.toServer = append(e.toServer, pk)
	e.Local().ObserveServerbound(pk)
	return nil
}
func (e *testEnv) SendToClient(pk packet.Packet) error {
	e.toClient = append(e.toClient, pk)
	e.Local().ObserveClientbound(pk, e.runtimeID)
	return nil
}
func (e *testEnv) Logf(level, format string, args ...any) {
	e.logs = append(e.logs, level+": "+fmt.Sprintf(format, args...))
}
func (e *testEnv) PlayerName() string     { return "Steve" }
func (e *testEnv) LocalRuntimeID() uint64 { return e.runtimeID }
func (e *testEnv) Local() *PlayerState {
	if e.local == nil {
		e.local = NewPlayerState()
	}
	return e.local
}
func (e *testEnv) Entities() *EntityTracker {
	if e.entities == nil {
		e.entities = NewEntityTracker()
	}
	return e.entities
}
func (e *testEnv) SetModuleEnabled(name string, on bool) {
	e.toggled = append(e.toggled, name)
}

// --- fake modules for the core tests ---------------------------------------

type fakeModule struct {
	name, category string
	settings       []Setting
	handle         func(env Env, dir Direction, pk packet.Packet, vals Values) ([]packet.Packet, Verdict)
}

func (f *fakeModule) Name() string        { return f.name }
func (f *fakeModule) Category() string    { return f.category }
func (f *fakeModule) Description() string { return "fake " + f.name }
func (f *fakeModule) Settings() []Setting { return f.settings }
func (f *fakeModule) Handle(env Env, dir Direction, pk packet.Packet, vals Values) ([]packet.Packet, Verdict) {
	if f.handle != nil {
		return f.handle(env, dir, pk, vals)
	}
	return nil, Pass
}

func allTypesModule(name string) *fakeModule {
	return &fakeModule{
		name: name, category: "Test",
		settings: []Setting{
			{Key: "flag", Label: "Flag", Type: TypeBool, Default: false},
			{Key: "count", Label: "Count", Type: TypeInt, Default: 5, Min: 1, Max: 10, Step: 1},
			{Key: "ratio", Label: "Ratio", Type: TypeFloat, Default: 0.5, Min: 0, Max: 1, Step: 0.05},
			{Key: "mode", Label: "Mode", Type: TypeEnum, Default: "Alpha", Options: []string{"Alpha", "Beta", "Gamma"}},
			{Key: "text", Label: "Text", Type: TypeString, Default: "hello"},
		},
	}
}

func TestManagerRegistrationAndList(t *testing.T) {
	m := NewManager()
	m.Register(&fakeModule{name: "Zeta", category: "Visual"}, false)
	m.Register(&fakeModule{name: "Alpha", category: "Visual"}, true)
	m.Register(&fakeModule{name: "Beta", category: "Combat"}, false)
	if _, ok := m.Resolve("Alpha"); !ok {
		t.Fatal("Alpha not resolved")
	}
	list := m.List()
	if len(list) != 3 {
		t.Fatalf("List() = %d modules", len(list))
	}
	// Sorted by category then name.
	if list[0].Name != "Beta" || list[1].Name != "Alpha" || list[2].Name != "Zeta" {
		t.Errorf("order = %s, %s, %s", list[0].Name, list[1].Name, list[2].Name)
	}
	if !list[1].Enabled || list[0].Enabled || list[2].Enabled {
		t.Errorf("enabled flags wrong: %+v", list)
	}
	if info, ok := m.Info("Beta"); !ok || info.Category != "Combat" {
		t.Errorf("Info(Beta) = %+v, %v", info, ok)
	}
	if _, ok := m.Info("Nope"); ok {
		t.Error("Info(Nope) should fail")
	}
}

func TestDuplicateRegistrationPanics(t *testing.T) {
	m := NewManager()
	m.Register(&fakeModule{name: "Dup", category: "Test"}, false)
	defer func() {
		if recover() == nil {
			t.Error("duplicate module registration should panic")
		}
	}()
	m.Register(&fakeModule{name: "Dup", category: "Test"}, false)
}

func TestResolveNamesAndAliases(t *testing.T) {
	m := NewManager()
	m.Register(&fakeModule{name: "SetTime", category: "Visual"}, false)
	m.Register(&fakeModule{name: "Packet Logger", category: "Debug"}, false)
	m.AddAlias("timechanger", "SetTime")
	m.AddAlias("Time Changer", "SetTime")
	for arg, want := range map[string]string{
		"settime": "SetTime", "SetTime": "SetTime", "SET_TIME": "SetTime", "set-time": "SetTime",
		"timechanger": "SetTime", "TimeChanger": "SetTime", "Time Changer": "SetTime",
		"packetlogger": "Packet Logger", "Packet_Logger": "Packet Logger", "packet logger": "Packet Logger",
	} {
		if got, ok := m.Resolve(arg); !ok || got != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", arg, got, ok, want)
		}
	}
	if _, ok := m.Resolve("nope"); ok {
		t.Error("Resolve(nope) should fail")
	}
}

func TestSettingsDefaults(t *testing.T) {
	m := NewManager()
	m.Register(allTypesModule("All"), false)
	for key, want := range map[string]any{
		"flag": false, "count": 5, "ratio": 0.5, "mode": "Alpha", "text": "hello",
	} {
		if got := m.Value("All", key); got != want {
			t.Errorf("default %s = %v (%T), want %v", key, got, got, want)
		}
	}
	info, _ := m.Info("All")
	if len(info.Settings) != 5 || info.Values["mode"] != "Alpha" {
		t.Errorf("Info settings/values = %+v", info)
	}
	if got := SummarizeValues(info.Settings, info.Values); got != "flag=false count=5 ratio=0.5 mode=Alpha text=hello" {
		t.Errorf("SummarizeValues = %q", got)
	}
}

func TestSetValueCoercionAndClamping(t *testing.T) {
	m := NewManager()
	m.Register(allTypesModule("All"), false)
	cases := []struct {
		key  string
		raw  any
		want any
	}{
		{"flag", "on", true},
		{"flag", "off", false},
		{"flag", true, true},
		{"count", "7", 7},
		{"count", 99.0, 10}, // clamped to Max
		{"count", -5.0, 1},  // clamped to Min
		{"count", 3.6, 4},   // rounded
		{"ratio", "0.25", 0.25},
		{"ratio", 5.0, 1.0},  // clamped
		{"ratio", -1.0, 0.0}, // clamped
		{"mode", "beta", "Beta"},
		{"mode", 2.0, "Gamma"},
		{"mode", "0", "Alpha"},
		{"text", "new", "new"},
		{"text", 42, "42"},
	}
	for _, c := range cases {
		got, err := m.SetValue("All", c.key, c.raw)
		if err != nil {
			t.Errorf("SetValue(%s, %v): %v", c.key, c.raw, err)
			continue
		}
		if got != c.want {
			t.Errorf("SetValue(%s, %v) = %v (%T), want %v", c.key, c.raw, got, got, c.want)
		}
		if cur := m.Value("All", c.key); cur != c.want {
			t.Errorf("stored %s = %v, want %v", c.key, cur, c.want)
		}
	}
	// Setting lookup by label works too.
	if _, err := m.SetValue("All", "Ratio", 0.75); err != nil {
		t.Errorf("SetValue by label: %v", err)
	}
	if got := m.Value("All", "ratio"); got != 0.75 {
		t.Errorf("ratio after label set = %v", got)
	}

	// Invalid values leave the state untouched and report an error.
	before := m.Value("All", "count")
	for _, bad := range []struct {
		module, key string
		raw         any
	}{
		{"All", "count", "many"},
		{"All", "ratio", math.NaN()},
		{"All", "ratio", math.Inf(1)},
		{"All", "mode", "Delta"},
		{"All", "mode", 9.0},
		{"All", "flag", "maybe"},
		{"All", "nope", 1},
		{"Nope", "count", 1},
	} {
		if _, err := m.SetValue(bad.module, bad.key, bad.raw); err == nil {
			t.Errorf("SetValue(%s.%s, %v) should fail", bad.module, bad.key, bad.raw)
		}
	}
	if after := m.Value("All", "count"); after != before {
		t.Errorf("failed SetValue changed state: %v -> %v", before, after)
	}
}

func TestResetValuesAndOverrides(t *testing.T) {
	m := NewManager()
	m.Register(allTypesModule("All"), false)
	if _, err := m.SetValue("All", "count", 9); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetValue("All", "mode", "Gamma"); err != nil {
		t.Fatal(err)
	}
	m.ResetValues("All")
	if m.Value("All", "count") != 5 || m.Value("All", "mode") != "Alpha" {
		t.Errorf("ResetValues did not restore defaults: %v / %v", m.Value("All", "count"), m.Value("All", "mode"))
	}
	m.ResetValues("Unknown") // must not panic

	m.ApplyOverrides(map[string]bool{"All": true, "Does Not Exist": true})
	if !m.Enabled("All") {
		t.Error("enabled override not applied")
	}
	m.ApplyValueOverrides(map[string]map[string]any{
		"All":     {"count": 8.0, "mode": "Beta", "bogus": 1, "ratio": "not-a-number"},
		"Unknown": {"x": 1},
	})
	if m.Value("All", "count") != 8 || m.Value("All", "mode") != "Beta" {
		t.Errorf("value overrides not applied: %v / %v", m.Value("All", "count"), m.Value("All", "mode"))
	}
	if m.Value("All", "ratio") != 0.5 {
		t.Errorf("invalid override should be ignored, ratio = %v", m.Value("All", "ratio"))
	}
	snap := m.ValuesSnapshot()
	snap["All"]["count"] = 999
	if m.Value("All", "count") != 8 {
		t.Error("ValuesSnapshot must be a deep copy")
	}
	states := m.Snapshot()
	states["All"] = false
	if !m.Enabled("All") {
		t.Error("Snapshot must be a copy")
	}
}

func TestToggleCallbacks(t *testing.T) {
	m := NewManager()
	m.Register(&fakeModule{name: "A", category: "Test"}, false)
	changes := 0
	m.SetOnChange(func() { changes++ })

	if on, ok := m.Toggle("A"); !ok || !on {
		t.Errorf("Toggle(A) = %v,%v want true,true", on, ok)
	}
	if _, ok := m.Toggle("Nope"); ok {
		t.Error("Toggle(Nope) should report ok=false")
	}
	if !m.SetEnabled("A", false) || m.Enabled("A") {
		t.Error("SetEnabled(A,false) failed")
	}
	m.SetEnabled("A", false) // no change → no callback
	if changes != 2 {
		t.Errorf("onChange fired %d times, want 2", changes)
	}
	if _, err := m.SetValue("A", "x", 1); err == nil {
		t.Fatal("expected error for unknown setting")
	}
	if changes != 2 {
		t.Errorf("failed SetValue must not fire onChange, got %d", changes)
	}
}

func TestProcessPassReplaceDropAndPanic(t *testing.T) {
	m := NewManager()
	// Replace: doubles SetTime.Time.
	m.Register(&fakeModule{name: "Double", category: "Test", handle: func(_ Env, _ Direction, pk packet.Packet, _ Values) ([]packet.Packet, Verdict) {
		st, ok := pk.(*packet.SetTime)
		if !ok {
			return nil, Pass
		}
		return []packet.Packet{&packet.SetTime{Time: st.Time * 2}}, Replace
	}}, false)
	// Drop: drops chat text.
	m.Register(&fakeModule{name: "Mute", category: "Test", handle: func(_ Env, _ Direction, pk packet.Packet, _ Values) ([]packet.Packet, Verdict) {
		if _, ok := pk.(*packet.Text); ok {
			return nil, Drop
		}
		return nil, Pass
	}}, false)
	// Panic: contains its own panic, packet passes through.
	m.Register(&fakeModule{name: "Boom", category: "Test", handle: func(_ Env, _ Direction, _ packet.Packet, _ Values) ([]packet.Packet, Verdict) {
		panic("boom")
	}}, false)
	env := &testEnv{}

	// Disabled modules never run.
	in := &packet.SetTime{Time: 10}
	if out := m.Process(env, Clientbound, in); len(out) != 1 || out[0] != in {
		t.Fatalf("disabled modules changed the packet: %#v", out)
	}
	m.SetEnabled("Double", true)
	m.SetEnabled("Mute", true)
	m.SetEnabled("Boom", true)

	out := m.Process(env, Clientbound, &packet.SetTime{Time: 10})
	if len(out) != 1 || out[0].(*packet.SetTime).Time != 20 {
		t.Fatalf("Replace failed: %#v", out)
	}
	if out := m.Process(env, Serverbound, &packet.Text{Message: "hi"}); len(out) != 0 {
		t.Fatalf("Drop failed: %#v", out)
	}
	// The panic of Boom is contained and logged; SetTime still reaches Double.
	out = m.Process(env, Clientbound, &packet.SetTime{Time: 5})
	if len(out) != 1 || out[0].(*packet.SetTime).Time != 10 {
		t.Fatalf("pipeline broke after a module panic: %#v", out)
	}
	if len(env.logs) == 0 || !strings.Contains(env.logs[0], "panicked") {
		t.Errorf("panic was not logged: %v", env.logs)
	}
	// Replace with an empty slice behaves like Drop.
	m.Register(&fakeModule{name: "Vanish", category: "Test", handle: func(Env, Direction, packet.Packet, Values) ([]packet.Packet, Verdict) {
		return nil, Replace
	}}, false)
	m.SetEnabled("Vanish", true)
	if out := m.Process(env, Clientbound, &packet.Respawn{}); len(out) != 0 {
		t.Errorf("Replace with no packets should drop, got %#v", out)
	}
}

func TestProcessPassesSettingsSnapshot(t *testing.T) {
	m := NewManager()
	var seen Values
	m.Register(&fakeModule{name: "Reader", category: "Test", settings: []Setting{
		{Key: "speed", Type: TypeFloat, Default: 0.1, Min: 0, Max: 1},
	}, handle: func(_ Env, _ Direction, _ packet.Packet, vals Values) ([]packet.Packet, Verdict) {
		seen = vals
		return nil, Pass
	}}, true)
	if _, err := m.SetValue("Reader", "speed", 0.7); err != nil {
		t.Fatal(err)
	}
	m.Process(&testEnv{}, Clientbound, &packet.SetTime{})
	if seen.Float("speed", 0) != 0.7 || seen.Float("missing", 0.3) != 0.3 {
		t.Errorf("module saw %v", seen)
	}
	// Mutating the snapshot must not change the manager's value.
	seen["speed"] = 0.0
	if m.Value("Reader", "speed") != 0.7 {
		t.Error("module could mutate manager state through Values")
	}
}

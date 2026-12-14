package modules

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Manager holds the registered modules, their on/off state and their setting
// values. State is shared by every active relay session, so toggling a module
// or changing a setting from the TUI or from in-game chat applies live.
type Manager struct {
	mu       sync.RWMutex
	mods     []Module
	index    map[string]Module
	enabled  map[string]bool
	defs     map[string]bool
	values   map[string]map[string]any
	defaults map[string]map[string]any
	aliases  map[string]string
	onChange func()
}

// NewManager returns an empty module manager.
func NewManager() *Manager {
	return &Manager{
		index:    map[string]Module{},
		enabled:  map[string]bool{},
		defs:     map[string]bool{},
		values:   map[string]map[string]any{},
		defaults: map[string]map[string]any{},
		aliases:  map[string]string{},
	}
}

// normalizeName lowercases a name and strips spaces, underscores and dashes so
// "Time Changer", "time_changer" and "timechanger" all compare equal.
func normalizeName(s string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "_", "", "-", "").Replace(strings.TrimSpace(s)))
}

// SetOnChange installs a callback fired whenever a module is toggled, a setting
// value changes or values are reset. It is used to persist the config.
func (m *Manager) SetOnChange(fn func()) {
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

func (m *Manager) changed() {
	m.mu.RLock()
	fn := m.onChange
	m.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

// Register adds a module to the manager. defaultOn decides whether it starts enabled.
func (m *Manager) Register(mod Module, defaultOn bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.index[mod.Name()]; exists {
		panic("modules: duplicate module " + mod.Name())
	}
	settings := mod.Settings()
	vals := make(map[string]any, len(settings))
	defs := make(map[string]any, len(settings))
	for _, s := range settings {
		if _, dup := vals[s.Key]; dup {
			panic("modules: duplicate setting " + s.Key + " in " + mod.Name())
		}
		v, err := coerce(s, s.Default)
		if err != nil {
			panic("modules: bad default for " + mod.Name() + "." + s.Key + ": " + err.Error())
		}
		vals[s.Key] = v
		defs[s.Key] = v
	}
	m.mods = append(m.mods, mod)
	m.index[mod.Name()] = mod
	m.enabled[mod.Name()] = defaultOn
	m.defs[mod.Name()] = defaultOn
	m.values[mod.Name()] = vals
	m.defaults[mod.Name()] = defs
}

// AddAlias registers an alternative name for a module (e.g. "timechanger" for "SetTime").
func (m *Manager) AddAlias(alias, module string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.index[module]; !ok {
		panic("modules: alias " + alias + " refers to unknown module " + module)
	}
	m.aliases[normalizeName(alias)] = module
}

// Resolve maps a user-supplied name (module name or alias, any case/spacing)
// to the canonical module name.
func (m *Manager) Resolve(arg string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.resolveLocked(arg)
}

func (m *Manager) resolveLocked(arg string) (string, bool) {
	key := normalizeName(arg)
	if target, ok := m.aliases[key]; ok {
		return target, true
	}
	for _, mod := range m.mods {
		if normalizeName(mod.Name()) == key {
			return mod.Name(), true
		}
	}
	return "", false
}

// List returns all modules sorted by category then name, with settings and values.
func (m *Manager) List() []Info {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Info, 0, len(m.mods))
	for _, mod := range m.mods {
		name := mod.Name()
		vals := make(map[string]any, len(m.values[name]))
		for k, v := range m.values[name] {
			vals[k] = v
		}
		out = append(out, Info{
			Name:        name,
			Category:    mod.Category(),
			Description: mod.Description(),
			Enabled:     m.enabled[name],
			Default:     m.defs[name],
			Settings:    mod.Settings(),
			Values:      vals,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Info returns the snapshot for a single module.
func (m *Manager) Info(name string) (Info, bool) {
	for _, it := range m.List() {
		if it.Name == name {
			return it, true
		}
	}
	return Info{}, false
}

// Toggle flips a module's state and returns the new state. ok is false when no
// module with that name exists.
func (m *Manager) Toggle(name string) (on bool, ok bool) {
	m.mu.Lock()
	if _, exists := m.index[name]; !exists {
		m.mu.Unlock()
		return false, false
	}
	m.enabled[name] = !m.enabled[name]
	on = m.enabled[name]
	m.mu.Unlock()
	m.changed()
	return on, true
}

// SetEnabled explicitly enables or disables a module. It reports whether the
// module exists; the state is persisted via the onChange callback.
func (m *Manager) SetEnabled(name string, on bool) bool {
	m.mu.Lock()
	if _, exists := m.index[name]; !exists {
		m.mu.Unlock()
		return false
	}
	prev := m.enabled[name]
	m.enabled[name] = on
	m.mu.Unlock()
	if prev != on {
		m.changed()
	}
	return true
}

// Enabled reports whether a module is currently enabled.
func (m *Manager) Enabled(name string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.enabled[name]
}

// SetValue validates, coerces and stores a setting value. It returns the stored
// (possibly clamped) value. Unknown modules/settings and invalid values return
// an error and leave the state untouched.
func (m *Manager) SetValue(name, key string, raw any) (any, error) {
	m.mu.Lock()
	mod, ok := m.index[name]
	if !ok {
		m.mu.Unlock()
		return nil, fmt.Errorf("unknown module %q", name)
	}
	setting, ok := findSetting(mod.Settings(), key)
	if !ok {
		m.mu.Unlock()
		return nil, fmt.Errorf("module %s has no setting %q", name, key)
	}
	val, err := coerce(setting, raw)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	// Always store under the canonical setting key, even when the caller used
	// the label or a differently spaced spelling to address the setting.
	prev, existed := m.values[name][setting.Key]
	m.values[name][setting.Key] = val
	m.mu.Unlock()
	if !existed || prev != val {
		m.changed()
	}
	return val, nil
}

// Value returns the current value of a setting, or nil. The setting may be
// addressed by key or label (same lookup rules as SetValue).
func (m *Manager) Value(name, key string) any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if v, ok := m.values[name][key]; ok {
		return v
	}
	if mod, ok := m.index[name]; ok {
		if s, found := findSetting(mod.Settings(), key); found {
			return m.values[name][s.Key]
		}
	}
	return nil
}

// ResetValues restores every setting of a module to its default.
func (m *Manager) ResetValues(name string) {
	m.mu.Lock()
	defs, ok := m.defaults[name]
	if !ok {
		m.mu.Unlock()
		return
	}
	vals := make(map[string]any, len(defs))
	for k, v := range defs {
		vals[k] = v
	}
	m.values[name] = vals
	m.mu.Unlock()
	m.changed()
}

// Snapshot returns the enabled state of every module (for saving to config).
func (m *Manager) Snapshot() map[string]bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]bool, len(m.enabled))
	for k, v := range m.enabled {
		out[k] = v
	}
	return out
}

// ValuesSnapshot returns a deep copy of every module's settings (for config).
func (m *Manager) ValuesSnapshot() map[string]map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]map[string]any, len(m.values))
	for name, vals := range m.values {
		cp := make(map[string]any, len(vals))
		for k, v := range vals {
			cp[k] = v
		}
		out[name] = cp
	}
	return out
}

// ApplyOverrides sets the enabled states stored in the config file. Unknown
// names are ignored.
func (m *Manager) ApplyOverrides(states map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name, on := range states {
		if _, exists := m.index[name]; exists {
			m.enabled[name] = on
		}
	}
}

// ApplyValueOverrides applies setting values stored in the config file. Unknown
// modules/settings and invalid values are ignored so a stale or hand-edited
// config can never break startup.
func (m *Manager) ApplyValueOverrides(all map[string]map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name, vals := range all {
		mod, ok := m.index[name]
		if !ok {
			continue
		}
		settings := mod.Settings()
		for key, raw := range vals {
			setting, ok := findSetting(settings, key)
			if !ok {
				continue
			}
			if v, err := coerce(setting, raw); err == nil {
				m.values[name][key] = v
			}
		}
	}
}

type boundModule struct {
	mod  Module
	vals Values
}

// Process runs a packet through every enabled module. A panic inside a module is
// contained and logged, and the packet passes through unchanged.
func (m *Manager) Process(env Env, dir Direction, pk packet.Packet) (out []packet.Packet) {
	out = []packet.Packet{pk}

	m.mu.RLock()
	bound := make([]boundModule, 0, len(m.mods))
	for _, mod := range m.mods {
		name := mod.Name()
		if !m.enabled[name] {
			continue
		}
		vals := make(Values, len(m.values[name]))
		for k, v := range m.values[name] {
			vals[k] = v
		}
		bound = append(bound, boundModule{mod: mod, vals: vals})
	}
	m.mu.RUnlock()
	if len(bound) == 0 {
		return out
	}

	for _, b := range bound {
		next := make([]packet.Packet, 0, len(out))
		for _, p := range out {
			res, verdict := safeHandle(b.mod, env, dir, p, b.vals)
			switch verdict {
			case Pass:
				next = append(next, p)
			case Replace:
				next = append(next, res...)
			case Drop:
				// dropped
			}
		}
		out = next
		if len(out) == 0 {
			return nil
		}
	}
	return out
}

func safeHandle(mod Module, env Env, dir Direction, pk packet.Packet, vals Values) (out []packet.Packet, verdict Verdict) {
	defer func() {
		if r := recover(); r != nil {
			env.Logf("error", "module %s panicked on %T: %v", mod.Name(), pk, r)
			out, verdict = nil, Pass
		}
	}()
	return mod.Handle(env, dir, pk, vals)
}

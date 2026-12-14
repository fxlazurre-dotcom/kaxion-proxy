// Package config stores persistent kaxiom settings in the user's config directory.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Config holds everything that survives restarts.
type Config struct {
	// ListenAddr is the address the NetherNet signaling HTTP server listens on.
	ListenAddr string `json:"listen_addr"`
	// Remote is the upstream NetherNet server URL, e.g. http://host:19132.
	Remote string `json:"remote"`
	// TLSCert / TLSKey enable HTTPS signaling (needed if the game client requires TLS).
	TLSCert string `json:"tls_cert,omitempty"`
	TLSKey  string `json:"tls_key,omitempty"`
	// RakNetMTU caps the largest RakNet MTU negotiated with the upstream server.
	// 1400 keeps the MTU discovery probes inside a single IP packet on VPN /
	// tunnel links whose MTU is below 1500 (the default would fragment them and
	// some networks silently drop fragmented UDP). 0 = no cap.
	RakNetMTU int `json:"raknet_mtu"`
	// DialAttempts is how many times the upstream RakNet dial is attempted with
	// fresh DNS lookups when an address hangs or fails (default 3).
	DialAttempts int `json:"dial_attempts"`
	// Modules stores the on/off state of every module by name.
	Modules map[string]bool `json:"modules,omitempty"`
	// ModuleValues stores each module's settings: module name -> setting key -> value.
	ModuleValues map[string]map[string]any `json:"module_values,omitempty"`
	// Overlay enables the external transparent Windows overlay (ESP and the HUD
	// elements), shown only while Minecraft is the focused window. Toggled by
	// "/test-clickgui on|off". The in-game config GUI is ".openconfig".
	Overlay bool `json:"overlay,omitempty"`
}

// DefaultRakNetMTU is the safe default MTU cap for the RakNet upstream leg.
const DefaultRakNetMTU = 1400

// DefaultDialAttempts is how many upstream dial attempts are made by default.
const DefaultDialAttempts = 3

// Default returns a config with sane defaults.
func Default() *Config {
	return &Config{
		ListenAddr:   ":19132",
		RakNetMTU:    DefaultRakNetMTU,
		DialAttempts: DefaultDialAttempts,
		Modules:      map[string]bool{},
		ModuleValues: map[string]map[string]any{},
	}
}

// Dir returns the kaxiom configuration directory, creating it if needed.
func Dir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	dir := filepath.Join(base, "kaxiom")
	_ = os.MkdirAll(dir, 0o700)
	return dir
}

// Path returns the path of a file inside the kaxiom config directory.
func Path(name string) string { return filepath.Join(Dir(), name) }

// Load reads the config file, falling back to defaults when missing or broken.
func Load() *Config {
	c := Default()
	data, err := os.ReadFile(Path("config.json"))
	if err != nil {
		return c
	}
	if err := json.Unmarshal(data, c); err != nil {
		return Default()
	}
	if c.ListenAddr == "" {
		c.ListenAddr = ":19132"
	}
	if c.RakNetMTU < 0 {
		c.RakNetMTU = DefaultRakNetMTU
	}
	// Older config files have no raknet_mtu field at all: treat 0 as "unset"
	// and migrate to the safe default. Setting 0 explicitly is still possible
	// via the file afterwards (it then means "no cap").
	if !rawHasKey(data, "raknet_mtu") {
		c.RakNetMTU = DefaultRakNetMTU
	}
	if !rawHasKey(data, "dial_attempts") || c.DialAttempts <= 0 {
		c.DialAttempts = DefaultDialAttempts
	}
	if c.Modules == nil {
		c.Modules = map[string]bool{}
	}
	if c.ModuleValues == nil {
		c.ModuleValues = map[string]map[string]any{}
	}
	return c
}

// rawHasKey reports whether a top-level key is present in a JSON object.
func rawHasKey(data []byte, key string) bool {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return false
	}
	_, ok := m[key]
	return ok
}

// Save writes the config file.
func (c *Config) Save() error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(Path("config.json"), data, 0o600)
}

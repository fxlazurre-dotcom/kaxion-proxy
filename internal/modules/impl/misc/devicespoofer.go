package misc

import (
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// RegisterDeviceSpoofer adds the DeviceSpoofer module to m.
func RegisterDeviceSpoofer(m *modules.Manager) {
	m.Register(&DeviceSpoofer{}, false)
}

// DeviceSpoofer changes the device information sent to the upstream server in
// the login ClientData (device model, device id, client random id, language,
// GUI scale, device OS). The relay applies the settings on every upstream dial
// (see AdjustClientData). It does not modify packets, so Handle is a no-op.
type DeviceSpoofer struct{}

func (*DeviceSpoofer) Name() string     { return "DeviceSpoofer" }
func (*DeviceSpoofer) Category() string { return "Misc" }
func (*DeviceSpoofer) Description() string {
	return "Spoofs the device information sent to the upstream server in the login ClientData: device model (presets or Custom), device ID and client random ID (kept, stable random derived from the seed and model, random each login or custom), language, GUI scale and device OS. Configure it in the Device tab of the TUI. Applied on every upstream dial; note that Xbox-authenticated dials always report Android as the OS (enforced by the login chain)."
}
func (*DeviceSpoofer) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "device_model", Label: "Device Model", Type: modules.TypeEnum, Default: "samsung SM-S911B", Options: []string{
			"Keep client", "samsung SM-S911B", "Google Pixel 8", "Xiaomi 23127PN0CG", "OnePlus CPH2581", "Custom",
		}},
		{Key: "custom_model", Label: "Custom Model", Type: modules.TypeString, Default: ""},
		{Key: "device_os", Label: "Device OS", Type: modules.TypeEnum, Default: "Android", Options: []string{
			"Keep client", "Android", "Windows", "iOS", "OSX",
		}},
		{Key: "device_id_mode", Label: "Device ID", Type: modules.TypeEnum, Default: "Stable random", Options: []string{
			"Keep client", "Stable random", "Random each login", "Custom",
		}},
		{Key: "custom_device_id", Label: "Custom Device ID", Type: modules.TypeString, Default: ""},
		{Key: "random_id_mode", Label: "Client Random ID", Type: modules.TypeEnum, Default: "Stable random", Options: []string{
			"Keep client", "Stable random", "Random each login",
		}},
		{Key: "stable_seed", Label: "Stable ID Seed", Type: modules.TypeString, Default: "kaxiom"},
		{Key: "language", Label: "Language", Type: modules.TypeString, Default: "ru_RU"},
		{Key: "gui_scale", Label: "GUI Scale (0 = keep)", Type: modules.TypeInt, Default: 0, Min: 0, Max: 4, Step: 1},
	}
}
func (*DeviceSpoofer) Handle(modules.Env, modules.Direction, packet.Packet, modules.Values) ([]packet.Packet, modules.Verdict) {
	return nil, modules.Pass
}

// stableDigest returns a deterministic sha256 digest for the given salt and
// values, used for "Stable random" ids (the same seed and model always yield
// the same id, across restarts).
func stableDigest(salt string, parts ...string) []byte {
	h := sha256.New()
	h.Write([]byte(salt))
	for _, p := range parts {
		h.Write([]byte{0})
		h.Write([]byte(p))
	}
	return h.Sum(nil)
}

// StableDeviceID returns a stable 32-char lower-hex device id for the seed and
// model.
func StableDeviceID(seed, model string) string {
	return hex.EncodeToString(stableDigest("kaxiom-device-id", seed, model)[:16])
}

// StableClientRandomID returns a stable positive client random id for the seed
// and model.
func StableClientRandomID(seed, model string) int64 {
	d := stableDigest("kaxiom-client-random-id", seed, model)
	v := int64(binary.BigEndian.Uint64(d[:8]) & 0x7FFFFFFFFFFFFFFF)
	if v == 0 {
		v = 1
	}
	return v
}

// ApplyDeviceSpoof rewrites the login ClientData according to the DeviceSpoofer
// settings (vals must be the module's values; randomInt63 returns a random
// int64 for "Random each login" mode, nil falls back to the clock).
func ApplyDeviceSpoof(data *login.ClientData, vals map[string]any, randomInt63 func() int64) {
	get := func(key, def string) string {
		if v, ok := vals[key].(string); ok {
			return v
		}
		return def
	}
	model := get("device_model", "samsung SM-S911B")
	if model == "Keep client" {
		model = data.DeviceModel
	} else if model == "Custom" {
		if custom := get("custom_model", ""); custom != "" {
			model = custom
		}
	}
	if model != "" {
		data.DeviceModel = model
	}
	seed := get("stable_seed", "kaxiom")

	switch get("device_os", "Android") {
	case "Android":
		data.DeviceOS = protocol.DeviceAndroid
	case "Windows":
		data.DeviceOS = protocol.DeviceWin10
	case "iOS":
		data.DeviceOS = protocol.DeviceIOS
	case "OSX":
		data.DeviceOS = protocol.DeviceOSX
	}

	switch get("device_id_mode", "Stable random") {
	case "Stable random":
		data.DeviceID = login.DeviceID(StableDeviceID(seed, model))
	case "Random each login":
		seedVal := int64(0)
		if randomInt63 != nil {
			seedVal = randomInt63()
		}
		if seedVal == 0 {
			seedVal = time.Now().UnixNano()
		}
		d := stableDigest("kaxiom-rand", model, randomHex(seedVal))
		data.DeviceID = login.DeviceID(hex.EncodeToString(d[:16]))
	case "Custom":
		if custom := get("custom_device_id", ""); custom != "" {
			data.DeviceID = login.DeviceID(custom)
		}
	}

	switch get("random_id_mode", "Stable random") {
	case "Stable random":
		data.ClientRandomID = StableClientRandomID(seed, model)
	case "Random each login":
		rnd := randomInt63
		if rnd == nil {
			rnd = func() int64 { return time.Now().UnixNano() }
		}
		if v := rnd() & 0x7FFFFFFFFFFFFFFF; v != 0 {
			data.ClientRandomID = v
		}
	}

	if lang := get("language", ""); lang != "" {
		data.LanguageCode = lang
	}
	if scale, ok := vals["gui_scale"].(int); ok && scale > 0 {
		data.GUIScale = scale
	}
}

func randomHex(v int64) string {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(v))
	return hex.EncodeToString(b[:])
}

// AdjustClientData returns a relay hook that applies the DeviceSpoofer module
// to the upstream login ClientData when the module is enabled. When the module
// is disabled the hook leaves the data untouched.
func AdjustClientData(mm *modules.Manager) func(*login.ClientData) {
	return func(data *login.ClientData) {
		if mm == nil || data == nil || !mm.Enabled("DeviceSpoofer") {
			return
		}
		vals := mm.ValuesSnapshot()["DeviceSpoofer"]
		if vals == nil {
			return
		}
		ApplyDeviceSpoof(data, vals, func() int64 {
			var b [8]byte
			if _, err := cryptorand.Read(b[:]); err != nil {
				return time.Now().UnixNano()
			}
			return int64(binary.BigEndian.Uint64(b[:]))
		})
	}
}

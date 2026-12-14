package misc

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
	"kaxiom/internal/modules/moduletest"
)

func approx(a, b float32) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 1e-4
}

func setup(t *testing.T, enabled string) (*modules.Manager, *moduletest.Env) {
	t.Helper()
	m := modules.NewManager()
	Register(m)
	if !m.SetEnabled(enabled, true) {
		t.Fatalf("no module %q", enabled)
	}
	return m, moduletest.New("Steve", 100)
}

func TestAutoRespawnSendsConfirmation(t *testing.T) {
	m, env := setup(t, "Auto Respawn")
	out := m.Process(env, modules.Clientbound, &packet.Respawn{State: packet.RespawnStateReadyToSpawn, EntityRuntimeID: 7})
	if len(out) != 1 {
		t.Fatalf("respawn packet should still be forwarded, got %d", len(out))
	}
	sv := env.ServerPackets()
	if len(sv) != 1 {
		t.Fatalf("expected 1 serverbound respawn, got %d", len(sv))
	}
	rs := sv[0].(*packet.Respawn)
	if rs.State != packet.RespawnStateClientReadyToSpawn || rs.EntityRuntimeID != 7 {
		t.Errorf("unexpected respawn confirmation: %#v", rs)
	}
	// Other respawn states must not trigger a confirmation.
	env.ClearPackets()
	m.Process(env, modules.Clientbound, &packet.Respawn{State: packet.RespawnStateSearchingForSpawn})
	if len(env.ServerPackets()) != 0 {
		t.Errorf("unexpected confirmation for searching state")
	}
	// Serverbound Respawn is not touched.
	in := &packet.Respawn{State: packet.RespawnStateReadyToSpawn}
	if out := m.Process(env, modules.Serverbound, in); out[0] != in {
		t.Error("serverbound respawn must pass through")
	}
}

func TestDisablerCubeCraft(t *testing.T) {
	m, env := setup(t, "Disabler")
	auth := &packet.PlayerAuthInput{Tick: 1234, Position: mgl32.Vec3{1, 2, 3}}

	// Default mode CubeCraft: PlayerAuthInput is dropped and replaced with a
	// NetworkStackLatency to the server (timestamp = tick * 1e6).
	if out := m.Process(env, modules.Serverbound, auth); len(out) != 0 {
		t.Fatalf("CubeCraft disabler must drop PlayerAuthInput, got %d packets", len(out))
	}
	sv := env.ServerPackets()
	if len(sv) != 1 {
		t.Fatalf("expected one latency packet to the server, got %d", len(sv))
	}
	lat, ok := sv[0].(*packet.NetworkStackLatency)
	if !ok || lat.Timestamp != 1234*1000000 || !lat.NeedsResponse {
		t.Errorf("latency packet = %#v, want timestamp %d and NeedsResponse", sv[0], 1234*1000000)
	}
	// Other packets are not affected, clientbound packets are not affected.
	other := &packet.Text{TextType: packet.TextTypeChat, Message: "hi"}
	if out := m.Process(env, modules.Serverbound, other); len(out) != 1 || out[0] != other {
		t.Error("CubeCraft disabler must only touch PlayerAuthInput")
	}
	if out := m.Process(env, modules.Clientbound, auth); len(out) != 1 {
		t.Error("clientbound PlayerAuthInput-like packets are not touched")
	}

	// Auto retoggle: the first packet schedules a brief off/on toggle, the
	// following packets within the delay do not.
	if _, err := m.SetValue("Disabler", "auto_retoggle", true); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetValue("Disabler", "retoggle_delay", 2); err != nil {
		t.Fatal(err)
	}
	env.ClearPackets()
	m.Process(env, modules.Serverbound, auth)
	m.Process(env, modules.Serverbound, auth)
	calls := env.WaitToggleCalls(2, time.Second)
	if len(calls) != 2 || calls[0] != "Disabler=off" || calls[1] != "Disabler=on" {
		t.Errorf("auto retoggle calls = %v, want [Disabler=off Disabler=on]", calls)
	}
}

func TestDisablerLifeboat(t *testing.T) {
	m, env := setup(t, "Disabler")
	if _, err := m.SetValue("Disabler", "mode", "Lifeboat"); err != nil {
		t.Fatal(err)
	}
	// The server knows the player at (0, 10, 0).
	env.ObserveTick(100, mgl32.Vec3{0, 10, 0}, 0, 0)

	// Standing still on the ground with the same position → untouched.
	still := &packet.PlayerAuthInput{Position: mgl32.Vec3{0, 10, 0}, Delta: mgl32.Vec3{0, -0.08, 0}, InputData: moduletest.Flags(true)}
	if out := m.Process(env, modules.Serverbound, still); len(out) != 1 || out[0] != still {
		t.Fatalf("standing still on the ground must pass through unchanged")
	}

	// Moving: jump flags are added and Y is lowered by counter/11.
	moving := func() *packet.PlayerAuthInput {
		return &packet.PlayerAuthInput{Position: mgl32.Vec3{1, 10, 0}, Delta: mgl32.Vec3{0.1, 0, 0}, InputData: moduletest.Flags(false)}
	}
	for i := 1; i <= 11; i++ {
		out := m.Process(env, modules.Serverbound, moving())
		got := out[0].(*packet.PlayerAuthInput)
		for _, flag := range []int{packet.InputFlagJumping, packet.InputFlagWantUp, packet.InputFlagJumpDown, packet.InputFlagStartJumping} {
			if !got.InputData.Load(flag) {
				t.Fatalf("phase %d: input flag %d not set", i, flag)
			}
		}
		wantY := float32(10) - float32(i)/11
		if !approx(got.Position[1], wantY) || !approx(got.Position[0], 1) {
			t.Fatalf("phase %d: position = %v, want Y %.4f", i, got.Position, wantY)
		}
	}
	// Phase 12: counter reached 11 → START_JUMPING cleared, counter reset, Y unchanged.
	out := m.Process(env, modules.Serverbound, moving())
	got := out[0].(*packet.PlayerAuthInput)
	if got.InputData.Load(packet.InputFlagStartJumping) {
		t.Error("phase 12: START_JUMPING should be cleared")
	}
	if !approx(got.Position[1], 10) {
		t.Errorf("phase 12: Y = %v, want unchanged 10", got.Position[1])
	}
	if !got.InputData.Load(packet.InputFlagJumping) {
		t.Error("phase 12: JUMPING should still be set")
	}
	// Next packet starts a new 11-packet phase: Y lowered by 1/11 again.
	out = m.Process(env, modules.Serverbound, moving())
	if !approx(out[0].(*packet.PlayerAuthInput).Position[1], 10-1.0/11.0) {
		t.Errorf("new phase: Y = %v, want 10 - 1/11", out[0].(*packet.PlayerAuthInput).Position[1])
	}
	// Switching the mode resets the phase counter.
	if _, err := m.SetValue("Disabler", "mode", "CubeCraft"); err != nil {
		t.Fatal(err)
	}
	m.Process(env, modules.Serverbound, moving()) // resets counter on mode change, then drops
	if _, err := m.SetValue("Disabler", "mode", "Lifeboat"); err != nil {
		t.Fatal(err)
	}
	out = m.Process(env, modules.Serverbound, moving())
	if got := out[0].(*packet.PlayerAuthInput); !approx(got.Position[1], 10-1.0/11.0) || !got.InputData.Load(packet.InputFlagStartJumping) {
		t.Errorf("after mode change: Y = %v startJumping=%v, want 10-1/11 and set", got.Position[1], got.InputData.Load(packet.InputFlagStartJumping))
	}
}

func TestFastBreak(t *testing.T) {
	m, env := setup(t, "FastBreak")
	env.ObserveTick(20, mgl32.Vec3{0, 64, 0}, 0, 0) // tick 20 → %20 == 0
	auth := &packet.PlayerAuthInput{Tick: 21}

	m.Process(env, modules.Serverbound, auth)
	cl := env.ClientPackets()
	if len(cl) != 1 {
		t.Fatalf("expected one haste packet, got %d", len(cl))
	}
	eff, ok := cl[0].(*packet.MobEffect)
	if !ok || eff.Operation != packet.MobEffectAdd || eff.EffectType != packet.EffectHaste || eff.Amplifier != 4 ||
		eff.Duration != 420 || eff.Particles || eff.Tick != 20 || eff.EntityRuntimeID != 100 {
		t.Errorf("haste packet = %#v", cl[0])
	}
	// Same tick again (more packets before the next auth input): throttled.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, auth)
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("haste must be sent once per 20-tick boundary, got %d", len(pkts))
	}
	// Tick 21: no send. Tick 40: send again, with the new level.
	env.ObserveTick(21, mgl32.Vec3{0, 64, 0}, 0, 0)
	m.Process(env, modules.Serverbound, auth)
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Error("no haste on a non-multiple-of-20 tick")
	}
	if _, err := m.SetValue("FastBreak", "level", 2); err != nil {
		t.Fatal(err)
	}
	env.ObserveTick(40, mgl32.Vec3{0, 64, 0}, 0, 0)
	m.Process(env, modules.Serverbound, auth)
	cl = env.ClientPackets()
	if len(cl) != 1 || cl[0].(*packet.MobEffect).Amplifier != 1 || cl[0].(*packet.MobEffect).Tick != 40 {
		t.Errorf("second haste packet = %#v, want amplifier 1 at tick 40", cl)
	}
	// Clientbound packets never trigger it.
	env.ClearPackets()
	m.Process(env, modules.Clientbound, auth)
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Error("clientbound packets must not trigger FastBreak")
	}
}

func TestDeviceSpoofer(t *testing.T) {
	m, _ := setup(t, "DeviceSpoofer")
	vals := m.ValuesSnapshot()["DeviceSpoofer"]
	base := login.ClientData{DeviceModel: "Original", DeviceOS: protocol.DeviceIOS, DeviceID: "orig-id", ClientRandomID: 42, LanguageCode: "en_GB"}
	data := base
	ApplyDeviceSpoof(&data, vals, func() int64 { return 12345 })
	if data.DeviceModel != "samsung SM-S911B" {
		t.Errorf("DeviceModel = %q", data.DeviceModel)
	}
	if data.DeviceOS != protocol.DeviceAndroid {
		t.Errorf("DeviceOS = %v, want Android", data.DeviceOS)
	}
	if data.LanguageCode != "ru_RU" {
		t.Errorf("LanguageCode = %q", data.LanguageCode)
	}
	wantID := StableDeviceID("kaxiom", "samsung SM-S911B")
	if string(data.DeviceID) != wantID || len(wantID) != 32 {
		t.Errorf("DeviceID = %q, want stable %q", data.DeviceID, wantID)
	}
	if data.ClientRandomID != StableClientRandomID("kaxiom", "samsung SM-S911B") || data.ClientRandomID <= 0 {
		t.Errorf("ClientRandomID = %d", data.ClientRandomID)
	}
	// Stable across calls, different seed/model → different IDs.
	again := base
	ApplyDeviceSpoof(&again, vals, func() int64 { return 999 })
	if again.DeviceID != data.DeviceID || again.ClientRandomID != data.ClientRandomID {
		t.Error("stable IDs must not depend on the random source")
	}

	// Custom model/id/seed/language/scale and Windows OS.
	for k, v := range map[string]any{
		"device_model": "Custom", "custom_model": "My PC", "device_os": "Windows",
		"device_id_mode": "Custom", "custom_device_id": "deadbeef", "random_id_mode": "Keep client",
		"stable_seed": "seed2", "language": "en_US", "gui_scale": 3,
	} {
		if _, err := m.SetValue("DeviceSpoofer", k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	vals = m.ValuesSnapshot()["DeviceSpoofer"]
	data = base
	ApplyDeviceSpoof(&data, vals, nil)
	if data.DeviceModel != "My PC" || data.DeviceOS != protocol.DeviceWin10 || data.DeviceID != "deadbeef" ||
		data.ClientRandomID != 42 || data.LanguageCode != "en_US" || data.GUIScale != 3 {
		t.Errorf("custom spoof = %+v", data)
	}

	// Keep client for everything leaves the original data alone.
	for k, v := range map[string]any{
		"device_model": "Keep client", "device_os": "Keep client", "device_id_mode": "Keep client",
		"random_id_mode": "Keep client", "language": "",
	} {
		if _, err := m.SetValue("DeviceSpoofer", k, v); err != nil {
			t.Fatal(err)
		}
	}
	vals = m.ValuesSnapshot()["DeviceSpoofer"]
	data = base
	ApplyDeviceSpoof(&data, vals, nil)
	if data.DeviceModel != base.DeviceModel || data.DeviceOS != base.DeviceOS || data.DeviceID != base.DeviceID ||
		data.ClientRandomID != base.ClientRandomID || data.LanguageCode != base.LanguageCode {
		t.Errorf("Keep client changed the data: %+v", data)
	}

	// Random each login differs per call and respects a positive random id.
	for k, v := range map[string]any{
		"device_model": "Keep client", "device_os": "Android", "device_id_mode": "Random each login",
		"random_id_mode": "Random each login", "stable_seed": "seed2", "language": "en_US", "gui_scale": 0,
	} {
		if _, err := m.SetValue("DeviceSpoofer", k, v); err != nil {
			t.Fatal(err)
		}
	}
	vals = m.ValuesSnapshot()["DeviceSpoofer"]
	a, b := base, base
	ApplyDeviceSpoof(&a, vals, func() int64 { return 111 })
	ApplyDeviceSpoof(&b, vals, func() int64 { return 222 })
	if a.DeviceID == b.DeviceID || a.DeviceID == "" || a.DeviceID == base.DeviceID {
		t.Errorf("random device IDs should differ: %q vs %q", a.DeviceID, b.DeviceID)
	}
	if a.ClientRandomID != 111 || b.ClientRandomID != 222 {
		t.Errorf("random client ids = %d, %d", a.ClientRandomID, b.ClientRandomID)
	}

	// AdjustClientData hook only touches data while the module is enabled and
	// uses the stored module values. setup enabled the module, so disable it
	// for the first check.
	m.SetEnabled("DeviceSpoofer", false)
	d := base
	hook := AdjustClientData(m)
	hook(&d)
	if d.DeviceID != base.DeviceID || d.ClientRandomID != base.ClientRandomID {
		t.Error("disabled DeviceSpoofer must not change ClientData")
	}
	// Enable and switch back to stable mode.
	m.SetEnabled("DeviceSpoofer", true)
	for k, v := range map[string]any{"device_id_mode": "Stable random", "random_id_mode": "Stable random", "device_model": "Google Pixel 8"} {
		if _, err := m.SetValue("DeviceSpoofer", k, v); err != nil {
			t.Fatal(err)
		}
	}
	d = base
	hook(&d)
	if d.DeviceModel != "Google Pixel 8" || d.DeviceID != login.DeviceID(StableDeviceID("seed2", "Google Pixel 8")) {
		t.Errorf("enabled hook did not apply spoof: model=%q id=%q", d.DeviceModel, d.DeviceID)
	}
}

func TestAnimatorEventsAndOptions(t *testing.T) {
	// The ten choices map to the correct wire IDs.
	wantIDs := map[string]byte{
		"Totem Of Undying": 46,
		"Shake Wet":        8,
		"Eat Item":         40,
		"Start Swimming":   51,
		"Death Smoke":      42,
		"Guardian Attack":  28,
		"Jump":             1,
		"Death":            3,
		"Love Particles":   22,
		"Eat Grass":        10,
	}
	for _, ev := range animatorEvents {
		if want, ok := wantIDs[ev.name]; !ok || ev.id != want {
			t.Errorf("animator event %q = %d, want %d (known=%v)", ev.name, ev.id, want, ok)
		}
	}
	if len(animatorEvents) != len(wantIDs) {
		t.Errorf("animator has %d events, want %d", len(animatorEvents), len(wantIDs))
	}

	m, env := setup(t, "Animator")
	auth := &packet.PlayerAuthInput{}
	m.Process(env, modules.Serverbound, auth)
	sv, cl := env.ServerPackets(), env.ClientPackets()
	if len(sv) != 1 || len(cl) != 1 {
		t.Fatalf("default (server+client): toServer=%d toClient=%d", len(sv), len(cl))
	}
	for name, pk := range map[string]packet.Packet{"server": sv[0], "client": cl[0]} {
		ev, ok := pk.(*packet.ActorEvent)
		if !ok || ev.EntityRuntimeID != 100 || ev.EventType != 46 || ev.EventData != 0 {
			t.Errorf("%s event = %#v", name, pk)
		}
	}
	// Throttled by the 1000 ms interval.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, auth)
	if len(env.ServerPackets())+len(env.ClientPackets()) != 0 {
		t.Error("Animator must respect the interval")
	}

	// Short interval, Jump animation, client only.
	for k, v := range map[string]any{"interval": 50, "animation": "Jump", "server_bound": false, "client_bound": true} {
		if _, err := m.SetValue("Animator", k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	env.ClearPackets()
	time.Sleep(70 * time.Millisecond)
	m.Process(env, modules.Serverbound, auth)
	if len(env.ServerPackets()) != 0 || len(env.ClientPackets()) != 1 || env.ClientPackets()[0].(*packet.ActorEvent).EventType != 1 {
		t.Errorf("Jump client-only: toServer=%v toClient=%v", env.ServerPackets(), env.ClientPackets())
	}
	// Neither side: nothing at all.
	if _, err := m.SetValue("Animator", "client_bound", false); err != nil {
		t.Fatal(err)
	}
	env.ClearPackets()
	time.Sleep(70 * time.Millisecond)
	m.Process(env, modules.Serverbound, auth)
	if len(env.ServerPackets())+len(env.ClientPackets()) != 0 {
		t.Errorf("both bounds off must send nothing")
	}
	// The enum accepts every label and rejects unknown ones.
	for name := range wantIDs {
		if _, err := m.SetValue("Animator", "animation", name); err != nil {
			t.Errorf("animation %q rejected: %v", name, err)
		}
	}
	if _, err := m.SetValue("Animator", "animation", "Backflip"); err == nil {
		t.Error("unknown animation should be rejected")
	}
}

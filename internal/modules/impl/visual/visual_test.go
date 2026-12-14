package visual

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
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

func TestSetTimeReplacesAndInjects(t *testing.T) {
	m, env := setup(t, "SetTime")

	// Server SetTime is rewritten to the configured value (default 6000).
	out := m.Process(env, modules.Clientbound, &packet.SetTime{Time: 18000})
	if len(out) != 1 {
		t.Fatalf("expected 1 packet, got %d", len(out))
	}
	st, ok := out[0].(*packet.SetTime)
	if !ok || st.Time != 6000 {
		t.Fatalf("expected SetTime(6000), got %#v", out[0])
	}
	// Serverbound packets are untouched.
	in := &packet.SetTime{Time: 18000}
	if out := m.Process(env, modules.Serverbound, in); len(out) != 1 || out[0] != in {
		t.Fatalf("serverbound SetTime should pass through: %#v", out)
	}

	// Changing the value: the next PlayerAuthInput tick pushes it to the client.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{})
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Fatalf("unchanged value must not be re-injected immediately, got %#v", pkts)
	}
	if _, err := m.SetValue("SetTime", "time", 13000); err != nil {
		t.Fatal(err)
	}
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{})
	cl := env.ClientPackets()
	if len(cl) != 1 {
		t.Fatalf("expected 1 injected SetTime after value change, got %d", len(cl))
	}
	if injected, ok := cl[0].(*packet.SetTime); !ok || injected.Time != 13000 {
		t.Fatalf("injected packet = %#v", cl[0])
	}
	// Next tick does not inject again (throttled).
	env.ClearPackets()
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{})
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Fatalf("keep-alive should be throttled, got %d packets", len(pkts))
	}
	// Server SetTime with the new value passes through untouched.
	same := &packet.SetTime{Time: 13000}
	if out := m.Process(env, modules.Clientbound, same); len(out) != 1 || out[0] != same {
		t.Errorf("SetTime already at configured value should pass through")
	}
	// 999999 is clamped by SetValue to 24000.
	if _, err := m.SetValue("SetTime", "time", 999999); err != nil {
		t.Fatal(err)
	}
	if got := m.Value("SetTime", "time"); got != 24000 {
		t.Errorf("time = %v, want 24000", got)
	}
}

func TestAntiBadEffects(t *testing.T) {
	m, env := setup(t, "AntiBadEffects")
	env.ObserveTick(20, mgl32.Vec3{0, 64, 0}, 0, 0)

	// Periodic: night vision ADD + REMOVE for the three blocked effects.
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{Tick: 21})
	got := map[string]*packet.MobEffect{}
	for _, pk := range env.ClientPackets() {
		eff, ok := pk.(*packet.MobEffect)
		if !ok {
			t.Fatalf("unexpected packet %T", pk)
		}
		if eff.EntityRuntimeID != 100 || eff.Particles {
			t.Errorf("effect packet header = %+v", eff)
		}
		got[opName(eff.Operation)+":"+itoa(int(eff.EffectType))] = eff
	}
	if eff := got["add:16"]; eff == nil || eff.Amplifier != 2 || eff.Duration != 360000 {
		t.Errorf("night vision packet = %#v", got["add:16"])
	}
	for _, typ := range []int{15, 30, 9} {
		if eff := got["remove:"+itoa(typ)]; eff == nil || eff.Duration != 0 {
			t.Errorf("missing REMOVE for effect %d: %v", typ, got)
		}
	}
	// Same tick → throttled, nothing sent.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, &packet.PlayerAuthInput{Tick: 21})
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("effect upkeep must run once per tick boundary, got %d packets", len(pkts))
	}

	// Hurt camera shake of the local player is dropped; other entities pass.
	hurtLocal := &packet.ActorEvent{EntityRuntimeID: 100, EventType: packet.ActorEventHurt}
	if out := m.Process(env, modules.Clientbound, hurtLocal); len(out) != 0 {
		t.Error("local hurt event must be dropped (No Hurt Cam)")
	}
	hurtOther := &packet.ActorEvent{EntityRuntimeID: 999, EventType: packet.ActorEventHurt}
	if out := m.Process(env, modules.Clientbound, hurtOther); len(out) != 1 || out[0] != hurtOther {
		t.Error("other entities' hurt events must pass")
	}

	// ON_FIRE flag stripped from local SetActorData, other metadata preserved.
	meta := protocol.EntityMetadata{protocol.EntityDataKeyFlags: int64(1) | int64(1)<<3, protocol.EntityDataKeyName: "Steve"}
	fire := &packet.SetActorData{EntityRuntimeID: 100, EntityMetadata: meta, Tick: 7}
	out := m.Process(env, modules.Clientbound, fire)
	if len(out) != 1 || out[0] == fire {
		t.Fatalf("ON_FIRE SetActorData should be replaced")
	}
	fixed := out[0].(*packet.SetActorData)
	if fixed.EntityMetadata.Flag(protocol.EntityDataKeyFlags, 0) {
		t.Error("ON_FIRE flag is still set")
	}
	if !fixed.EntityMetadata.Flag(protocol.EntityDataKeyFlags, 3) {
		t.Error("other flag bits must be preserved")
	}
	if fixed.EntityMetadata[protocol.EntityDataKeyName] != "Steve" || fixed.Tick != 7 {
		t.Error("other metadata / tick must be preserved")
	}
	if !meta.Flag(protocol.EntityDataKeyFlags, 0) {
		t.Error("the original metadata map must not be mutated")
	}
	clean := &packet.SetActorData{EntityRuntimeID: 100, EntityMetadata: protocol.EntityMetadata{protocol.EntityDataKeyFlags: int64(1) << 3}}
	if out := m.Process(env, modules.Clientbound, clean); out[0] != clean {
		t.Error("SetActorData without ON_FIRE must pass through")
	}

	// Blindness (15), Darkness (30), Nausea (9) are dropped; beneficial effects pass.
	for _, id := range []int32{packet.EffectBlindness, effectDarknessID, packet.EffectNausea} {
		bad := &packet.MobEffect{EntityRuntimeID: 100, Operation: packet.MobEffectAdd, EffectType: id}
		if out := m.Process(env, modules.Clientbound, bad); len(out) != 0 {
			t.Errorf("bad effect %d should be dropped", id)
		}
	}
	good := &packet.MobEffect{EntityRuntimeID: 100, Operation: packet.MobEffectAdd, EffectType: packet.EffectSpeed}
	remove := &packet.MobEffect{EntityRuntimeID: 100, Operation: packet.MobEffectRemove, EffectType: packet.EffectBlindness}
	otherBad := &packet.MobEffect{EntityRuntimeID: 999, Operation: packet.MobEffectAdd, EffectType: packet.EffectBlindness}
	for _, pk := range []packet.Packet{good, remove, otherBad} {
		if out := m.Process(env, modules.Clientbound, pk); len(out) != 1 || out[0] != pk {
			t.Errorf("%T should pass through", pk)
		}
	}

	// Turning the settings off lets the corresponding packets through.
	for _, key := range []string{"remove_blindness", "remove_darkness", "remove_nausea", "no_hurt_cam", "no_fire"} {
		if _, err := m.SetValue("AntiBadEffects", key, false); err != nil {
			t.Fatal(err)
		}
	}
	if out := m.Process(env, modules.Clientbound, hurtLocal); len(out) != 1 {
		t.Error("No Hurt Cam off: hurt event should pass")
	}
	if out := m.Process(env, modules.Clientbound, fire); out[0] != fire {
		t.Error("No Fire off: SetActorData should pass untouched")
	}
	blind := &packet.MobEffect{EntityRuntimeID: 100, Operation: packet.MobEffectAdd, EffectType: packet.EffectBlindness}
	if out := m.Process(env, modules.Clientbound, blind); len(out) != 1 {
		t.Error("Remove Blindness off: blindness should pass")
	}
}

func opName(op byte) string {
	switch op {
	case packet.MobEffectAdd:
		return "add"
	case packet.MobEffectRemove:
		return "remove"
	case packet.MobEffectModify:
		return "modify"
	}
	return "?"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func TestFakeXP(t *testing.T) {
	m, env := setup(t, "FakeXP")
	auth := &packet.PlayerAuthInput{}
	m.Process(env, modules.Serverbound, auth)
	cl := env.ClientPackets()
	if len(cl) != 1 {
		t.Fatalf("expected one XP event, got %d", len(cl))
	}
	ev, ok := cl[0].(*packet.ActorEvent)
	if !ok || ev.EntityRuntimeID != 100 || ev.EventType != actorEventPlayerAddXPLevels || ev.EventData != 1 {
		t.Errorf("XP event = %#v", cl[0])
	}
	// Interval not elapsed: throttled.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, auth)
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("FakeXP must respect the interval, got %d packets", len(pkts))
	}
	// Short interval + more levels → event again.
	if _, err := m.SetValue("FakeXP", "interval", 100); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetValue("FakeXP", "levels", 7); err != nil {
		t.Fatal(err)
	}
	time.Sleep(120 * time.Millisecond)
	m.Process(env, modules.Serverbound, auth)
	cl = env.ClientPackets()
	if len(cl) != 1 || cl[0].(*packet.ActorEvent).EventData != 7 {
		t.Errorf("second XP event = %#v, want data 7", cl)
	}
	// Clientbound PlayerAuthInput does not trigger anything.
	env.ClearPackets()
	time.Sleep(120 * time.Millisecond)
	m.Process(env, modules.Clientbound, auth)
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Error("clientbound packets must not trigger FakeXP")
	}
}

func TestWeatherChanger(t *testing.T) {
	m, env := setup(t, "WeatherChanger")
	auth := &packet.PlayerAuthInput{Position: mgl32.Vec3{1, 2, 3}}

	// Clear (default): STOP_RAINING + STOP_THUNDERSTORM at the player's position.
	m.Process(env, modules.Serverbound, auth)
	cl := env.ClientPackets()
	if len(cl) != 2 {
		t.Fatalf("Clear: expected 2 level events, got %d", len(cl))
	}
	want := []struct {
		event int32
		data  int32
	}{{levelEventStopRaining, 0}, {levelEventStopThunderstorm, 0}}
	for i, w := range want {
		ev, ok := cl[i].(*packet.LevelEvent)
		if !ok || ev.EventType != w.event || ev.EventData != w.data || ev.Position != auth.Position {
			t.Errorf("Clear event %d = %#v, want type %d data %d at %v", i, cl[i], w.event, w.data, auth.Position)
		}
	}
	// Throttled to 10 ms.
	env.ClearPackets()
	m.Process(env, modules.Serverbound, auth)
	if pkts := env.ClientPackets(); len(pkts) != 0 {
		t.Errorf("weather must be throttled to 10ms, got %d packets", len(pkts))
	}

	// Rain: + START_RAINING(3001, 10000). Thunderstorm: + START_THUNDERSTORM(3002, 10000).
	for mode, wantEvents := range map[string][]int32{
		"Rain":         {levelEventStopRaining, levelEventStopThunderstorm, levelEventStartRaining},
		"Thunderstorm": {levelEventStopRaining, levelEventStopThunderstorm, levelEventStartRaining, levelEventStartThunderstorm},
	} {
		if _, err := m.SetValue("WeatherChanger", "weather", mode); err != nil {
			t.Fatal(err)
		}
		time.Sleep(12 * time.Millisecond)
		env.ClearPackets()
		m.Process(env, modules.Serverbound, auth)
		cl := env.ClientPackets()
		if len(cl) != len(wantEvents) {
			t.Fatalf("%s: expected %d events, got %d", mode, len(wantEvents), len(cl))
		}
		for i, evType := range wantEvents {
			ev := cl[i].(*packet.LevelEvent)
			wantData := int32(0)
			if evType == levelEventStartRaining || evType == levelEventStartThunderstorm {
				wantData = 10000
			}
			if ev.EventType != evType || ev.EventData != wantData {
				t.Errorf("%s: event %d = type %d data %d, want type %d data %d", mode, i, ev.EventType, ev.EventData, evType, wantData)
			}
		}
	}

	// Server weather events are dropped, others pass.
	for _, id := range []int32{levelEventStartRaining, levelEventStartThunderstorm, levelEventStopRaining, levelEventStopThunderstorm} {
		ev := &packet.LevelEvent{EventType: id}
		if out := m.Process(env, modules.Clientbound, ev); len(out) != 0 {
			t.Errorf("server weather event %d should be dropped", id)
		}
	}
	other := &packet.LevelEvent{EventType: 1000}
	if out := m.Process(env, modules.Clientbound, other); len(out) != 1 || out[0] != other {
		t.Error("non-weather level events must pass")
	}
}

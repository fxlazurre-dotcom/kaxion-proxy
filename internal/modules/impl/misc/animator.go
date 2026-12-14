package misc

import (
	"fmt"
	"sync"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// Actor event IDs as they go on the wire in the current protocol. gophertunnel's
// ActorEvent constants drift from the protocol IDs after ID 20 (they miss
// LOVE_PARTICLES and others), so the IDs needed here are spelled out explicitly.
const (
	actorEventJump                    = 1
	actorEventDeath                   = 3
	actorEventShakeWetness            = 8
	actorEventEatGrass                = 10
	actorEventLoveParticles           = 22
	actorEventGuardianAttackAnimation = 28
	actorEventEatingItem              = 40
	actorEventDeathSmokeCloud         = 42
	actorEventConsumeTotem            = 46
	actorEventStartSwimming           = 51
)

// animatorEvents lists the animation choices in order with their actor event IDs.
var animatorEvents = []struct {
	name string
	id   byte
}{
	{"Totem Of Undying", actorEventConsumeTotem},
	{"Shake Wet", actorEventShakeWetness},
	{"Eat Item", actorEventEatingItem},
	{"Start Swimming", actorEventStartSwimming},
	{"Death Smoke", actorEventDeathSmokeCloud},
	{"Guardian Attack", actorEventGuardianAttackAnimation},
	{"Jump", actorEventJump},
	{"Death", actorEventDeath},
	{"Love Particles", actorEventLoveParticles},
	{"Eat Grass", actorEventEatGrass},
}

// Animator plays the selected actor animation on the local player every
// Interval milliseconds, towards the server and/or the client.
type Animator struct {
	mu   sync.Mutex
	last time.Time
}

func (*Animator) Name() string     { return "Animator" }
func (*Animator) Category() string { return "Misc" }
func (*Animator) Description() string {
	return "Plays an actor animation (totem, wet shake, eating, swimming, death smoke, guardian attack, jump, death, love particles, eating grass) on your player every Interval ms, sent to the server and/or your client."
}
func (*Animator) Settings() []modules.Setting {
	names := make([]string, len(animatorEvents))
	for i, ev := range animatorEvents {
		names[i] = ev.name
	}
	return []modules.Setting{
		{Key: "animation", Label: "Animation", Type: modules.TypeEnum, Default: names[0], Options: names},
		{Key: "interval", Label: "Interval (ms)", Type: modules.TypeInt, Default: 1000, Min: 50, Max: 10000, Step: 50},
		{Key: "server_bound", Label: "Server Bound", Type: modules.TypeBool, Default: true},
		{Key: "client_bound", Label: "Client Bound", Type: modules.TypeBool, Default: true},
	}
}

func (a *Animator) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir != modules.Serverbound {
		return nil, modules.Pass
	}
	if _, ok := pk.(*packet.PlayerAuthInput); !ok {
		return nil, modules.Pass
	}
	interval := time.Duration(vals.Int("interval", 1000)) * time.Millisecond
	if interval <= 0 {
		interval = time.Second
	}
	a.mu.Lock()
	if !a.last.IsZero() && time.Since(a.last) < interval {
		a.mu.Unlock()
		return nil, modules.Pass
	}
	a.last = time.Now()
	a.mu.Unlock()

	server := vals.Bool("server_bound", true)
	client := vals.Bool("client_bound", true)
	if !server && !client {
		return nil, modules.Pass
	}
	name := vals.String("animation", animatorEvents[0].name)
	var id byte
	found := false
	for _, ev := range animatorEvents {
		if ev.name == name {
			id, found = ev.id, true
			break
		}
	}
	if !found {
		env.Logf("warn", "animator: unknown animation %q", name)
		return nil, modules.Pass
	}
	event := &packet.ActorEvent{EntityRuntimeID: env.LocalRuntimeID(), EventType: id, EventData: 0}
	if server {
		_ = env.SendToServer(event)
	}
	if client {
		_ = env.SendToClient(event)
	}
	return nil, modules.Pass
}

// init guards against duplicate animation names in the option list.
func init() {
	seen := map[string]bool{}
	for _, ev := range animatorEvents {
		if seen[ev.name] {
			panic(fmt.Sprintf("modules: duplicate animator event %q", ev.name))
		}
		seen[ev.name] = true
	}
}

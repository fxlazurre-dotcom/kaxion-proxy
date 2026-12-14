package visual

import (
	"sync"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// effectDarknessID is the Darkness mob effect ID, which gophertunnel does not
// wrap in a constant yet.
const effectDarknessID = 30

// AntiBadEffects removes negative visual effects and effects on the client:
// keeps Night Vision applied, drops the hurt camera shake, removes the ON_FIRE
// flag from the local entity and blocks Blindness, Darkness and Nausea.
type AntiBadEffects struct {
	mu             sync.Mutex
	hasNV          bool
	lastNVTick     uint64
	hasRemove      bool
	lastRemoveTick uint64
}

func (*AntiBadEffects) Name() string     { return "AntiBadEffects" }
func (*AntiBadEffects) Category() string { return "Visual" }
func (*AntiBadEffects) Description() string {
	return "Client-side effect control: Night Vision is kept applied, the hurt camera shake is removed, the ON_FIRE flag is stripped from your entity, and Blindness / Darkness / Nausea are blocked as soon as the server tries to add them."
}
func (*AntiBadEffects) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "night_vision", Label: "Night Vision", Type: modules.TypeBool, Default: true},
		{Key: "no_hurt_cam", Label: "No Hurt Cam", Type: modules.TypeBool, Default: true},
		{Key: "no_fire", Label: "No Fire", Type: modules.TypeBool, Default: true},
		{Key: "remove_blindness", Label: "Remove Blindness", Type: modules.TypeBool, Default: true},
		{Key: "remove_darkness", Label: "Remove Darkness", Type: modules.TypeBool, Default: true},
		{Key: "remove_nausea", Label: "Remove Nausea", Type: modules.TypeBool, Default: true},
	}
}

func (a *AntiBadEffects) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	runtimeID := env.LocalRuntimeID()
	tick := env.Local().Tick()

	nightVision := vals.Bool("night_vision", true)
	noHurtCam := vals.Bool("no_hurt_cam", true)
	noFire := vals.Bool("no_fire", true)
	noBlindness := vals.Bool("remove_blindness", true)
	noDarkness := vals.Bool("remove_darkness", true)
	noNausea := vals.Bool("remove_nausea", true)

	// Once per tick with tick%20 == 0: keep Night Vision up, and send REMOVE
	// for the bad effects that were blocked (in case they were already active).
	if dir == modules.Serverbound {
		if _, ok := pk.(*packet.PlayerAuthInput); !ok {
			return nil, modules.Pass
		}
		if tick%20 != 0 {
			return nil, modules.Pass
		}
		a.mu.Lock()
		runNV := nightVision && (!a.hasNV || a.lastNVTick != tick)
		runRemove := (noBlindness || noDarkness || noNausea) && (!a.hasRemove || a.lastRemoveTick != tick)
		if runNV {
			a.hasNV, a.lastNVTick = true, tick
		}
		if runRemove {
			a.hasRemove, a.lastRemoveTick = true, tick
		}
		a.mu.Unlock()

		if runNV {
			a.sendEffect(env, packet.MobEffectAdd, packet.EffectNightVision, 2, 360000)
		}
		if runRemove {
			if noBlindness {
				a.sendEffect(env, packet.MobEffectRemove, packet.EffectBlindness, 0, 0)
			}
			if noDarkness {
				a.sendEffect(env, packet.MobEffectRemove, effectDarknessID, 0, 0)
			}
			if noNausea {
				a.sendEffect(env, packet.MobEffectRemove, packet.EffectNausea, 0, 0)
			}
		}
		return nil, modules.Pass
	}

	// Clientbound filtering.
	switch p := pk.(type) {
	case *packet.ActorEvent:
		if noHurtCam && p.EntityRuntimeID == runtimeID && p.EventType == packet.ActorEventHurt {
			return nil, modules.Drop
		}

	case *packet.SetActorData:
		if noFire && p.EntityRuntimeID == runtimeID && p.EntityMetadata.Flag(protocol.EntityDataKeyFlags, 0) {
			meta := make(protocol.EntityMetadata, len(p.EntityMetadata))
			for k, v := range p.EntityMetadata {
				meta[k] = v
			}
			meta.UnsetFlag(protocol.EntityDataKeyFlags, 0) // EntityFlagOnFire
			cp := *p
			cp.EntityMetadata = meta
			return []packet.Packet{&cp}, modules.Replace
		}

	case *packet.MobEffect:
		if p.Operation != packet.MobEffectAdd || p.EntityRuntimeID != runtimeID {
			return nil, modules.Pass
		}
		switch {
		case noBlindness && p.EffectType == packet.EffectBlindness:
			return nil, modules.Drop
		case noDarkness && p.EffectType == effectDarknessID:
			return nil, modules.Drop
		case noNausea && p.EffectType == packet.EffectNausea:
			return nil, modules.Drop
		}
	}
	return nil, modules.Pass
}

func (a *AntiBadEffects) sendEffect(env modules.Env, operation byte, effectType, amplifier, duration int32) {
	if err := env.SendToClient(&packet.MobEffect{
		EntityRuntimeID: env.LocalRuntimeID(),
		Operation:       operation,
		EffectType:      effectType,
		Amplifier:       amplifier,
		Particles:       false,
		Duration:        duration,
	}); err != nil {
		env.Logf("error", "antibadeffects: send effect %d: %v", effectType, err)
	}
}

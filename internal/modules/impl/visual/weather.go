package visual

import (
	"sync"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// Level event IDs for weather.
const (
	levelEventStartRaining      = packet.LevelEventStartRaining
	levelEventStartThunderstorm = packet.LevelEventStartThunderstorm
	levelEventStopRaining       = packet.LevelEventStopRaining
	levelEventStopThunderstorm  = packet.LevelEventStopThunderstorm
)

// WeatherChanger forces the client-side weather. Server weather level events
// are dropped; on every PlayerAuthInput tick (throttled to 10 ms) the client is
// sent the weather level events of the configured mode.
type WeatherChanger struct {
	mu           sync.Mutex
	lastUpdate   time.Time
	lastPosition mgl32.Vec3
}

func (*WeatherChanger) Name() string     { return "WeatherChanger" }
func (*WeatherChanger) Category() string { return "Visual" }
func (*WeatherChanger) Description() string {
	return "Forces client-side weather: Clear, Rain or Thunderstorm. Server weather events are ignored and the chosen weather is re-sent to your client every tick."
}
func (*WeatherChanger) Settings() []modules.Setting {
	return []modules.Setting{
		{Key: "weather", Label: "Weather", Type: modules.TypeEnum, Default: "Clear", Options: []string{"Clear", "Rain", "Thunderstorm"}},
	}
}

func isWeatherEvent(eventType int32) bool {
	return eventType == levelEventStartRaining || eventType == levelEventStopRaining ||
		eventType == levelEventStartThunderstorm || eventType == levelEventStopThunderstorm
}

func (w *WeatherChanger) Handle(env modules.Env, dir modules.Direction, pk packet.Packet, vals modules.Values) ([]packet.Packet, modules.Verdict) {
	if dir == modules.Clientbound {
		if ev, ok := pk.(*packet.LevelEvent); ok && isWeatherEvent(ev.EventType) {
			return nil, modules.Drop
		}
		return nil, modules.Pass
	}
	auth, ok := pk.(*packet.PlayerAuthInput)
	if !ok {
		return nil, modules.Pass
	}
	mode := vals.String("weather", "Clear")

	w.mu.Lock()
	defer w.mu.Unlock()
	w.lastPosition = auth.Position
	if !w.lastUpdate.IsZero() && time.Since(w.lastUpdate) < 10*time.Millisecond {
		return nil, modules.Pass
	}
	w.lastUpdate = time.Now()

	w.send(env, levelEventStopRaining, 0)
	w.send(env, levelEventStopThunderstorm, 0)
	if mode == "Rain" || mode == "Thunderstorm" {
		w.send(env, levelEventStartRaining, 10000)
	}
	if mode == "Thunderstorm" {
		w.send(env, levelEventStartThunderstorm, 10000)
	}
	return nil, modules.Pass
}

func (w *WeatherChanger) send(env modules.Env, eventType int32, data int32) {
	if err := env.SendToClient(&packet.LevelEvent{
		EventType: eventType,
		Position:  w.lastPosition,
		EventData: data,
	}); err != nil {
		env.Logf("error", "weatherchanger: send event %d: %v", eventType, err)
	}
}

package control

import (
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
	"kaxiom/internal/modules/impl/all"
)

// cmdEnv is a minimal modules.Env for testing in-game commands and forms.
type cmdEnv struct {
	name      string
	toClient  []packet.Packet
	toServer  []packet.Packet
	logs      []string
	runtimeID uint64
	local     *modules.PlayerState
	entities  *modules.EntityTracker
}

func (e *cmdEnv) SendToServer(pk packet.Packet) error {
	e.toServer = append(e.toServer, pk)
	return nil
}
func (e *cmdEnv) SendToClient(pk packet.Packet) error {
	e.toClient = append(e.toClient, pk)
	e.Local().ObserveClientbound(pk, e.runtimeID)
	return nil
}
func (e *cmdEnv) Logf(level, format string, args ...any) {
	e.logs = append(e.logs, level+": "+format)
}
func (e *cmdEnv) PlayerName() string     { return e.name }
func (e *cmdEnv) LocalRuntimeID() uint64 { return e.runtimeID }
func (e *cmdEnv) Local() *modules.PlayerState {
	if e.local == nil {
		e.local = modules.NewPlayerState()
	}
	return e.local
}
func (e *cmdEnv) Entities() *modules.EntityTracker {
	if e.entities == nil {
		e.entities = modules.NewEntityTracker()
	}
	return e.entities
}
func (e *cmdEnv) SetModuleEnabled(string, bool) {}

// textReplies returns the messages of all Text packets sent to the client.
func (e *cmdEnv) textReplies() []string {
	var out []string
	for _, pk := range e.toClient {
		if t, ok := pk.(*packet.Text); ok {
			out = append(out, t.Message)
		}
	}
	return out
}

func (e *cmdEnv) lastText() string {
	r := e.textReplies()
	if len(r) == 0 {
		return ""
	}
	return r[len(r)-1]
}

// newTestHandler returns a Handler with all modules registered and zero delays
// (production delays exist only because the game auto-cancels forms sent while
// chat is still open; tests drive the state machine synchronously).
func newTestHandler() (*Handler, *modules.Manager, *cmdEnv) {
	mm := modules.NewManager()
	all.Register(mm)
	h := NewHandler(mm)
	h.openDelay, h.transitionDelay, h.retryDelay = 0, 0, 0
	return h, mm, &cmdEnv{name: "Steve"}
}

func chatText(msg string) *packet.Text {
	return &packet.Text{TextType: packet.TextTypeChat, Message: msg}
}

func TestChatCommandToggleAndHelp(t *testing.T) {
	h, mm, env := newTestHandler()

	// Normal chat and non-chat packets are not commands.
	if h.Handle(env, chatText("hello")) {
		t.Error("plain chat must not be consumed")
	}
	if h.Handle(env, &packet.Text{TextType: packet.TextTypeTranslation, Message: ".help"}) {
		t.Error("only chat-type Text packets can be commands")
	}
	if h.Handle(env, &packet.Text{TextType: packet.TextTypeChat, Message: "."}) {
		t.Error("a lone dot is not a command")
	}
	// .help is consumed and answers with the command list.
	if !h.Handle(env, chatText(".help")) {
		t.Error(".help must be consumed")
	}
	helpAll := strings.Join(env.textReplies(), "\n")
	for _, want := range []string{"commands", ".speed on", ".set <module> <setting> <value>", ".settime", ".openconfig", ".modules"} {
		if !strings.Contains(helpAll, want) {
			t.Errorf(".help output missing %q: %s", want, helpAll)
		}
	}

	// .speed on enables the module.
	env.toClient = nil
	if !h.Handle(env, chatText(".speed on")) {
		t.Fatal(".speed on must be consumed")
	}
	if !mm.Enabled("Speed") {
		t.Error(".speed on did not enable Speed")
	}
	if got := env.lastText(); !strings.Contains(got, "Speed") || !strings.Contains(got, "enabled") {
		t.Errorf("reply = %q", got)
	}
	// Again: already enabled.
	env.toClient = nil
	h.Handle(env, chatText(".speed on"))
	if got := env.lastText(); !strings.Contains(got, "already enabled") {
		t.Errorf("second .speed on reply = %q", got)
	}

	// .settime on|off controls the SetTime module; generic toggling works for
	// modules without a dedicated command (case-insensitive, aliases too).
	env.toClient = nil
	h.Handle(env, chatText(".SETTIME ON"))
	if !mm.Enabled("SetTime") {
		t.Error(".SETTIME ON did not enable SetTime")
	}
	if got := env.lastText(); !strings.Contains(got, "SetTime") || !strings.Contains(got, "enabled") {
		t.Errorf("reply = %q", got)
	}
	env.toClient = nil
	h.Handle(env, chatText(".autorespawn"))
	if !mm.Enabled("Auto Respawn") {
		t.Error(".autorespawn did not toggle Auto Respawn")
	}
	env.toClient = nil
	h.Handle(env, chatText(".aimassist on"))
	if !mm.Enabled("AimAssist") {
		t.Error(".aimassist on did not enable AimAssist")
	}
	env.toClient = nil
	h.Handle(env, chatText(".settime off"))
	if mm.Enabled("SetTime") || !strings.Contains(env.lastText(), "disabled") {
		t.Errorf(".settime off failed: enabled=%v reply=%q", mm.Enabled("SetTime"), env.lastText())
	}
	h.Handle(env, chatText(".speed off"))
	if mm.Enabled("Speed") {
		t.Error(".speed off did not disable Speed")
	}

	// Unknown module.
	env.toClient = nil
	h.Handle(env, chatText(".fly on"))
	if got := env.lastText(); !strings.Contains(got, "Module not found") {
		t.Errorf("unknown module reply = %q", got)
	}
	// Commands are consumed and never injected upstream.
	if len(env.toServer) != 0 {
		t.Errorf("commands must not be sent upstream, got %d packets", len(env.toServer))
	}
}

func TestChatCommandSetAndSetTimeAndSpeedValue(t *testing.T) {
	h, mm, env := newTestHandler()

	h.Handle(env, chatText(".set speed speed 0.35"))
	if got := mm.Value("Speed", "speed"); got != 0.35 {
		t.Errorf("speed = %v, want 0.35", got)
	}
	if got := env.lastText(); !strings.Contains(got, "0.35") {
		t.Errorf("reply = %q", got)
	}
	// Clamping happens in SetValue and is reported back.
	env.toClient = nil
	h.Handle(env, chatText(".set speed speed 99"))
	if got := mm.Value("Speed", "speed"); got != 1.0 || !strings.Contains(env.lastText(), "1") {
		t.Errorf("speed = %v, reply = %q, want clamped 1.0", got, env.lastText())
	}
	env.toClient = nil
	h.Handle(env, chatText(".set speed mode motion"))
	if got := mm.Value("Speed", "mode"); got != "Motion" {
		t.Errorf("mode = %v, want Motion", got)
	}
	// Multi-word string value.
	h.Handle(env, chatText(".set chatsuffix suffix | hello world"))
	if got := mm.Value("Chat Suffix", "suffix"); got != "| hello world" {
		t.Errorf("suffix = %q", got)
	}
	// Errors.
	env.toClient = nil
	h.Handle(env, chatText(".set speed mode warp"))
	if got := env.lastText(); !strings.Contains(got, "must be one of") {
		t.Errorf("bad enum reply = %q", got)
	}
	env.toClient = nil
	h.Handle(env, chatText(".set nope x 1"))
	if got := env.lastText(); !strings.Contains(got, "Module not found") {
		t.Errorf("bad module reply = %q", got)
	}
	env.toClient = nil
	h.Handle(env, chatText(".set"))
	if got := env.lastText(); !strings.Contains(got, "Usage") {
		t.Errorf("usage reply = %q", got)
	}

	// .settime <ticks> sets the value and enables the module.
	env.toClient = nil
	h.Handle(env, chatText(".settime 13000"))
	if got := mm.Value("SetTime", "time"); got != 13000 || !mm.Enabled("SetTime") {
		t.Errorf("SetTime.time = %v enabled=%v", got, mm.Enabled("SetTime"))
	}
	if got := env.lastText(); !strings.Contains(got, "13000") {
		t.Errorf("reply = %q", got)
	}
	// Out of range is clamped.
	h.Handle(env, chatText(".settime 99999"))
	if got := mm.Value("SetTime", "time"); got != 24000 {
		t.Errorf("SetTime.time = %v, want clamped 24000", got)
	}
	env.toClient = nil
	h.Handle(env, chatText(".settime abc"))
	if got := env.lastText(); !strings.Contains(got, "Usage") {
		t.Errorf("bad settime reply = %q", got)
	}
	// Query form.
	env.toClient = nil
	h.Handle(env, chatText(".settime"))
	if got := env.lastText(); !strings.Contains(got, "24000") {
		t.Errorf("query reply = %q", got)
	}

	// .speed <value> sets speed and enables Speed.
	env.toClient = nil
	h.Handle(env, chatText(".speed 0.4"))
	if got := mm.Value("Speed", "speed"); got != 0.4 || !mm.Enabled("Speed") {
		t.Errorf("speed=%v enabled=%v", got, mm.Enabled("Speed"))
	}
	// .speed without arguments and with an invalid value.
	env.toClient = nil
	h.Handle(env, chatText(".speed"))
	all := strings.Join(env.textReplies(), "\n")
	if !strings.Contains(all, "speed=0.4") || !strings.Contains(all, "Usage") {
		t.Errorf(".speed status = %q", all)
	}
	env.toClient = nil
	h.Handle(env, chatText(".speed fast"))
	if got := env.lastText(); !strings.Contains(got, "must be a number") {
		t.Errorf("bad speed reply = %q", got)
	}
	// .modules lists modules with state and settings.
	env.toClient = nil
	h.Handle(env, chatText(".modules"))
	all = strings.Join(env.textReplies(), "\n")
	for _, want := range []string{"Speed", "SetTime", "ON", "speed=0.4", "Packet Logger"} {
		if !strings.Contains(all, want) {
			t.Errorf(".modules output missing %q: %s", want, all)
		}
	}
	// Wrong argument counts for module commands.
	env.toClient = nil
	h.Handle(env, chatText(".aimassist sideways"))
	if got := env.lastText(); !strings.Contains(got, "Usage") {
		t.Errorf("bad module command reply = %q", got)
	}
}

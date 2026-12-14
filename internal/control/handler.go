// Package control implements kaxiom's in-game control interface, driven entirely
// from the Minecraft chat:
//
//   - "." chat commands such as ".help", ".speed on", ".settime 13000" or
//     ".openconfig" (commands.go);
//   - the interactive config forms opened by ".openconfig": a module list (menu
//     form) → the screen of one module (buttons that apply instantly) → a
//     one-control popup with a slider or text input (forms.go).
//
// The relay calls Handler.Handle for every serverbound packet before the
// module pipeline; consumed packets never reach the upstream server.
package control

import (
	"fmt"
	"sync"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
)

// Config form timing. A ModalFormRequest that reaches the client while the chat
// screen (or another form) is still open is immediately answered with
// ModalFormResponse{ResponseData: absent, CancelReason: UserBusy} — the client
// never shows it. So a form is sent after a short delay and, while the game
// keeps answering "busy", it is re-sent until the open window (10 seconds by
// default) runs out, giving the player time to close the chat or any screen.
const (
	defaultOpenDelay       = 350 * time.Millisecond
	defaultTransitionDelay = 120 * time.Millisecond
	defaultRetryDelay      = 450 * time.Millisecond
	// defaultOpenWindow is how long the handler keeps retrying a form that the
	// game auto-cancels as busy.
	defaultOpenWindow = 10 * time.Second
	// maxBusyRetries is a hard safety cap on top of the time window.
	maxBusyRetries = 30
)

// formCtx describes the kaxiom form currently active for a player:
//
//	categories — list of module categories (Combat, Motion, Visual, HUD, Misc, Chat, Debug)
//	menu       — list of modules in one category (form with buttons)
//	module     — screen of one module: buttons for "Enabled", every setting and "Back"
//	setting    — popup with a single slider (numbers) or text input (strings)
type formCtx struct {
	kind     string
	category string
	module   string
	key      string
}

// Handler holds the config form state of all players and the timing settings.
type Handler struct {
	// Modules is the shared module manager the commands and forms operate on.
	Modules *modules.Manager

	// OverlayEnabled and SetOverlay are optional hooks wired by the UI so the
	// in-game ".test-clickgui on|off" command controls the external overlay.
	// When nil the command replies that the overlay hook is not available.
	OverlayEnabled func() bool
	SetOverlay     func(bool) bool

	mu sync.Mutex
	// formCur is the form currently active per player, formBusy counts
	// consecutive "busy" auto-cancels and formDeadline holds the end of each
	// player's retry window.
	formCur      map[string]*formCtx
	formBusy     map[string]int
	formDeadline map[string]time.Time

	// Timing knobs; fields rather than constants so tests can zero the delays.
	openDelay       time.Duration
	transitionDelay time.Duration
	retryDelay      time.Duration
	openWindow      time.Duration
}

// NewHandler returns a Handler for the given module manager.
func NewHandler(mm *modules.Manager) *Handler {
	if mm == nil {
		mm = modules.NewManager()
	}
	return &Handler{
		Modules:         mm,
		formCur:         map[string]*formCtx{},
		formBusy:        map[string]int{},
		formDeadline:    map[string]time.Time{},
		openDelay:       defaultOpenDelay,
		transitionDelay: defaultTransitionDelay,
		retryDelay:      defaultRetryDelay,
		openWindow:      defaultOpenWindow,
	}
}

// Handle intercepts packets that belong to kaxiom's in-game control interface
// (chat commands starting with "." and responses to kaxiom's forms). It reports
// whether the packet was consumed; consumed packets are never forwarded upstream
// and never reach the module pipeline.
func (h *Handler) Handle(env modules.Env, pk packet.Packet) bool {
	switch p := pk.(type) {
	case *packet.Text:
		return h.tryCommand(env, p)
	case *packet.CommandRequest:
		return h.tryCommandRequest(env, p)
	case *packet.ModalFormResponse:
		return h.tryFormResponse(env, p)
	}
	return false
}

// debugf writes a debug line into the kaxiom log while /debug is on.
func (h *Handler) debugf(env modules.Env, format string, args ...any) {
	env.Logf("debug", format, args...)
}

// replyChat sends a coloured chat line to the Minecraft client.
func replyChat(env modules.Env, format string, args ...any) {
	msg := "§b§l[kaxiom]§r " + fmt.Sprintf(format, args...)
	_ = env.SendToClient(&packet.Text{TextType: packet.TextTypeRaw, Message: msg})
}

// ---------------------------------------------------------------------------
// Per-player form state
// ---------------------------------------------------------------------------

func (h *Handler) setFormCtx(name string, ctx *formCtx) {
	h.mu.Lock()
	if ctx == nil {
		delete(h.formCur, name)
	} else {
		cp := *ctx
		h.formCur[name] = &cp
	}
	h.mu.Unlock()
}

func (h *Handler) currentForm(name string) *formCtx {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c := h.formCur[name]; c != nil {
		cp := *c
		return &cp
	}
	return nil
}

// resetFormWindow starts a fresh busy-retry window for a player.
func (h *Handler) resetFormWindow(name string) {
	h.mu.Lock()
	h.formBusy[name] = 0
	h.formDeadline[name] = time.Now().Add(h.openWindow)
	h.mu.Unlock()
}

// clearFormWindow forgets the player's active form and retry state.
func (h *Handler) clearFormWindow(name string) {
	h.mu.Lock()
	delete(h.formBusy, name)
	delete(h.formDeadline, name)
	delete(h.formCur, name)
	h.mu.Unlock()
}

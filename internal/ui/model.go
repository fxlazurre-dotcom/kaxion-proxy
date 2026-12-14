// Package ui implements the kaxiom terminal interface (Claude Code style TUI)
// built with Bubble Tea and Lip Gloss.
//
// The package is split by concern: model.go (state and construction), update.go
// (key handling and prompt actions), events.go (background events and auth/relay
// actions), commands.go ("/"-commands and small helpers), debug.go (/debug log
// file), layout.go (screen layout, header, prompt, hints) and views_*.go (one
// file per tab).
package ui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"kaxiom/internal/auth"
	"kaxiom/internal/config"
	"kaxiom/internal/control"
	"kaxiom/internal/modules"
	"kaxiom/internal/modules/impl/misc"
	"kaxiom/internal/overlay"
	"kaxiom/internal/relay"
)

// Version is the kaxiom release shown in the header.
const Version = "0.1.0"

const (
	tabChat = iota
	tabAccount
	tabProxy
	tabModules
	tabDevice
	tabLogs
	tabCount
)

var tabNames = [tabCount]string{"Chat", "Account", "Proxy", "Modules", "Device", "Logs"}

type line struct {
	role string // user, kx, error, warn, dim
	text string
}

type logLine struct {
	at    time.Time
	level string
	text  string
}

// event is produced by background workers (auth, relay, modules) and consumed
// by the Bubble Tea update loop.
type event struct {
	kind    string
	level   string
	text    string
	code    auth.DeviceCode
	err     error
	profile auth.Profile
	state   relay.State
}

type eventMsg struct{ ev event }

// Model is the Bubble Tea model of the whole application.
type Model struct {
	width, height int
	ready         bool
	tab           int

	cfg  *config.Config
	auth *auth.Manager
	mods *modules.Manager
	prx  *relay.Manager
	ovl  *overlay.Service

	input    textinput.Model
	editMode string // "", "listen", "remote", "device:<setting key>"

	logVP    viewport.Model
	logDirty bool // log viewport needs rebuilding from m.logs
	chat     []line
	logs     []logLine

	// /debug mode. debugOn is read from relay/auth goroutines, so it must be atomic.
	debugOn   atomic.Bool
	debugFile *os.File
	debugPath string

	loggingIn    bool
	loginCancel  context.CancelFunc
	deviceCode   auth.DeviceCode
	signedIn     bool
	profile      auth.Profile
	profileBusy  bool
	proxyState   relay.State
	proxyBusy    bool
	modIdx       int
	devIdx       int
	pendingStart bool // start the relay right after sign-in completes

	spinner   spinner.Model
	spinLabel string

	events chan event
	ctx    context.Context
	cancel context.CancelFunc
}

// New creates the UI model and wires the relay manager and the in-game control
// handler into the event loop.
func New(cfg *config.Config, am *auth.Manager, mm *modules.Manager) *Model {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Model{
		cfg:    cfg,
		auth:   am,
		mods:   mm,
		events: make(chan event, 2048),
		ctx:    ctx,
		cancel: cancel,
		chat:   []line{},
		logs:   []logLine{},
	}
	// The control handler serves the in-game "." commands and config forms; its
	// Handle method is plugged into the relay as the serverbound hook.
	ctrl := control.NewHandler(mm)
	ctrl.OverlayEnabled = func() bool { return m.ovl != nil && m.ovl.Enabled() }
	ctrl.SetOverlay = func(on bool) bool { return m.setOverlay(on, false) }
	m.prx = relay.NewManager(relay.Config{
		Modules:     mm,
		TokenSource: am.TokenSource,
		Sink: func(level, text string) {
			m.emit(event{kind: "log", level: level, text: text})
		},
		OnState: func(s relay.State) {
			m.emit(event{kind: "proxy_state", state: s})
		},
		Debug:            func() bool { return m.debugOn.Load() },
		PackDir:          config.Path("packs"),
		Control:          ctrl.Handle,
		AdjustClientData: misc.AdjustClientData(mm),
	})
	m.prx.SetRakNetMTU(cfg.RakNetMTU)
	m.prx.SetDialAttempts(cfg.DialAttempts)
	// External Windows overlay (ESP and HUD elements), shown only while the
	// Minecraft window is focused. It is created disabled; "/test-clickgui on"
	// or the saved config enables it.
	m.ovl = overlay.NewService(mm, m.prx.World(), func(level, format string, args ...any) {
		m.emit(event{kind: "log", level: level, text: fmt.Sprintf(format, args...)})
	})
	if cfg.Overlay {
		m.ovl.SetEnabled(true)
	}
	// Every module change (from the TUI, from "/"-commands or from in-game "."
	// commands and the config form) is persisted through this single callback.
	mm.SetOnChange(func() {
		m.cfg.Modules = mm.Snapshot()
		m.cfg.ModuleValues = mm.ValuesSnapshot()
		_ = m.cfg.Save()
	})
	// Auth diagnostics are only emitted while /debug is on.
	am.SetLogger(func(level, format string, args ...any) {
		if m.debugOn.Load() {
			m.emit(event{kind: "log", level: level, text: fmt.Sprintf(format, args...)})
		}
	})

	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "Ask kaxiom or type /help"
	ti.CharLimit = 1024
	ti.TextStyle = styleText
	ti.PlaceholderStyle = styleFaint
	ti.PromptStyle = styleAccentB
	ti.Cursor.Style = styleAccentB
	ti.Focus()
	m.input = ti

	sp := spinner.New()
	sp.Spinner = spinner.Spinner{
		Frames: []string{"✻", "✢", "✳", "✶", "✻", "✽"},
		FPS:    time.Second / 8,
	}
	sp.Style = styleAccent
	m.spinner = sp

	m.logVP = viewport.New(80, 20)
	m.logVP.MouseWheelEnabled = false

	m.chat = append(m.chat,
		line{"kx", "kaxiom v" + Version + " — helpful client over NetherNet."},
		line{"dim", "Sign in to Xbox, set a remote server, then start the relay. Type /help for commands."},
	)
	if am.SignedIn() {
		m.signedIn = true
		m.profile = am.Profile()
		if m.profile.Gamertag != "" {
			m.chat = append(m.chat, line{"dim", "Restored saved Xbox session for " + m.profile.Gamertag + "."})
		}
	}
	return m
}

// emit sends an event into the UI loop without ever blocking a game goroutine.
func (m *Model) emit(ev event) {
	select {
	case m.events <- ev:
	case <-m.ctx.Done():
	}
}

// Shutdown stops the relay and persists settings. Call it after the program exits.
func (m *Model) Shutdown() {
	if m.ovl != nil {
		m.ovl.Close()
	}
	m.prx.Stop()
	if m.cfg != nil {
		m.cfg.Modules = m.mods.Snapshot()
		m.cfg.ModuleValues = m.mods.ValuesSnapshot()
		_ = m.cfg.Save()
	}
	m.closeDebugFile()
	m.cancel()
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.waitEvent(), m.spinner.Tick}
	if m.signedIn {
		cmds = append(cmds, m.refreshProfile("startup"))
	}
	return tea.Batch(cmds...)
}

func (m *Model) waitEvent() tea.Cmd {
	return func() tea.Msg {
		select {
		case ev := <-m.events:
			return eventMsg{ev: ev}
		case <-m.ctx.Done():
			return nil
		}
	}
}

func (m *Model) chatAdd(role, text string) {
	m.chat = append(m.chat, line{role: role, text: text})
	if len(m.chat) > 500 {
		m.chat = m.chat[len(m.chat)-500:]
	}
}

func (m *Model) addLog(level, text string) {
	now := time.Now()
	m.logs = append(m.logs, logLine{at: now, level: level, text: text})
	if len(m.logs) > 2000 {
		m.logs = m.logs[len(m.logs)-2000:]
	}
	if m.debugFile != nil {
		_, _ = fmt.Fprintf(m.debugFile, "%s [%-5s] %s\n", now.Format("2006-01-02T15:04:05.000"), strings.ToUpper(level), text)
	}
	m.logDirty = true
	// Only rebuild the (expensive) log viewport while it is actually visible;
	// debug mode can produce thousands of lines per second.
	if m.tab == tabLogs {
		m.refreshLogView()
	}
}

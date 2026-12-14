// Package relay implements kaxiom's MITM relay.
//
// A Minecraft Bedrock client connects to the relay's NetherNet (WebRTC)
// signaling endpoint (see nethernet.go). For every accepted client the relay
// dials the upstream server — over NetherNet for http(s):// remotes or over
// classic RakNet for host:port remotes (see raknet.go) — with the signed-in Xbox
// account, forwards the login sequence (StartGame/DoSpawn) and then relays
// packets in both directions through the module pipeline (see session.go).
package relay

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sync"
	"sync/atomic"

	"time"

	"github.com/df-mc/go-nethernet/endpoint"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
	"golang.org/x/oauth2"

	"kaxiom/internal/modules"
	"kaxiom/internal/overlay"
)

// State is a snapshot of the relay for the UI.
type State struct {
	Running bool
	// ListenAddr is the local address of the signaling server the Minecraft
	// client joins (always NetherNet for the downstream side).
	ListenAddr    string
	AdvertiseAddr string
	NetworkID     string
	// Remote is the upstream server and Transport is how kaxiom dials it:
	// "nethernet" (http/https URL) or "raknet" (host:port).
	Remote          string
	Transport       string
	TLS             bool
	Clients         int
	PacketsToServer uint64
	PacketsToClient uint64
}

// Config configures a Manager.
type Config struct {
	// Modules is the shared module manager.
	Modules *modules.Manager
	// TokenSource is called for every upstream dial, so signing in after the
	// manager was created works. Returning nil means an offline dial.
	TokenSource func() oauth2.TokenSource
	// Sink receives log lines.
	Sink func(level, text string)
	// OnState is called whenever the state changes.
	OnState func(State)
	// ServerName is shown in the server list entry of the relay.
	ServerName string
	// Debug reports whether /debug mode is on. When it returns true, the dialer
	// gets a PacketFunc that traces raw packets (with lengths and hex previews)
	// and every relayed packet is logged regardless of the module toggles.
	Debug func() bool
	// PackDir is the directory where resource packs downloaded from upstream
	// servers are cached: packs are saved once and reused on later joins.
	// Empty disables the cache.
	PackDir string
	// Control, when set, is called for every serverbound packet before the
	// module pipeline. Returning true means the packet was consumed by kaxiom
	// itself (in-game "." commands, config form responses) and is not forwarded.
	Control func(env modules.Env, pk packet.Packet) bool
	// AdjustClientData, when set, is called on the copied login ClientData
	// right before every upstream dial (used by the DeviceSpoofer module).
	AdjustClientData func(*login.ClientData)
}

// defaultRakNetMTU mirrors config.DefaultRakNetMTU without importing config.
const defaultRakNetMTU = 1400

// Manager owns the NetherNet signaling handler and the game-protocol listener.
type Manager struct {
	cfg Config

	mu         sync.Mutex
	handler    *endpoint.Handler
	listener   *minecraft.Listener
	cancel     context.CancelFunc
	running    bool
	listenAddr string
	remote     string
	transport  string
	networkID  string
	rakNetMTUv uint16
	// dialAttemptsVal is how many upstream dial attempts are made (default 3).
	dialAttemptsVal int
	// goodAddr caches the last working "ip:port" per upstream host so later
	// joins try it first even when the DNS pool rotates.
	goodAddr map[string]string
	// dnsResolvers are extra DNS servers queried directly next to the system
	// resolver (nil = none). Initialised from publicResolvers in NewManager.
	dnsResolvers []string
	useTLS       bool
	tlsCert      string
	tlsKey       string
	// activeConns maps the downstream (Minecraft client) connection to the
	// upstream connection. The upstream value is nil until the dial succeeds.
	activeConns map[*minecraft.Conn]*minecraft.Conn

	clients  atomic.Int64
	toServer atomic.Uint64
	toClient atomic.Uint64

	// world is the snapshot rendered by the external overlay (published from
	// the active session; throttled to pubInterval).
	world   *overlay.Store
	pubMu   sync.Mutex
	lastPub time.Time
}

// overlayPublishInterval throttles overlay world updates: the overlay renders
// at ~60 fps, so publishing more often than this only wastes CPU.
const overlayPublishInterval = 12 * time.Millisecond

// World returns the overlay world store updated by active relay sessions.
func (m *Manager) World() *overlay.Store { return m.world }

// NewManager creates a relay manager. Call Start to begin listening.
func NewManager(cfg Config) *Manager {
	if cfg.Modules == nil {
		cfg.Modules = modules.NewManager()
	}
	if cfg.Sink == nil {
		cfg.Sink = func(string, string) {}
	}
	if cfg.OnState == nil {
		cfg.OnState = func(State) {}
	}
	if cfg.ServerName == "" {
		cfg.ServerName = "kaxiom relay"
	}
	return &Manager{
		cfg:             cfg,
		world:           overlay.NewStore(),
		activeConns:     map[*minecraft.Conn]*minecraft.Conn{},
		rakNetMTUv:      defaultRakNetMTU,
		dialAttemptsVal: defaultDialAttempts,
		goodAddr:        map[string]string{},
		dnsResolvers:    append([]string(nil), publicResolvers...),
	}
}

// SetRakNetMTU sets the MTU cap used for future RakNet upstream dials. 0 means
// no cap. Sessions that are already dialing keep the value they started with.
func (m *Manager) SetRakNetMTU(mtu int) {
	if mtu < 0 {
		mtu = 0
	}
	if mtu > 65535 {
		mtu = 65535
	}
	m.mu.Lock()
	m.rakNetMTUv = uint16(mtu)
	m.mu.Unlock()
}

// RakNetMTU returns the current MTU cap for RakNet upstream dials.
func (m *Manager) RakNetMTU() uint16 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rakNetMTUv
}

// SetDialAttempts sets how many times the upstream dial is attempted (fresh
// DNS lookup each time) before giving up. Values are clamped to 1..10.
func (m *Manager) SetDialAttempts(n int) {
	if n < 1 {
		n = 1
	}
	if n > 10 {
		n = 10
	}
	m.mu.Lock()
	m.dialAttemptsVal = n
	m.mu.Unlock()
}

// DialAttempts returns the number of upstream dial attempts.
func (m *Manager) DialAttempts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dialAttemptsVal
}

// debug reports whether /debug mode is enabled.
func (m *Manager) debug() bool {
	return m.cfg.Debug != nil && m.cfg.Debug()
}

// State returns the current snapshot.
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stateLocked()
}

func (m *Manager) stateLocked() State {
	return State{
		Running:         m.running,
		ListenAddr:      m.listenAddr,
		AdvertiseAddr:   advertiseAddr(m.listenAddr),
		NetworkID:       m.networkID,
		Remote:          m.remote,
		Transport:       m.transport,
		TLS:             m.useTLS,
		Clients:         int(m.clients.Load()),
		PacketsToServer: m.toServer.Load(),
		PacketsToClient: m.toClient.Load(),
	}
}

func (m *Manager) notify() {
	m.cfg.OnState(m.State())
}

func (m *Manager) logf(level, format string, args ...any) {
	m.cfg.Sink(level, fmt.Sprintf(format, args...))
}

// Start validates the target, opens the downstream NetherNet signaling server
// and game listener (nethernet.go) and starts accepting Minecraft clients.
func (m *Manager) Start(listenAddr, remote, tlsCert, tlsKey string) error {
	remote = NormalizeRemote(remote)
	if remote == "" {
		return errors.New("no remote server set")
	}
	u, err := url.Parse(remote)
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid remote server address %q", remote)
	}
	transport := TransportOf(remote)
	switch transport {
	case "raknet":
		if u.Port() == "" {
			u.Host = net.JoinHostPort(u.Hostname(), "19132")
			remote = "raknet://" + u.Host
		}
	default:
		if u.Scheme != "http" && u.Scheme != "https" {
			return fmt.Errorf("unsupported remote scheme %q: use raknet://host:port or http(s)://host:port", u.Scheme)
		}
	}
	if listenAddr == "" {
		listenAddr = ":19132"
	}

	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return errors.New("relay is already running")
	}
	m.mu.Unlock()

	handler, listener, useTLS, err := m.openNetherNetListener(listenAddr, tlsCert, tlsKey)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.handler = handler
	m.listener = listener
	m.cancel = cancel
	m.running = true
	m.listenAddr = listenAddr
	m.remote = remote
	m.transport = transport
	m.networkID = handler.NetworkID()
	m.useTLS = useTLS
	m.tlsCert = tlsCert
	m.tlsKey = tlsKey
	m.clients.Store(0)
	m.toServer.Store(0)
	m.toClient.Store(0)
	m.activeConns = map[*minecraft.Conn]*minecraft.Conn{}
	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	addr := advertiseAddr(listenAddr)
	m.mu.Unlock()

	m.logf("info", "relay listening on %s://%s (NetherNet ID %s) → %s [%s upstream]", scheme, addr, handler.NetworkID(), remote, transport)
	m.notify()
	go m.acceptLoop(ctx, listener)
	return nil
}

// Stop closes the listener, the signaling server and every active session.
func (m *Manager) Stop() {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return
	}
	cancel, listener, handler := m.cancel, m.listener, m.handler
	conns := make([]*minecraft.Conn, 0, len(m.activeConns))
	for c := range m.activeConns {
		conns = append(conns, c)
	}
	m.running = false
	m.clients.Store(0)
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	for _, c := range conns {
		_ = listener.Disconnect(c, "kaxiom relay stopped")
		_ = c.Close()
	}
	if listener != nil {
		_ = listener.Close()
	}
	if handler != nil {
		_ = handler.Close()
	}

	m.mu.Lock()
	m.handler, m.listener, m.cancel = nil, nil, nil
	m.activeConns = map[*minecraft.Conn]*minecraft.Conn{}
	m.mu.Unlock()

	m.logf("info", "relay stopped")
	m.notify()
}

func (m *Manager) acceptLoop(ctx context.Context, l *minecraft.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() == nil {
				m.logf("error", "accept: %v", err)
			}
			return
		}
		conn, ok := c.(*minecraft.Conn)
		if !ok {
			_ = c.Close()
			continue
		}
		go m.handle(ctx, l, conn)
	}
}

func (m *Manager) track(conn *minecraft.Conn, add bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if add {
		if _, exists := m.activeConns[conn]; !exists {
			m.activeConns[conn] = nil
		}
	} else {
		delete(m.activeConns, conn)
	}
	m.clients.Store(int64(len(m.activeConns)))
}

// setUpstream associates the upstream connection with a downstream client so
// BroadcastChat can reach it.
func (m *Manager) setUpstream(down, up *minecraft.Conn) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.activeConns[down]; exists {
		m.activeConns[down] = up
	}
}

// upstreamFor returns the upstream connection of a downstream client, if any.
func (m *Manager) upstreamFor(down *minecraft.Conn) *minecraft.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeConns[down]
}

// BroadcastChat sends a chat message to every connected upstream server.
// It returns the number of sessions the message was sent to.
func (m *Manager) BroadcastChat(text string) int {
	m.mu.Lock()
	ups := make([]*minecraft.Conn, 0, len(m.activeConns))
	for _, up := range m.activeConns {
		if up != nil {
			ups = append(ups, up)
		}
	}
	m.mu.Unlock()
	sent := 0
	for _, up := range ups {
		pk := &packet.Text{TextType: packet.TextTypeChat, Message: text}
		if err := up.WritePacket(pk); err == nil {
			sent++
		}
	}
	return sent
}

// localRemote returns the configured upstream address.
func (m *Manager) localRemote() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.remote
}

// control lets the in-game control handler consume a packet; nil control means
// nothing is consumed.
func (m *Manager) control(env modules.Env, pk packet.Packet) bool {
	return m.cfg.Control != nil && m.cfg.Control(env, pk)
}

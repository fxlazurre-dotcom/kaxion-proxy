package relay

import (
	"context"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/url"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"kaxiom/internal/modules"
	"kaxiom/internal/overlay"
)

// clientEnv implements modules.Env for one relayed session.
type clientEnv struct {
	m         *Manager
	up        *minecraft.Conn
	down      *minecraft.Conn
	name      string
	runtimeID uint64
	local     *modules.PlayerState
	entities  *modules.EntityTracker
}

func (e *clientEnv) SendToServer(pk packet.Packet) error {
	if err := e.up.WritePacket(pk); err != nil {
		return err
	}
	e.local.ObserveServerbound(pk)
	return nil
}

func (e *clientEnv) SendToClient(pk packet.Packet) error {
	if err := e.down.WritePacket(pk); err != nil {
		return err
	}
	e.local.ObserveClientbound(pk, e.runtimeID)
	return nil
}

func (e *clientEnv) Logf(level, format string, args ...any) {
	e.m.logf(level, "["+e.name+"] "+format, args...)
}
func (e *clientEnv) PlayerName() string               { return e.name }
func (e *clientEnv) LocalRuntimeID() uint64           { return e.runtimeID }
func (e *clientEnv) Local() *modules.PlayerState      { return e.local }
func (e *clientEnv) Entities() *modules.EntityTracker { return e.entities }
func (e *clientEnv) SetModuleEnabled(name string, on bool) {
	e.cfg().Modules.SetEnabled(name, on)
}

// cfg returns the relay configuration (helper for env methods).
func (e *clientEnv) cfg() Config { return e.m.cfg }

// dialUpstream dials the upstream server over the transport selected by the
// remote address: NetherNet for http(s):// URLs, RakNet for raknet://
// addresses (host:port and aliases are normalized to raknet://).
func (m *Manager) dialUpstream(ctx context.Context, dialer *minecraft.Dialer, remote string, transport string, mtu uint16) (*minecraft.Conn, error) {
	if transport == "raknet" {
		// Classic RakNet upstream (Lifeboat, CubeCraft, …). The downstream side
		// of the relay stays NetherNet; only this leg speaks RakNet.
		var hostPort string
		if u, err := url.Parse(remote); err == nil {
			hostPort = u.Host
		}
		return m.dialRakNetUpstream(ctx, *dialer, hostPort, mtu)
	}
	return dialNetherNetUpstream(ctx, dialer, remote)
}

// handle runs one relayed session: it dials the upstream server, performs the
// login hand-over and then relays packets in both directions.
func (m *Manager) handle(ctx context.Context, l *minecraft.Listener, conn *minecraft.Conn) {
	id := conn.IdentityData()
	name := id.DisplayName
	if name == "" {
		name = "player"
	}
	m.track(conn, true)
	defer m.track(conn, false)
	m.notify()

	m.logf("info", "client %s connected from %s", name, conn.RemoteAddr())
	defer func() {
		_ = conn.Close()
		m.notify()
		m.logf("info", "session for %s ended", name)
	}()

	remote := m.localRemote()
	debug := m.debug()
	dialer := m.newDialer(conn, debug)

	// The upstream may not be reachable instantly; bound the whole dial (all
	// attempts together).
	dialCtx, dialCancel := context.WithTimeout(ctx, OverallDialBudget)
	transport := TransportOf(remote)
	mtu := m.RakNetMTU()
	m.logf("info", "[%s] upstream dial: target=%s transport=%s attempts=%d mtu_cap=%d debug=%v", name, remote, transport, m.DialAttempts(), mtu, debug)
	serverConn, err := m.dialUpstream(dialCtx, &dialer, remote, transport, mtu)
	dialCancel()
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		m.logf("error", "upstream dial to %s (%s) failed: %v", remote, transport, err)
		_ = l.Disconnect(conn, "kaxiom: could not connect to upstream server: "+err.Error())
		return
	}
	defer serverConn.Close()
	m.setUpstream(conn, serverConn)
	m.logf("info", "%s reached upstream %s [%s]", name, remote, transport)

	// Login hand-over: StartGame to the client and DoSpawn to the upstream run in
	// parallel. Cancel both if either side fails so nothing hangs forever.
	if err := m.loginHandover(ctx, conn, serverConn); err != nil {
		if ctx.Err() == nil {
			m.logf("error", "%s login sequence failed: %v", name, err)
		}
		return
	}

	env := &clientEnv{
		m:         m,
		up:        serverConn,
		down:      conn,
		name:      name,
		runtimeID: serverConn.GameData().EntityRuntimeID,
		local:     modules.NewPlayerState(),
		entities:  modules.NewEntityTracker(),
	}
	m.notify()
	m.publishWorld(env)
	m.relay(ctx, l, conn, serverConn, env)
	if m.clients.Load() == 0 {
		m.world.Clear()
	}
}

// worldPacket reports whether a packet can change the overlay world snapshot
// (local movement / rotation or tracked entities). Publishing only for these
// packets keeps every sample timestamp exact without wasting CPU on chunk and
// inventory traffic.
func worldPacket(pk packet.Packet) bool {
	switch pk.(type) {
	case *packet.PlayerAuthInput, *packet.MovePlayer, *packet.AddPlayer,
		*packet.AddActor, *packet.MoveActorAbsolute, *packet.MoveActorDelta, *packet.RemoveActor:
		return true
	}
	return false
}

// publishWorld copies the current local player state and tracked entities into
// the overlay world store.
func (m *Manager) publishWorld(env *clientEnv) {
	if m.world == nil {
		return
	}
	w := overlay.World{Players: env.entities.Entities()}
	if pos, ok := env.local.Position(); ok {
		pitch, yaw, _ := env.local.Rotation()
		w.HasLocal = true
		w.Pos = pos
		w.Yaw = yaw
		w.Pitch = pitch
		w.OnGround = env.local.OnGround()
		w.Sneaking = env.local.Sneaking()
		w.Swimming = env.local.Swimming()
		w.LocalSeq = env.local.Seq()
	}
	m.world.Set(w)
}

// newDialer builds the gophertunnel dialer for an upstream connection: Xbox
// token source, the client's own client data, transparent resource pack
// acceptance (with the on-disk pack cache) and the debug packet tracer.
func (m *Manager) newDialer(conn *minecraft.Conn, debug bool) minecraft.Dialer {
	clientData := conn.ClientData()
	if m.cfg.AdjustClientData != nil {
		m.cfg.AdjustClientData(&clientData)
	}
	dialer := minecraft.Dialer{
		TokenSource: m.cfg.TokenSource(),
		ClientData:  clientData,
		ErrorLog:    slog.New(slog.DiscardHandler),
		// Accept resource packs transparently so joining never stalls.
		DownloadResourcePack: func(id uuid.UUID, version string, current, total int) bool { return true },
	}
	// Server pack downloader: packs are downloaded once, saved to disk and
	// loaded from the cache on later joins.
	if m.cfg.PackDir != "" {
		dialer.ResourcePackCache = &packCache{
			inner: minecraft.DirResourcePackCache{Dir: m.cfg.PackDir},
			sink:  m.logf,
		}
	}
	if debug {
		// PacketFunc fires for every raw packet read from / written to the
		// upstream connection, including the login handshake packets that
		// never reach ReadPacket. This shows exactly where a join stalls.
		dialer.PacketFunc = func(h packet.Header, payload []byte, src, dst net.Addr) {
			m.logf("debug", "raw id=%d len=%d %s → %s %s", h.PacketID, len(payload), src, dst, hexPreview(payload, 48))
		}
	}
	return dialer
}

// loginHandover performs StartGame → client and DoSpawn → upstream in parallel;
// both sides share a context that is cancelled as soon as either one fails.
func (m *Manager) loginHandover(ctx context.Context, conn, serverConn *minecraft.Conn) error {
	setupCtx, setupCancel := context.WithCancel(ctx)
	defer setupCancel()
	var (
		wg       sync.WaitGroup
		once     sync.Once
		firstErr error
	)
	fail := func(err error) {
		if err != nil {
			once.Do(func() { firstErr = err; setupCancel() })
		}
	}
	name := conn.IdentityData().DisplayName
	if name == "" {
		name = "player"
	}
	setupStart := time.Now()
	m.logf("info", "[%s] login hand-over: StartGame → client, DoSpawn → upstream (world %q, entity runtime id %d)", name, serverConn.GameData().WorldName, serverConn.GameData().EntityRuntimeID)
	wg.Add(2)
	go func() {
		defer wg.Done()
		serr := conn.StartGameContext(setupCtx, serverConn.GameData())
		if serr != nil {
			m.logf("debug", "[%s] StartGame → client failed after %v: %v", name, time.Since(setupStart).Round(time.Millisecond), serr)
		} else {
			m.logf("debug", "[%s] StartGame → client done after %v", name, time.Since(setupStart).Round(time.Millisecond))
		}
		fail(serr)
	}()
	go func() {
		defer wg.Done()
		serr := serverConn.DoSpawnContext(setupCtx)
		if serr != nil {
			m.logf("debug", "[%s] DoSpawn → upstream failed after %v: %v", name, time.Since(setupStart).Round(time.Millisecond), serr)
		} else {
			m.logf("debug", "[%s] DoSpawn → upstream done after %v", name, time.Since(setupStart).Round(time.Millisecond))
		}
		fail(serr)
	}()
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	m.logf("info", "[%s] login hand-over finished in %v, relaying packets", name, time.Since(setupStart).Round(time.Millisecond))
	return nil
}

// relay forwards packets in both directions until either side closes.
func (m *Manager) relay(ctx context.Context, l *minecraft.Listener, conn, serverConn *minecraft.Conn, env *clientEnv) {
	name := env.name
	relayCtx, relayCancel := context.WithCancel(ctx)
	defer relayCancel()

	var relayWG sync.WaitGroup
	relayWG.Add(2)

	// Serverbound: Minecraft client -> upstream server.
	go func() {
		defer relayWG.Done()
		defer relayCancel()
		defer serverConn.Close()
		defer conn.Close()
		for {
			pk, err := conn.ReadPacket()
			if err != nil {
				var disc minecraft.DisconnectError
				if errors.As(err, &disc) {
					m.logf("info", "%s disconnected: %s", name, disc.Error())
				} else if relayCtx.Err() == nil {
					m.logf("warn", "%s client read: %v", name, err)
				}
				return
			}
			m.toServer.Add(1)
			if m.debug() {
				m.logf("debug", "[%s] C→S #%d %s", name, pk.ID(), modules.Describe(pk))
			}
			// In-game control: "." chat commands and config form responses are
			// handled by kaxiom itself and never forwarded upstream.
			if m.control(env, pk) {
				continue
			}
			// The local player state tracks what the Minecraft client itself
			// reports (raw packet, before modules). Module rewrites such as
			// AimAssist's silent rotation or Disabler's position tweaks must
			// never become the camera/position used by the overlay.
			env.local.ObserveServerbound(pk)
			outs := m.cfg.Modules.Process(env, modules.Serverbound, pk)
			if m.debug() {
				logRewrites(m, name, "C→S", pk, outs)
			}
			for _, out := range outs {
				if err := serverConn.WritePacket(out); err != nil {
					var disc minecraft.DisconnectError
					if errors.As(err, &disc) {
						m.logf("warn", "upstream disconnected: %s", disc.Error())
						_ = l.Disconnect(conn, disc.Error())
					} else if relayCtx.Err() == nil {
						m.logf("warn", "%s upstream write: %v", name, err)
					}
					return
				}
			}
			if worldPacket(pk) {
				m.publishWorld(env)
			}
		}
	}()

	// Clientbound: upstream server -> Minecraft client.
	go func() {
		defer relayWG.Done()
		defer relayCancel()
		defer serverConn.Close()
		defer conn.Close()
		for {
			pk, err := serverConn.ReadPacket()
			if err != nil {
				var disc minecraft.DisconnectError
				if errors.As(err, &disc) {
					m.logf("warn", "upstream disconnected: %s", disc.Error())
					_ = l.Disconnect(conn, disc.Error())
				} else if relayCtx.Err() == nil {
					m.logf("warn", "%s upstream read: %v", name, err)
				}
				return
			}
			m.toClient.Add(1)
			if m.debug() {
				m.logf("debug", "[%s] S→C #%d %s", name, pk.ID(), modules.Describe(pk))
			}
			// Track the other players around us (for AimAssist) from the raw
			// clientbound stream before any module rewrites or drops packets.
			env.entities.ObserveClientbound(pk, env.runtimeID)
			outs := m.cfg.Modules.Process(env, modules.Clientbound, pk)
			if m.debug() {
				logRewrites(m, name, "S→C", pk, outs)
			}
			for _, out := range outs {
				if err := conn.WritePacket(out); err != nil {
					if relayCtx.Err() == nil {
						m.logf("warn", "%s client write: %v", name, err)
					}
					return
				}
				// What the client actually received drives the local motion /
				// rotation state used by later modules.
				env.local.ObserveClientbound(out, env.runtimeID)
			}
			if worldPacket(pk) {
				m.publishWorld(env)
			}
		}
	}()

	relayWG.Wait()
}

// logRewrites logs what the module pipeline did to a packet while debug mode
// is on: dropped packets and packets that differ from the original. Pass-through
// packets are not logged again.
func logRewrites(m *Manager, name, dir string, in packet.Packet, outs []packet.Packet) {
	if len(outs) == 0 {
		m.logf("debug", "[%s] %s #%d %s → dropped by modules", name, dir, in.ID(), modules.Describe(in))
		return
	}
	for _, out := range outs {
		if out != in {
			m.logf("debug", "[%s] %s (rewritten) #%d %s → #%d %s", name, dir, in.ID(), modules.Describe(in), out.ID(), modules.Describe(out))
		}
	}
}

// hexPreview returns the first n bytes of b as hex, with an ellipsis when cut.
func hexPreview(b []byte, n int) string {
	if len(b) > n {
		return hex.EncodeToString(b[:n]) + "…"
	}
	return hex.EncodeToString(b)
}

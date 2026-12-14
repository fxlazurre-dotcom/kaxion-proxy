package relay

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sandertv/go-raknet"
	"github.com/sandertv/gophertunnel/minecraft"
)

// rakNetNetwork is a minecraft.Network implementation for the upstream RakNet
// leg. Compared to gophertunnel's built-in "raknet" network it:
//
//   - caps the negotiated RakNet MTU (MaxMTU), which matters on VPN/tunnel links
//     whose MTU is below 1500: without the cap the first MTU discovery probes
//     are fragmented and some networks drop fragmented UDP;
//   - routes go-raknet's internal error/debug log into the kaxiom log while
//     /debug is on;
//   - reports when the first bytes from the server arrive, so a server that
//     never answers the Minecraft login handshake can be detected early.
type rakNetNetwork struct {
	dialer      raknet.Dialer
	onFirstRead func()
}

func newRakNetNetwork(mtu uint16, debug func() bool, logf func(level, format string, args ...any), onFirstRead func()) rakNetNetwork {
	writer := debugLogWriter{enabled: debug, logf: logf}
	return rakNetNetwork{
		dialer: raknet.Dialer{
			MaxMTU: mtu,
			ErrorLog: slog.New(slog.NewTextHandler(writer, &slog.HandlerOptions{
				Level: slog.LevelDebug,
			})),
		},
		onFirstRead: onFirstRead,
	}
}

// DialContext dials the RakNet server at address. The returned connection is
// wrapped so that onFirstRead fires once the server sends its first bytes.
// raknet.Conn does not implement packet.TransportCapabilities, so wrapping it
// in a plain net.Conn does not hide any transport-specific behaviour.
func (n rakNetNetwork) DialContext(ctx context.Context, address string) (net.Conn, error) {
	c, err := n.dialer.DialContext(ctx, address)
	if err != nil {
		return nil, err
	}
	if n.onFirstRead == nil {
		return c, nil
	}
	return &firstReadConn{Conn: c, onFirstRead: n.onFirstRead}, nil
}

// PingContext pings the RakNet server at address.
func (n rakNetNetwork) PingContext(ctx context.Context, address string) ([]byte, error) {
	return n.dialer.PingContext(ctx, address)
}

// Listen is not supported: the upstream RakNet leg only dials.
func (n rakNetNetwork) Listen(string) (minecraft.NetworkListener, error) {
	return nil, errors.New("raknet upstream network cannot listen")
}

// firstReadConn calls onFirstRead once, when the first bytes are read from the
// server (i.e. the server started answering the Minecraft login handshake).
type firstReadConn struct {
	net.Conn
	once        sync.Once
	onFirstRead func()
}

func (c *firstReadConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.once.Do(c.onFirstRead)
	}
	return n, err
}

// debugLogWriter forwards go-raknet's slog output to the kaxiom log, but only
// while debug mode is enabled.
type debugLogWriter struct {
	enabled func() bool
	logf    func(level, format string, args ...any)
}

func (w debugLogWriter) Write(p []byte) (int, error) {
	if w.enabled != nil && w.enabled() {
		if msg := strings.TrimSpace(string(p)); msg != "" {
			w.logf("debug", "raknet: %s", msg)
		}
	}
	return len(p), nil
}

const (
	// OverallDialBudget bounds the whole upstream dial (all attempts together).
	OverallDialBudget = 90 * time.Second
	// firstByteBudget is how long a candidate address may stay silent (no
	// Minecraft bytes at all from the server) before it is abandoned. It covers
	// the Xbox/PlayFab auth that gophertunnel performs before dialing plus the
	// RakNet handshake and the NetworkSettings/Login exchange.
	firstByteBudget = 15 * time.Second
	// candidateBudget bounds one full login against a server that did answer
	// (it covers encryption and the resource-pack download, which can take
	// ~20 seconds on first join).
	candidateBudget = 45 * time.Second
	// retryPause is the pause between dial attempts.
	retryPause = 500 * time.Millisecond
	// dnsLookupTimeout bounds the parallel DNS lookups of one attempt.
	dnsLookupTimeout = 3 * time.Second
)

// defaultDialAttempts is used when Config does not specify otherwise.
const defaultDialAttempts = 3

// publicResolvers are queried directly over UDP (bypassing the OS resolver
// cache) next to the system resolver. Large Bedrock networks such as Lifeboat
// publish several rotating A records and each DNS server hands out a different
// one; the OS cache keeps returning the same (possibly stuck) node, while
// querying other resolvers yields other nodes.
var publicResolvers = []string{
	"1.1.1.1:53",
	"8.8.8.8:53",
	"9.9.9.9:53",
	"77.88.8.8:53",
}

// resolveCandidates resolves host to a list of "ip:port" addresses, merging the
// system resolver (first) with every public resolver in m.dnsResolvers. Each
// resolver gets its own short timeout; unreachable resolvers are ignored.
func (m *Manager) resolveCandidates(ctx context.Context, host, port string) (addrs []string, sysErr error) {
	resolvers := m.dnsResolversSnapshot()
	type lookup func(ctx context.Context) ([]net.IPAddr, error)

	lookups := make([]lookup, 0, 1+len(resolvers))
	lookups = append(lookups, func(ctx context.Context) ([]net.IPAddr, error) {
		return net.DefaultResolver.LookupIPAddr(ctx, host)
	})
	for _, server := range resolvers {
		server := server
		lookups = append(lookups, func(ctx context.Context) ([]net.IPAddr, error) {
			r := &net.Resolver{
				PreferGo: true,
				Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
					d := net.Dialer{Timeout: 2 * time.Second}
					return d.DialContext(ctx, "udp", server)
				},
			}
			return r.LookupIPAddr(ctx, host)
		})
	}

	lctx, cancel := context.WithTimeout(ctx, dnsLookupTimeout)
	defer cancel()
	chans := make([]chan lookupResult, len(lookups))
	for i, fn := range lookups {
		ch := make(chan lookupResult, 1)
		chans[i] = ch
		go func(fn lookup, ch chan lookupResult) {
			ips, err := fn(lctx)
			out := make([]string, 0, len(ips))
			for _, ip := range ips {
				out = append(out, net.JoinHostPort(ip.IP.String(), port))
			}
			ch <- lookupResult{addrs: out, err: err}
		}(fn, ch)
	}

	seen := map[string]bool{}
	// Read the system resolver first so its address(es) lead the list.
	for i, ch := range chans {
		r := <-ch
		if i == 0 {
			sysErr = r.err
		}
		for _, a := range r.addrs {
			if !seen[a] {
				seen[a] = true
				addrs = append(addrs, a)
			}
		}
	}
	return addrs, sysErr
}

type lookupResult struct {
	addrs []string
	err   error
}

// orderCandidates puts the last known-good address first, then addresses that
// failed the fewest times during this dial, keeping DNS order among equals.
func (m *Manager) orderCandidates(key string, addrs []string, tried map[string]int) []string {
	m.mu.Lock()
	good := m.goodAddr[key]
	m.mu.Unlock()
	if good != "" {
		found := false
		for _, a := range addrs {
			if a == good {
				found = true
				break
			}
		}
		if !found {
			addrs = append([]string{good}, addrs...)
		}
	}
	sort.SliceStable(addrs, func(i, j int) bool {
		ai, aj := addrs[i], addrs[j]
		if ai == good {
			return true
		}
		if aj == good {
			return false
		}
		return tried[ai] < tried[aj]
	})
	return addrs
}

func (m *Manager) rememberGoodAddr(key, addr string) {
	m.mu.Lock()
	if m.goodAddr == nil {
		m.goodAddr = map[string]string{}
	}
	m.goodAddr[key] = addr
	m.mu.Unlock()
}

// forgetGoodAddr drops the cached address for key if it equals addr.
func (m *Manager) forgetGoodAddr(key, addr string) {
	m.mu.Lock()
	if m.goodAddr[key] == addr {
		delete(m.goodAddr, key)
	}
	m.mu.Unlock()
}

func (m *Manager) dnsResolversSnapshot() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dnsResolvers == nil {
		return nil
	}
	cp := make([]string, len(m.dnsResolvers))
	copy(cp, m.dnsResolvers)
	return cp
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// dialCandidate performs one complete upstream dial against one address.
//
// If the server sends nothing at all within firstByteBudget (the login
// handshake hung — typical for a stuck/overloaded node of a rotating DNS
// pool), the attempt is cancelled early and phase1Timeout is true, so the
// caller can move on to another address quickly instead of waiting for the
// overall timeout. Once the server has answered, the dial may take up to
// candidateBudget (encryption + resource packs).
func (m *Manager) dialCandidate(ctx context.Context, dialer minecraft.Dialer, addr string, mtu uint16) (conn *minecraft.Conn, err error, phase1Timeout bool) {
	attemptCtx, cancel := context.WithTimeout(ctx, candidateBudget)
	defer cancel()

	start := time.Now()
	var firstByteAt atomic.Int64
	var silent atomic.Bool
	network := newRakNetNetwork(mtu, m.debug, m.logf, func() {
		firstByteAt.Store(time.Now().UnixNano())
	})

	timer := time.AfterFunc(firstByteBudget, func() {
		if firstByteAt.Load() == 0 {
			silent.Store(true)
			cancel()
		}
	})
	c, derr := dialer.DialContextNetwork(attemptCtx, network, addr)
	timer.Stop()
	if derr == nil {
		first := "—"
		if ns := firstByteAt.Load(); ns != 0 {
			first = time.Duration(ns - start.UnixNano()).Round(time.Millisecond).String()
		}
		m.logf("info", "upstream dial: connected to %s in %v (server first answered after %s)", addr, time.Since(start).Round(time.Millisecond), first)
		return c, nil, false
	}
	return nil, derr, silent.Load()
}

// dialRakNetUpstream dials the upstream RakNet server with up to DialAttempts
// attempts (3 by default). Every attempt resolves the host again — merging the
// system resolver with public DNS servers directly — and tries the resulting
// addresses one by one, so a stuck node from a rotating DNS pool does not fail
// the session. Addresses that failed are deprioritised and the last known-good
// address of the host is tried first.
func (m *Manager) dialRakNetUpstream(ctx context.Context, dialer minecraft.Dialer, hostPort string, mtu uint16) (*minecraft.Conn, error) {
	host, port, err := net.SplitHostPort(hostPort)
	if err != nil {
		host, port = strings.Trim(hostPort, "[]"), "19132"
	}
	key := net.JoinHostPort(host, port)
	attempts := m.DialAttempts()
	if attempts < 1 {
		attempts = 1
	}

	// IP literal: nothing to resolve; plain attempts.
	if ip := net.ParseIP(host); ip != nil {
		var errs []error
		for attempt := 1; attempt <= attempts && ctx.Err() == nil; attempt++ {
			m.logf("info", "upstream dial: attempt %d/%d → %s (ip literal, mtu cap %d)", attempt, attempts, key, mtu)
			c, derr, silent := m.dialCandidate(ctx, dialer, key, mtu)
			if derr == nil {
				return c, nil
			}
			var disc minecraft.DisconnectError
			if errors.As(derr, &disc) {
				// The server answered and explicitly rejected the login (kick
				// reason, version mismatch, …): retrying is pointless.
				m.logf("warn", "upstream dial: %s rejected the login: %s (not retrying)", key, disc.Error())
				return nil, fmt.Errorf("%s: %w", key, derr)
			}
			if silent {
				m.logf("warn", "upstream dial: %s gave no Minecraft response within %v, retrying", key, firstByteBudget)
			} else {
				m.logf("warn", "upstream dial: %s failed: %v", key, derr)
			}
			errs = append(errs, fmt.Errorf("%s: %w", key, derr))
			if attempt < attempts {
				sleepCtx(ctx, retryPause)
			}
		}
		if len(errs) == 0 {
			return nil, ctx.Err()
		}
		return nil, errors.Join(errs...)
	}

	tried := map[string]int{}
	var errs []error
	for attempt := 1; attempt <= attempts; attempt++ {
		if ctx.Err() != nil {
			break
		}
		addrs, sysErr := m.resolveCandidates(ctx, host, port)
		if sysErr != nil && len(addrs) == 0 {
			m.logf("warn", "upstream dial: attempt %d/%d: DNS lookup for %s failed: %v", attempt, attempts, host, sysErr)
			errs = append(errs, fmt.Errorf("resolve %s: %w", host, sysErr))
			if attempt < attempts {
				sleepCtx(ctx, retryPause)
			}
			continue
		}
		if len(addrs) == 0 {
			errs = append(errs, fmt.Errorf("resolve %s: no addresses", host))
			continue
		}
		addrs = m.orderCandidates(key, addrs, tried)
		m.logf("info", "upstream dial: attempt %d/%d — %s → %s (mtu cap %d)", attempt, attempts, key, strings.Join(addrs, ", "), mtu)

		for _, addr := range addrs {
			if ctx.Err() != nil {
				break
			}
			c, derr, silent := m.dialCandidate(ctx, dialer, addr, mtu)
			if derr == nil {
				m.rememberGoodAddr(key, addr)
				m.logf("info", "upstream dial: using %s for %s (attempt %d/%d)", addr, key, attempt, attempts)
				return c, nil
			}
			// The server answered and explicitly rejected the login (kick reason,
			// version mismatch, …): other nodes / attempts would reject it too.
			var disc minecraft.DisconnectError
			if errors.As(derr, &disc) {
				m.logf("warn", "upstream dial: %s rejected the login: %s (not retrying)", addr, disc.Error())
				return nil, fmt.Errorf("%s: %w", addr, derr)
			}
			tried[addr]++
			m.forgetGoodAddr(key, addr)
			if silent {
				m.logf("warn", "upstream dial: %s gave no Minecraft response within %v (login handshake hung), trying next address", addr, firstByteBudget)
			} else if ctx.Err() != nil {
				m.logf("warn", "upstream dial: %s aborted: %v", addr, derr)
			} else {
				m.logf("warn", "upstream dial: %s failed: %v", addr, derr)
			}
			errs = append(errs, fmt.Errorf("%s: %w", addr, derr))
		}
		if attempt < attempts && ctx.Err() == nil {
			m.logf("warn", "upstream dial: attempt %d/%d failed on all %d address(es), retrying in %v", attempt, attempts, len(addrs), retryPause)
			sleepCtx(ctx, retryPause)
		}
	}
	if len(errs) == 0 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("no addresses to dial")
	}
	return nil, errors.Join(errs...)
}

// pingRakNet queries the status of a RakNet server via an unconnected ping.
// remote must be a normalized raknet:// address with a host.
func pingRakNet(ctx context.Context, remote string) (PingResult, error) {
	u, err := url.Parse(remote)
	if err != nil || u.Host == "" {
		return PingResult{}, fmt.Errorf("invalid remote server address %q", remote)
	}
	pong, err := raknet.PingContext(ctx, u.Host)
	if err != nil {
		return PingResult{}, err
	}
	// RakNet pong: MCPE;<name>;<protocol>;<version>;<players>;<max>;...
	f := strings.Split(string(pong), ";")
	if len(f) < 6 || f[0] != "MCPE" {
		return PingResult{}, fmt.Errorf("malformed RakNet pong from %s", u.Host)
	}
	res := PingResult{Transport: "raknet", ServerName: f[1], Version: f[3]}
	res.Protocol, _ = strconv.Atoi(f[2])
	res.PlayerCount, _ = strconv.Atoi(f[4])
	res.MaxPlayers, _ = strconv.Atoi(f[5])
	return res, nil
}

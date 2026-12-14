package relay

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func TestNormalizeRemote(t *testing.T) {
	cases := map[string]string{
		"":                              "",
		"lifeboat":                      "raknet://play.lbsg.net:19132",
		"  LifeBoat  ":                  "raknet://play.lbsg.net:19132",
		"cubecraft":                     "raknet://mco.cubecraft.net:19132",
		"play.lbsg.net:19132":           "raknet://play.lbsg.net:19132",
		"play.lbsg.net":                 "raknet://play.lbsg.net:19132",
		"raknet://play.lbsg.net:19132":  "raknet://play.lbsg.net:19132",
		"raknet://play.lbsg.net":        "raknet://play.lbsg.net",
		"http://play.example.net:19132": "http://play.example.net:19132",
		"https://relay.example.net":     "https://relay.example.net",
	}
	for in, want := range cases {
		if got := NormalizeRemote(in); got != want {
			t.Errorf("NormalizeRemote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTransportOf(t *testing.T) {
	cases := map[string]string{
		"raknet://play.lbsg.net:19132": "raknet",
		"RAKNET://host:19132":          "raknet",
		"http://host:19132":            "nethernet",
		"https://host":                 "nethernet",
	}
	for in, want := range cases {
		if got := TransportOf(in); got != want {
			t.Errorf("TransportOf(%q) = %q, want %q", in, got, want)
		}
	}
	if got := TransportOf(NormalizeRemote("lifeboat")); got != "raknet" {
		t.Errorf("lifeboat alias should use raknet, got %q", got)
	}
	if got := TransportOf(NormalizeRemote("http://host:19132")); got != "nethernet" {
		t.Errorf("http URL should use nethernet, got %q", got)
	}
}

func TestStartRejectsBadConfig(t *testing.T) {
	m := NewManager(Config{})
	if err := m.Start("127.0.0.1:0", "", "", ""); err == nil {
		t.Fatal("expected error for empty remote")
	}
	if err := m.Start("127.0.0.1:0", "http://", "", ""); err == nil {
		t.Fatal("expected error for remote without host")
	}
}

func TestStartRejectsUnsupportedScheme(t *testing.T) {
	m := NewManager(Config{})
	if err := m.Start("127.0.0.1:0", "ftp://host:19132", "", ""); err == nil {
		t.Fatal("expected error for unsupported scheme")
	}
}

// TestStartStopSignaling exercises the real downstream NetherNet path:
// endpoint.Serve (signaling) + minecraft.ListenConfig.ListenNetwork.
func TestStartStopSignaling(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	states := make(chan State, 16)
	m := NewManager(Config{
		Sink: func(level, text string) { t.Logf("[%s] %s", level, text) },
		OnState: func(s State) {
			select {
			case states <- s:
			default:
			}
		},
	})
	if err := m.Start(addr, "play.example.net:19132", "", ""); err != nil {
		t.Skipf("cannot start NetherNet listener (network/auth services unavailable?): %v", err)
	}
	defer m.Stop()

	s := m.State()
	if !s.Running || s.NetworkID == "" || s.Remote != "raknet://play.example.net:19132" || s.Transport != "raknet" || s.ListenAddr != addr {
		t.Fatalf("unexpected state: %+v", s)
	}
	if s.AdvertiseAddr != addr {
		t.Errorf("AdvertiseAddr = %q, want %q", s.AdvertiseAddr, addr)
	}
	select {
	case st := <-states:
		if !st.Running {
			t.Errorf("first state event should be running: %+v", st)
		}
	case <-time.After(time.Second):
		t.Error("OnState was not called on start")
	}
	// Second start while running must fail.
	if err := m.Start(addr, "http://other:19132", "", ""); err == nil {
		t.Error("expected error when starting an already running relay")
	}
	// Chat with no clients reaches nobody.
	if n := m.BroadcastChat("hi"); n != 0 {
		t.Errorf("BroadcastChat with no clients = %d", n)
	}

	m.Stop()
	if s := m.State(); s.Running {
		t.Fatalf("still running after Stop: %+v", s)
	}
	// The port must be free again after Stop.
	ln2, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("port not released after Stop: %v", err)
	}
	_ = ln2.Close()

	// A NetherNet (http/https) remote is reported with the nethernet transport.
	if err := m.Start(addr, "https://relay.example.net:19132", "", ""); err != nil {
		t.Fatalf("restart with nethernet remote: %v", err)
	}
	if s := m.State(); s.Transport != "nethernet" || s.Remote != "https://relay.example.net:19132" {
		t.Errorf("unexpected nethernet state: %+v", s)
	}
	m.Stop()
	// Stopping a stopped relay is a no-op.
	m.Stop()
}

func TestLogRewrites(t *testing.T) {
	var lines []string
	m := NewManager(Config{Sink: func(level, text string) { lines = append(lines, level+": "+text) }})

	in := &packet.SetTime{Time: 18000}
	// Pass-through: nothing logged.
	logRewrites(m, "Steve", "S→C", in, []packet.Packet{in})
	if len(lines) != 0 {
		t.Errorf("pass-through should not log, got %v", lines)
	}
	// Replaced by the module pipeline: original and rewritten packets are logged.
	logRewrites(m, "Steve", "S→C", in, []packet.Packet{&packet.SetTime{Time: 6000}})
	if len(lines) != 1 || !strings.Contains(lines[0], "rewritten") ||
		!strings.Contains(lines[0], "SetTime(time=18000)") || !strings.Contains(lines[0], "SetTime(time=6000)") {
		t.Errorf("rewrite log = %v", lines)
	}
	// Dropped by a module.
	logRewrites(m, "Steve", "C→S", &packet.Text{Message: "hi"}, nil)
	if len(lines) != 2 || !strings.Contains(lines[1], "dropped by modules") {
		t.Errorf("drop log = %v", lines)
	}
}

func TestRakNetMTUConfig(t *testing.T) {
	m := NewManager(Config{})
	if got := m.RakNetMTU(); got != defaultRakNetMTU {
		t.Errorf("default MTU cap = %d, want %d", got, defaultRakNetMTU)
	}
	m.SetRakNetMTU(1200)
	if got := m.RakNetMTU(); got != 1200 {
		t.Errorf("MTU cap = %d, want 1200", got)
	}
	m.SetRakNetMTU(-5) // negative means "no cap"
	if got := m.RakNetMTU(); got != 0 {
		t.Errorf("MTU cap = %d, want 0", got)
	}
	if _, err := newRakNetNetwork(1400, func() bool { return false }, func(string, string, ...any) {}, nil).Listen(":0"); err == nil {
		t.Error("upstream RakNet network must not support Listen")
	}
}

func TestDialAttemptsDefaultsAndClamp(t *testing.T) {
	m := NewManager(Config{})
	if got := m.DialAttempts(); got != 3 {
		t.Errorf("default dial attempts = %d, want 3", got)
	}
	m.SetDialAttempts(5)
	if got := m.DialAttempts(); got != 5 {
		t.Errorf("dial attempts = %d, want 5", got)
	}
	m.SetDialAttempts(0)
	if got := m.DialAttempts(); got != 1 {
		t.Errorf("dial attempts should clamp to 1, got %d", got)
	}
	m.SetDialAttempts(999)
	if got := m.DialAttempts(); got != 10 {
		t.Errorf("dial attempts should clamp to 10, got %d", got)
	}
	if len(m.dnsResolversSnapshot()) == 0 {
		t.Error("public DNS resolvers should be configured by default")
	}
}

func TestOrderCandidates(t *testing.T) {
	m := NewManager(Config{})
	key := "play.lbsg.net:19132"
	addrs := []string{"a:1", "b:1", "c:1", "d:1"}

	// No history: DNS order is kept.
	if got := m.orderCandidates(key, append([]string(nil), addrs...), map[string]int{}); strings.Join(got, ",") != "a:1,b:1,c:1,d:1" {
		t.Errorf("no history order = %v", got)
	}
	// Failed addresses move to the back, untried ones stay in front.
	tried := map[string]int{"a:1": 1, "c:1": 2}
	if got := m.orderCandidates(key, append([]string(nil), addrs...), tried); strings.Join(got, ",") != "b:1,d:1,a:1,c:1" {
		t.Errorf("tried order = %v", got)
	}
	// Last known-good address goes first, even if DNS no longer lists it.
	m.rememberGoodAddr(key, "g:1")
	got := m.orderCandidates(key, append([]string(nil), addrs...), tried)
	if got[0] != "g:1" || len(got) != 5 {
		t.Errorf("good-first order = %v", got)
	}
	// The cached address is only forgotten when it is the one that failed.
	m.forgetGoodAddr(key, "other:1")
	if m.goodAddr[key] != "g:1" {
		t.Error("forgetGoodAddr removed a different address")
	}
	m.forgetGoodAddr(key, "g:1")
	if m.goodAddr[key] != "" {
		t.Error("forgetGoodAddr did not remove the failed address")
	}
}

func TestResolveCandidatesLocalhost(t *testing.T) {
	m := NewManager(Config{})
	m.dnsResolvers = nil // system resolver only, no network dependency on public DNS
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	addrs, err := m.resolveCandidates(ctx, "localhost", "19132")
	if err != nil {
		t.Fatalf("resolveCandidates(localhost): %v", err)
	}
	found := false
	for _, a := range addrs {
		if a == "127.0.0.1:19132" || a == "[::1]:19132" {
			found = true
		}
	}
	if !found {
		t.Errorf("localhost did not resolve to a loopback address with port: %v", addrs)
	}
}

func TestFirstReadConnFiresOnce(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	fired := make(chan struct{}, 4)
	wrapped := &firstReadConn{Conn: c1, onFirstRead: func() { fired <- struct{}{} }}
	go func() {
		_, _ = c2.Write([]byte("hello"))
		_, _ = c2.Write([]byte("world"))
	}()

	buf := make([]byte, 16)
	for i := 0; i < 2; i++ {
		if _, err := wrapped.Read(buf); err != nil {
			t.Fatalf("read %d: %v", i, err)
		}
	}
	select {
	case <-fired:
	default:
		t.Fatal("onFirstRead did not fire after reading data")
	}
	// Further reads must not fire it again. net.Pipe writes block until read,
	// so write from a goroutine.
	go func() { _, _ = c2.Write([]byte("!")) }()
	if _, err := wrapped.Read(buf); err != nil {
		t.Fatalf("third read: %v", err)
	}
	select {
	case <-fired:
		t.Error("onFirstRead fired more than once")
	default:
	}
}

// TestLiveLifeboatDialReachesLogin dials Lifeboat through the real upstream
// path (DNS rotation + RakNet MTU cap) without an Xbox token. Lifeboat rejects
// offline logins, so a successful run is an error that is NOT a timeout: it
// proves DNS, RakNet handshake and the Minecraft login request all went through.
// Enable with KAXIOM_LIVE_PING=1.
func TestLiveLifeboatDialReachesLogin(t *testing.T) {
	if os.Getenv("KAXIOM_LIVE_PING") == "" {
		t.Skip("set KAXIOM_LIVE_PING=1 to dial Lifeboat over the network")
	}
	m := NewManager(Config{
		Sink:  func(level, text string) { t.Logf("[%s] %s", level, text) },
		Debug: func() bool { return true },
	})
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	d := minecraft.Dialer{ErrorLog: slog.New(slog.DiscardHandler)}
	c, err := m.dialRakNetUpstream(ctx, d, "play.lbsg.net:19132", defaultRakNetMTU)
	if err == nil {
		_ = c.Close()
		t.Fatal("offline dial unexpectedly succeeded")
	}
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "deadline exceeded") {
		t.Fatalf("dial got stuck until the deadline: %v", err)
	}
	t.Logf("reached login stage, server answered: %v", err)
}

// TestLivePingLifeboat queries the real Lifeboat server over RakNet. Enable with
// KAXIOM_LIVE_PING=1.
func TestLivePingLifeboat(t *testing.T) {
	if os.Getenv("KAXIOM_LIVE_PING") == "" {
		t.Skip("set KAXIOM_LIVE_PING=1 to ping Lifeboat over the network")
	}
	res, err := Ping(context.Background(), "lifeboat")
	if err != nil {
		t.Fatalf("ping lifeboat: %v", err)
	}
	t.Logf("lifeboat: %q %d/%d v%s proto=%d via %s", res.ServerName, res.PlayerCount, res.MaxPlayers, res.Version, res.Protocol, res.Transport)
	if res.Transport != "raknet" || res.ServerName == "" || res.MaxPlayers == 0 {
		t.Errorf("unexpected lifeboat status: %+v", res)
	}
}

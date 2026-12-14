package relay

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"
)

// This file holds upstream address handling and status pings:
// NormalizeRemote, TransportOf, Ping, and local address helpers for the UI.

// featuredAliases maps short names of popular Bedrock servers to their upstream
// address. These servers speak RakNet, so kaxiom dials them over RakNet while
// the Minecraft client still joins the relay over NetherNet.
var featuredAliases = map[string]string{
	"lifeboat":    "raknet://play.lbsg.net:19132",
	"lbsg":        "raknet://play.lbsg.net:19132",
	"cubecraft":   "raknet://mco.cubecraft.net:19132",
	"hive":        "raknet://geo.hivebedrock.network:19132",
	"nethergames": "raknet://play.nethergames.org:19132",
	"gamepe":      "raknet://gamepe.ru:19132",
}

// NormalizeRemote canonicalises an upstream address:
//
//	"lifeboat"               -> "raknet://play.lbsg.net:19132"
//	"play.lbsg.net:19132"    -> "raknet://play.lbsg.net:19132"
//	"play.lbsg.net"          -> "raknet://play.lbsg.net:19132"
//	"raknet://host:19132"    -> unchanged
//	"http://host:19132"      -> unchanged (NetherNet signaling)
//	"https://host"           -> unchanged (NetherNet signaling)
func NormalizeRemote(remote string) string {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return ""
	}
	if alias, ok := featuredAliases[strings.ToLower(remote)]; ok {
		return alias
	}
	if strings.Contains(remote, "://") {
		return remote
	}
	// A bare host[:port] is treated as a RakNet server. NetherNet servers are
	// always full URLs (http:// or https://), so the scheme makes intent explicit.
	if _, _, err := net.SplitHostPort(remote); err != nil {
		remote = net.JoinHostPort(strings.Trim(remote, "[]"), "19132")
	}
	return "raknet://" + remote
}

// TransportOf reports how a normalized remote address is dialed: "raknet" or
// "nethernet".
func TransportOf(remote string) string {
	if strings.HasPrefix(strings.ToLower(remote), "raknet://") {
		return "raknet"
	}
	return "nethernet"
}

// PingResult is the status of an upstream server, for both transports.
type PingResult struct {
	Transport   string
	ServerName  string
	PlayerCount int
	MaxPlayers  int
	Version     string
	Protocol    int
}

// Ping asks an upstream server (RakNet or NetherNet) for its status.
func Ping(ctx context.Context, remote string) (PingResult, error) {
	remote = NormalizeRemote(remote)
	if remote == "" {
		return PingResult{}, errors.New("no remote server set")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if TransportOf(remote) == "raknet" {
		return pingRakNet(ctx, remote)
	}
	return pingNetherNet(ctx, remote)
}

// advertiseAddr turns a listen address like ":19132" or "0.0.0.0:19132" into an
// address a client on the local network can actually dial.
func advertiseAddr(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return listen
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		if ip := firstLANIP(); ip != "" {
			return net.JoinHostPort(ip, port)
		}
		return net.JoinHostPort("127.0.0.1", port)
	}
	return listen
}

// firstLANIP returns the first non-loopback IPv4 address of this machine.
func firstLANIP() string {
	ips := LocalIPs()
	if len(ips) == 0 {
		return ""
	}
	return ips[0]
}

// LocalIPs returns all non-loopback IPv4 addresses for display in the UI.
func LocalIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipNet, ok := a.(*net.IPNet); ok {
				if ip4 := ipNet.IP.To4(); ip4 != nil && !ip4.IsLoopback() && !ip4.IsLinkLocalUnicast() {
					out = append(out, ip4.String())
				}
			}
		}
	}
	return out
}

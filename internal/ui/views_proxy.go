package ui

import (
	"fmt"
	"strings"

	"kaxiom/internal/relay"
)

// Proxy tab: relay status, upstream transport, join instructions.

func (m *Model) renderProxy(w, h int) string {
	s := m.proxyState
	var b strings.Builder
	b.WriteString(styleBold.Render("NetherNet relay") + "\n\n")

	status := styleFaint.Render("○ Stopped")
	if m.proxyBusy {
		status = styleYellow.Render("◌ Starting…")
	} else if s.Running {
		status = styleAccentB.Render("● Running")
	}
	b.WriteString(row("Status", status))
	listen := s.ListenAddr
	if listen == "" {
		listen = m.cfg.ListenAddr
	}
	b.WriteString(row("Listen", styleText.Render(listen)))

	scheme := "http"
	if s.TLS || (m.cfg.TLSCert != "" && m.cfg.TLSKey != "") {
		scheme = "https"
	}
	if s.Running {
		b.WriteString(row("Join URL", styleAccentB.Render(scheme+"://"+s.AdvertiseAddr)))
		b.WriteString(row("NetherNet ID", styleText.Render(s.NetworkID)))
	} else {
		b.WriteString(row("Join URL", styleFaint.Render(scheme+"://"+advertisePreview(listen))))
	}
	remote := m.cfg.Remote
	if s.Running {
		remote = s.Remote
	}
	if remote == "" {
		b.WriteString(row("Remote", styleYellow.Render("not set — use /remote lifeboat or /remote <url>")))
		b.WriteString(row("Transport", styleFaint.Render("—")))
	} else {
		b.WriteString(row("Remote", styleText.Render(remote)))
		tr := relay.TransportOf(relay.NormalizeRemote(remote))
		trLabel := "NetherNet (WebRTC)"
		if tr == "raknet" {
			trLabel = "RakNet (upstream leg)"
		}
		b.WriteString(row("Upstream", styleText.Render(trLabel)))
	}
	tls := styleFaint.Render("off")
	if scheme == "https" {
		tls = styleGreen.Render("on")
	}
	b.WriteString(row("TLS", tls))
	b.WriteString(row("Clients", styleText.Render(fmt.Sprintf("%d connected", s.Clients))))
	b.WriteString(row("Traffic", styleText.Render(fmt.Sprintf("↑ %d to server   ↓ %d to client", s.PacketsToServer, s.PacketsToClient))))
	b.WriteString(row("MTU cap", styleText.Render(fmt.Sprintf("%d (0 = no cap)", m.cfg.RakNetMTU))))
	b.WriteString(row("Dial tries", styleText.Render(fmt.Sprintf("%d (fresh DNS lookup each, 15s silence timeout per address)", m.cfg.DialAttempts))))
	if m.debugOn.Load() {
		b.WriteString(row("Debug", styleYellow.Render("● on")+styleFaint.Render("  → "+m.debugPath)))
	} else {
		b.WriteString(row("Debug", styleFaint.Render("off — /debug logs every packet to a file")))
	}

	b.WriteString("\n")
	b.WriteString(styleBold.Render("How to join") + "\n")
	if s.Running {
		b.WriteString(styleDim.Render("  1. Open Minecraft Bedrock (same protocol version as this relay).") + "\n")
		b.WriteString(styleDim.Render("  2. Play → Servers → Add Server.") + "\n")
		b.WriteString(styleDim.Render("  3. Address: ") + styleAccent.Render(scheme+"://"+s.AdvertiseAddr) + "\n")
		b.WriteString(styleFaint.Render("  The relay dials the remote server using your Xbox account and forwards the session.") + "\n")
	} else if remote == "" {
		b.WriteString(styleDim.Render("  Set the upstream server first: /remote lifeboat  (or /remote <url>)") + "\n")
		b.WriteString(styleDim.Render("  Then press Enter here or run /connect.") + "\n")
	} else {
		b.WriteString(styleDim.Render("  Press Enter to start the relay.") + "\n")
		b.WriteString(styleFaint.Render("  /listen <addr> changes the local port · /ping checks the remote server") + "\n")
		if t := relay.TransportOf(relay.NormalizeRemote(remote)); t == "raknet" {
			b.WriteString(styleFaint.Render("  RakNet upstream: the game still joins this relay via the NetherNet Join URL above.") + "\n")
		}
	}
	return panel(b.String(), w, h)
}

// advertisePreview mirrors the relay's advertiseAddr for display before the
// relay starts (first LAN IP + the port of the listen address).
func advertisePreview(listen string) string {
	if ips := relay.LocalIPs(); len(ips) > 0 {
		if idx := strings.LastIndex(listen, ":"); idx >= 0 {
			return ips[0] + listen[idx:]
		}
	}
	return listen
}

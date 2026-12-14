package relay

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/df-mc/go-nethernet/endpoint"
	"github.com/sandertv/gophertunnel/minecraft"
)

// This file holds the NetherNet (WebRTC) side of the relay:
//
//   - downstream: the signaling server (HTTP or HTTPS) and the game listener
//     the Minecraft client connects to. This leg is always NetherNet,
//     regardless of the upstream transport.
//   - upstream: dialing a NetherNet server (remote addresses given as
//     http:// or https:// URLs) through gophertunnel, and pinging it.

// openNetherNetListener starts the signaling server on listenAddr (HTTPS when
// both a certificate and a key are given) and opens the gophertunnel game
// listener on top of it.
func (m *Manager) openNetherNetListener(listenAddr, tlsCert, tlsKey string) (*endpoint.Handler, *minecraft.Listener, bool, error) {
	useTLS := tlsCert != "" && tlsKey != ""
	var (
		handler *endpoint.Handler
		err     error
	)
	if useTLS {
		handler, err = endpoint.ServeTLS(listenAddr, tlsCert, tlsKey)
	} else {
		handler, err = endpoint.Serve(listenAddr)
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("start signaling server on %s: %w", listenAddr, err)
	}

	quiet := slog.New(slog.DiscardHandler)
	network := minecraft.NetherNet{Signaling: handler, Log: quiet}
	listener, err := minecraft.ListenConfig{
		StatusProvider: minecraft.NewStatusProvider(m.cfg.ServerName, "kaxiom relay"),
		ErrorLog:       quiet,
	}.ListenNetwork(network, handler.NetworkID())
	if err != nil {
		_ = handler.Close()
		return nil, nil, false, fmt.Errorf("listen on nethernet: %w", err)
	}
	return handler, listener, useTLS, nil
}

// dialNetherNetUpstream dials an upstream NetherNet server. The Xbox identity
// (PlayFab login, multiplayer token bound to the connection key) is handled by
// gophertunnel's dialer using the TokenSource configured by the relay.
func dialNetherNetUpstream(ctx context.Context, dialer *minecraft.Dialer, remote string) (*minecraft.Conn, error) {
	network := minecraft.NetherNet{Signaling: endpoint.NewClient(), Log: slog.New(slog.DiscardHandler)}
	return dialer.DialContextNetwork(ctx, network, remote)
}

// pingNetherNet queries the status of a NetherNet server.
func pingNetherNet(ctx context.Context, remote string) (PingResult, error) {
	st, err := endpoint.NewClient().Status(ctx, remote)
	if err != nil {
		return PingResult{}, err
	}
	return PingResult{
		Transport:   "nethernet",
		ServerName:  st.ServerName,
		PlayerCount: st.PlayerCount,
		MaxPlayers:  st.MaxPlayerCount,
		Version:     st.Version,
		Protocol:    st.Protocol,
	}, nil
}

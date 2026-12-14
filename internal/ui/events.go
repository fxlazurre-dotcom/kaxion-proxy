package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"kaxiom/internal/auth"
)

// handleEvent applies one background event (log line, auth progress, relay
// state change) to the model.
func (m *Model) handleEvent(ev event) {
	switch ev.kind {
	case "log":
		m.addLog(ev.level, ev.text)

	case "auth_code":
		m.deviceCode = ev.code
		m.chatAdd("kx", "Open "+ev.code.VerificationURI+" and enter code "+ev.code.UserCode+" (also shown in the Account tab).")

	case "auth_done":
		m.loggingIn = false
		if m.loginCancel != nil {
			m.loginCancel()
			m.loginCancel = nil
		}
		m.deviceCode = auth.DeviceCode{}
		if m.auth.SignedIn() {
			m.signedIn = true
			m.profile = m.auth.Profile()
			if ev.err != nil {
				m.chatAdd("warn", "Signed in, but loading the Xbox profile failed: "+ev.err.Error())
			} else {
				m.chatAdd("kx", fmt.Sprintf("Signed in as %s · XUID %s.", m.profile.Gamertag, m.profile.XUID))
			}
			if m.pendingStart {
				m.pendingStart = false
				m.chatAdd("dim", "Continuing with relay start…")
				go m.startProxyAsync()
			}
		} else if ev.err != nil && !errors.Is(ev.err, context.Canceled) && !strings.Contains(ev.err.Error(), "context canceled") {
			m.chatAdd("error", "Sign-in failed: "+ev.err.Error())
		} else {
			m.chatAdd("dim", "Sign-in cancelled.")
		}

	case "profile_done":
		m.profileBusy = false
		if ev.err != nil {
			if ev.text == "startup" {
				m.chatAdd("warn", "Saved Xbox session could not be refreshed: "+ev.err.Error()+". Run /login to sign in again.")
			} else {
				m.chatAdd("error", "Profile refresh failed: "+ev.err.Error())
			}
			return
		}
		m.profile = ev.profile
		if ev.text == "startup" {
			m.chatAdd("kx", fmt.Sprintf("Welcome back, %s. Xbox session refreshed.", ev.profile.Gamertag))
		} else {
			m.chatAdd("kx", fmt.Sprintf("Profile refreshed: %s · XUID %s.", ev.profile.Gamertag, ev.profile.XUID))
		}

	case "proxy_state":
		m.proxyState = ev.state

	case "proxy_started":
		m.proxyBusy = false
		if ev.err != nil {
			m.chatAdd("error", "Relay failed to start: "+ev.err.Error())
			return
		}
		s := m.prx.State()
		scheme := "http"
		if s.TLS {
			scheme = "https"
		}
		m.chatAdd("kx", fmt.Sprintf("Relay is live at %s://%s → %s [%s upstream].", scheme, s.AdvertiseAddr, s.Remote, s.Transport))
		m.chatAdd("dim", "In Minecraft: Servers → Add Server and paste the relay URL as the address, then join.")

	case "pong":
		if ev.err != nil {
			m.chatAdd("error", "Ping failed: "+ev.err.Error())
		} else {
			m.chatAdd("kx", "Remote is online: "+ev.text)
		}

	case "copy_done":
		if ev.err != nil {
			m.chatAdd("warn", "Could not copy the code: "+ev.err.Error())
		} else {
			m.chatAdd("dim", "Code copied to clipboard.")
		}
	}
}

// ---------------------------------------------------------------------------
// Auth actions
// ---------------------------------------------------------------------------

func (m *Model) startLogin() tea.Cmd {
	if m.loggingIn {
		return nil
	}
	m.loggingIn = true
	m.deviceCode = auth.DeviceCode{}
	ctx, cancel := context.WithCancel(m.ctx)
	m.loginCancel = cancel
	m.chatAdd("kx", "Starting Microsoft device sign-in…")
	go func() {
		err := m.auth.Login(ctx, func(dc auth.DeviceCode) {
			m.emit(event{kind: "auth_code", code: dc})
		})
		m.emit(event{kind: "auth_done", err: err})
	}()
	return nil
}

func (m *Model) cancelLogin() {
	if m.loginCancel != nil {
		m.loginCancel()
	}
}

func (m *Model) logout() {
	m.auth.Logout()
	m.signedIn = false
	m.profile = auth.Profile{}
	m.deviceCode = auth.DeviceCode{}
	m.chatAdd("kx", "Signed out. Cached token removed.")
}

func (m *Model) refreshProfile(reason string) tea.Cmd {
	if !m.signedIn || m.profileBusy {
		return nil
	}
	m.profileBusy = true
	go func() {
		p, err := m.auth.RefreshProfile(m.ctx)
		m.emit(event{kind: "profile_done", profile: p, err: err, text: reason})
	}()
	return nil
}

// ---------------------------------------------------------------------------
// Relay actions
// ---------------------------------------------------------------------------

func (m *Model) startProxyAsync() {
	m.proxyBusy = true
	m.emit(event{kind: "proxy_state", state: m.prx.State()})
	err := m.prx.Start(m.cfg.ListenAddr, m.cfg.Remote, m.cfg.TLSCert, m.cfg.TLSKey)
	m.emit(event{kind: "proxy_started", err: err})
}

func (m *Model) startProxy() tea.Cmd {
	if m.proxyBusy {
		return nil
	}
	if m.proxyState.Running {
		m.chatAdd("dim", "Relay is already running.")
		return nil
	}
	if m.cfg.Remote == "" {
		m.chatAdd("warn", "No remote server set. Use /remote <target>, e.g. /remote lifeboat or /remote http://host:19132")
		return nil
	}
	if !m.signedIn {
		m.chatAdd("warn", "Not signed in to Xbox. Starting sign-in first — the relay will start automatically afterwards.")
		m.pendingStart = true
		return m.startLogin()
	}
	m.proxyBusy = true
	go m.startProxyAsync()
	return nil
}

func (m *Model) stopProxy() {
	if m.proxyBusy {
		return
	}
	go m.prx.Stop()
}

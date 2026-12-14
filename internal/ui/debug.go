package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"kaxiom/internal/config"
	"kaxiom/internal/relay"
)

// closeDebugFile stops debug logging and closes the current log file.
func (m *Model) closeDebugFile() {
	m.debugOn.Store(false)
	if m.debugFile != nil {
		_ = m.debugFile.Sync()
		_ = m.debugFile.Close()
		m.debugFile = nil
	}
}

// toggleDebug turns /debug mode on or off. While on, every log line (including
// per-packet traces and raw upstream packets) goes to the Logs tab and to a file
// in the kaxiom config directory.
func (m *Model) toggleDebug() {
	if m.debugOn.Load() {
		m.addLog("info", "debug mode disabled (log saved to "+m.debugPath+")")
		m.closeDebugFile()
		m.chatAdd("kx", "Debug mode off (last state was logged). Log file: "+m.debugPath)
		return
	}
	dir := config.Path("logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		m.chatAdd("error", "Could not create log directory: "+err.Error())
		return
	}
	path := filepath.Join(dir, "debug-"+time.Now().Format("20060102-150405")+".log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		m.chatAdd("error", "Could not create debug log: "+err.Error())
		return
	}
	m.debugFile = f
	m.debugPath = path
	m.debugOn.Store(true)

	transport := "—"
	if m.cfg.Remote != "" {
		transport = relay.TransportOf(relay.NormalizeRemote(m.cfg.Remote))
	}
	fmt.Fprintf(f, "# kaxiom v%s debug log\n# time: %s\n# os/arch: %s/%s, go %s\n# listen: %s\n# remote: %s (transport %s, mtu cap %d)\n# local IPs: %s\n# token: %s\n\n",
		Version, time.Now().Format(time.RFC3339), runtime.GOOS, runtime.GOARCH, runtime.Version(),
		m.cfg.ListenAddr, m.cfg.Remote, transport, m.cfg.RakNetMTU,
		strings.Join(relay.LocalIPs(), ", "), m.auth.TokenPath())

	m.addLog("info", "debug mode enabled → "+path)
	m.chatAdd("kx", "Debug mode ON: every packet, raw upstream packet during login and each dial step is written to "+path+" (Logs tab shows it live).")
	m.chatAdd("dim", "Reproduce the problem, then /debug again to stop. Note: raw packet previews include login data — keep the file private.")
}

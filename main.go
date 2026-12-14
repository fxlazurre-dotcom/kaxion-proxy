// Command kaxiom is a Minecraft Bedrock helpful client that relays a game session
// through an MITM relay (NetherNet downstream, NetherNet or RakNet upstream) and
// exposes Xbox sign-in, server connection and packet modules through a terminal UI.
package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"kaxiom/internal/auth"
	"kaxiom/internal/config"
	"kaxiom/internal/modules"
	"kaxiom/internal/modules/impl/all"
	"kaxiom/internal/ui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "kaxiom:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := config.Load()

	am := auth.NewManager()
	am.Load()

	mm := modules.NewManager()
	all.Register(mm)
	mm.ApplyOverrides(cfg.Modules)
	mm.ApplyValueOverrides(cfg.ModuleValues)

	m := ui.New(cfg, am, mm)

	p := tea.NewProgram(m, tea.WithAltScreen())
	_, runErr := p.Run()
	m.Shutdown()
	if runErr != nil {
		return runErr
	}
	return nil
}

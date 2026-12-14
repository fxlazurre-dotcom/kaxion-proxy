// Package hud contains the separate overlay HUD element modules: Watermark,
// ArrayList and Coordinates. Each element is its own module, like the HUD
// category of the reference client, so it can be toggled and configured
// independently.
package hud

import "kaxiom/internal/modules"

// Register adds the HUD element modules to m.
func Register(m *modules.Manager) {
	m.Register(&Watermark{}, false)
	m.Register(&ArrayList{}, false)
	m.Register(&Coordinates{}, false)
}

package overlay

import (
	"sync"
	"sync/atomic"

	"kaxiom/internal/modules"
)

// Service owns the platform overlay window and its render thread. It is
// disabled by default; SetEnabled(true) (the "/test-clickgui on" command)
// enables the passive overlay (ESP / HUD), which is shown only while the
// Minecraft window is in the foreground. The interactive GUI is the in-game
// ".openconfig" form; the overlay has no ClickGUI. Only Windows builds create a
// window.
type Service struct {
	mods  *modules.Manager
	world *Store

	enabled atomic.Bool
	once    sync.Once
	done    chan struct{}

	plat platform
}

// platform is implemented per OS (overlay_windows.go / overlay_other.go).
type platform interface {
	start(s *Service)
	notify(s *Service)
	close(s *Service)
}

// NewService creates the overlay service. mods and world are read by the
// render loop; logf receives informational lines (may be nil).
func NewService(mods *modules.Manager, world *Store, logf func(level, format string, args ...any)) *Service {
	s := &Service{mods: mods, world: world, done: make(chan struct{}), plat: newPlatform(logf)}
	s.plat.start(s)
	return s
}

// SetEnabled turns the overlay on or off (persisted by the caller).
func (s *Service) SetEnabled(on bool) {
	if s == nil {
		return
	}
	if s.enabled.Swap(on) == on {
		return
	}
	s.plat.notify(s)
}

// Enabled reports whether the overlay is active.
func (s *Service) Enabled() bool {
	return s != nil && s.enabled.Load()
}

// Close shuts the overlay thread down.
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		s.enabled.Store(false)
		s.plat.close(s)
		<-s.done
	})
}

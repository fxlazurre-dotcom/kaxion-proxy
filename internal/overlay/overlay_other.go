//go:build !windows

package overlay

// The external overlay is Windows-only (layered Win32 window + GDI text).
// On other systems the service exists but does nothing.

type noopPlatform struct{}

func newPlatform(func(level, format string, args ...any)) platform { return noopPlatform{} }

func (noopPlatform) start(s *Service) { close(s.done) }
func (noopPlatform) notify(*Service)  {}
func (noopPlatform) close(*Service)   {}

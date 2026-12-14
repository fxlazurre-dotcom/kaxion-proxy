package relay

import (
	"context"

	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/resource"
)

// packCache wraps gophertunnel's DirResourcePackCache. It stores every
// resource pack downloaded from an upstream server as <uuid>_<version>.mcpack
// and loads it back on later joins instead of downloading it again. Cache hits
// and newly saved packs are written to the kaxiom log.
type packCache struct {
	inner minecraft.DirResourcePackCache
	sink  func(level, format string, args ...any)
}

func (c *packCache) Load(ctx context.Context, key minecraft.ResourcePackCacheKey) (*resource.Pack, error) {
	pack, err := c.inner.Load(ctx, key)
	if err == nil && pack != nil {
		c.sink("info", "resource pack cache hit: %s v%s (%d bytes)", key.UUID, key.Version, key.Size)
	}
	return pack, err
}

func (c *packCache) Store(ctx context.Context, key minecraft.ResourcePackCacheKey, pack *resource.Pack) error {
	err := c.inner.Store(ctx, key, pack)
	if err != nil {
		c.sink("warn", "could not save resource pack %s v%s: %v", key.UUID, key.Version, err)
		return err
	}
	c.sink("info", "server pack downloaded and saved: %s v%s (%d bytes) → %s", key.UUID, key.Version, key.Size, c.inner.Dir)
	return nil
}

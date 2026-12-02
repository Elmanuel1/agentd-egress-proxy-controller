package agentd

import (
	"context"
	"crypto/sha256"
	"maps"
	"slices"
	"sync"
	"time"
)

// CacheTTL is how long an answer from agentd is reused (agentd EG-2: at most 60 s).
const CacheTTL = 60 * time.Second

// maxEntries bounds the cache: at this many entries, an insert first drops the expired ones, and is not kept
// when none had expired.
const maxEntries = 10_000

type Sessions interface {
	Vaults(ctx context.Context, sessionID, workToken string) ([]string, error)
}

// Cache keeps agentd's successful answers for CacheTTL per digest of session id and work token, so the
// token itself is never held. Refusals and failures are not kept.
type Cache struct {
	next    Sessions
	now     func() time.Time
	mu      sync.Mutex
	entries map[[sha256.Size]byte]cached
}

type cached struct {
	vaults  []string
	expires time.Time
}

func NewCache(next Sessions, now func() time.Time) *Cache {
	return &Cache{next: next, now: now, entries: map[[sha256.Size]byte]cached{}}
}

func (c *Cache) Vaults(ctx context.Context, sessionID, workToken string) ([]string, error) {
	digest := sha256.Sum256([]byte(sessionID + "\x00" + workToken))
	c.mu.Lock()
	hit, ok := c.entries[digest]
	c.mu.Unlock()
	if ok && c.now().Before(hit.expires) {
		return slices.Clone(hit.vaults), nil
	}
	vaults, err := c.next.Vaults(ctx, sessionID, workToken)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if len(c.entries) >= maxEntries {
		maps.DeleteFunc(c.entries, func(_ [sha256.Size]byte, e cached) bool { return !now.Before(e.expires) })
	}
	if len(c.entries) < maxEntries {
		c.entries[digest] = cached{vaults: slices.Clone(vaults), expires: now.Add(CacheTTL)}
	}
	return vaults, nil
}

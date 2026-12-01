package futar

import (
	"sync"
	"time"
)

// ttlCache keeps values for a while, and at most size of them: when full, it drops the
// expired ones, and everything if none has expired. Enough for one replica's few lookups.
type ttlCache[K comparable, V any] struct {
	mu    sync.Mutex
	ttl   time.Duration
	size  int
	items map[K]cacheItem[V]
	now   func() time.Time
}

type cacheItem[V any] struct {
	value   V
	expires time.Time
}

func newTTLCache[K comparable, V any](ttl time.Duration, size int) *ttlCache[K, V] {
	return &ttlCache[K, V]{ttl: ttl, size: size, items: map[K]cacheItem[V]{}, now: time.Now}
}

func (c *ttlCache[K, V]) get(key K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	item, ok := c.items[key]
	if !ok || !c.now().Before(item.expires) {
		var zero V
		return zero, false
	}
	return item.value, true
}

func (c *ttlCache[K, V]) put(key K, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if len(c.items) >= c.size {
		for k, item := range c.items {
			if !now.Before(item.expires) {
				delete(c.items, k)
			}
		}
		if len(c.items) >= c.size {
			clear(c.items)
		}
	}
	c.items[key] = cacheItem[V]{value: value, expires: now.Add(c.ttl)}
}

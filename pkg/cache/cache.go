// Package cache provides bounded TTL caches with LRU eviction and request coalescing.
package cache

import (
	"container/list"
	"context"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

type Stats struct{ Hits, Misses, Evictions uint64 }

type entry[K comparable, V any] struct {
	key     K
	value   V
	expires time.Time
	size    int64
}

type Cache[K comparable, V any] struct {
	mu         sync.Mutex
	items      map[K]*list.Element
	lru        *list.List
	maxEntries int
	maxBytes   int64
	bytes      int64
	ttl        time.Duration
	sizeOf     func(V) int64
	now        func() time.Time
	hits       atomic.Uint64
	misses     atomic.Uint64
	evictions  atomic.Uint64
}

func New[K comparable, V any](maxEntries int, maxBytes int64, ttl time.Duration, sizeOf func(V) int64) *Cache[K, V] {
	if maxEntries < 1 {
		maxEntries = 1
	}
	if sizeOf == nil {
		sizeOf = func(V) int64 { return 1 }
	}
	return &Cache[K, V]{items: make(map[K]*list.Element, maxEntries), lru: list.New(), maxEntries: maxEntries, maxBytes: maxBytes, ttl: ttl, sizeOf: sizeOf, now: time.Now}
}

func (c *Cache[K, V]) Get(key K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.items[key]
	if !ok {
		c.misses.Add(1)
		var zero V
		return zero, false
	}
	item := element.Value.(*entry[K, V])
	if !item.expires.IsZero() && c.now().After(item.expires) {
		c.remove(element)
		c.misses.Add(1)
		var zero V
		return zero, false
	}
	c.lru.MoveToFront(element)
	c.hits.Add(1)
	return item.value, true
}

func (c *Cache[K, V]) Set(key K, value V) bool {
	size := c.sizeOf(value)
	if size < 0 {
		return false
	}
	if c.maxBytes > 0 && size > c.maxBytes {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.items[key]; ok {
		c.remove(existing)
	}
	item := &entry[K, V]{key: key, value: value, size: size}
	if c.ttl > 0 {
		item.expires = c.now().Add(c.ttl)
	}
	c.items[key] = c.lru.PushFront(item)
	c.bytes += size
	for len(c.items) > c.maxEntries || (c.maxBytes > 0 && c.bytes > c.maxBytes) {
		c.remove(c.lru.Back())
		c.evictions.Add(1)
	}
	return true
}

func (c *Cache[K, V]) Delete(key K) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.items[key]; ok {
		c.remove(element)
	}
}
func (c *Cache[K, V]) Len() int     { c.mu.Lock(); defer c.mu.Unlock(); return len(c.items) }
func (c *Cache[K, V]) Bytes() int64 { c.mu.Lock(); defer c.mu.Unlock(); return c.bytes }
func (c *Cache[K, V]) Stats() Stats {
	return Stats{Hits: c.hits.Load(), Misses: c.misses.Load(), Evictions: c.evictions.Load()}
}
func (c *Cache[K, V]) remove(element *list.Element) {
	if element == nil {
		return
	}
	item := element.Value.(*entry[K, V])
	delete(c.items, item.key)
	c.bytes -= item.size
	c.lru.Remove(element)
}

type Coalescer[V any] struct{ group singleflight.Group }

func (c *Coalescer[V]) Do(ctx context.Context, key string, fn func(context.Context) (V, error)) (V, error, bool) {
	result := c.group.DoChan(key, func() (any, error) { return fn(ctx) })
	select {
	case <-ctx.Done():
		var zero V
		return zero, ctx.Err(), false
	case completed := <-result:
		if completed.Err != nil {
			var zero V
			return zero, completed.Err, completed.Shared
		}
		return completed.Val.(V), nil, completed.Shared
	}
}

package auth

import (
	"container/list"
	"context"
	"sync"
	"time"
)

type Identity struct {
	UserID      int64
	KeyID       int64
	GithubLogin string
}

type Listener interface {
	Wait(context.Context) (string, error)
}

type cacheEntry struct {
	prefixHash string
	identity   *Identity
	expiresAt  time.Time
	elem       *list.Element
}

type Cache struct {
	mu      sync.Mutex
	max     int
	ttl     time.Duration
	entries map[string]*cacheEntry
	lru     *list.List
}

func NewCache(max int, ttl time.Duration) *Cache {
	return &Cache{
		max:     max,
		ttl:     ttl,
		entries: make(map[string]*cacheEntry, max),
		lru:     list.New(),
	}
}

func (c *Cache) Get(prefixHash string) (*Identity, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[prefixHash]
	if !ok {
		return nil, false
	}
	if time.Now().After(entry.expiresAt) {
		c.removeLocked(entry)
		return nil, false
	}
	c.lru.MoveToFront(entry.elem)
	return entry.identity, true
}

func (c *Cache) Put(prefixHash string, id *Identity) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if entry, ok := c.entries[prefixHash]; ok {
		entry.identity = id
		entry.expiresAt = time.Now().Add(c.ttl)
		c.lru.MoveToFront(entry.elem)
		return
	}

	entry := &cacheEntry{
		prefixHash: prefixHash,
		identity:   id,
		expiresAt:  time.Now().Add(c.ttl),
	}
	entry.elem = c.lru.PushFront(entry)
	c.entries[prefixHash] = entry

	for len(c.entries) > c.max {
		oldest := c.lru.Back()
		if oldest == nil {
			break
		}
		c.removeLocked(oldest.Value.(*cacheEntry))
	}
}

func (c *Cache) Invalidate(prefixHash string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if entry, ok := c.entries[prefixHash]; ok {
		c.removeLocked(entry)
	}
}

func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

func (c *Cache) ListenInvalidations(ctx context.Context, l Listener) error {
	for {
		payload, err := l.Wait(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		c.Invalidate(payload)
	}
}

func (c *Cache) removeLocked(entry *cacheEntry) {
	delete(c.entries, entry.prefixHash)
	c.lru.Remove(entry.elem)
}

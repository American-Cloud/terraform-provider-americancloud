package provider

import (
	"context"
	"sync"
	"time"
)

// listCacheTTL is the time that the result of one list call stays in use
// after the answer arrives. A plan reads all the resources of one parent in a
// few seconds, so a short time is sufficient, and a change from outside
// Terraform shows on the next read.
const listCacheTTL = 5 * time.Second

// listCache shares the result of one list call between the resources that
// read at the same time.
//
// Some resources have no API route for one item, so each of them reads the
// full list of its parent. Terraform reads many resources at the same time.
// Without a shared result, a parent with N items gets N equal requests at
// once, and the API answers 429.
//
// The key identifies the list, for example a DNS zone id. The first caller
// makes the request. Each caller that arrives before the answer waits for
// that answer. A caller must not change the items: all callers get the same
// slice.
type listCache[T any] struct {
	ttl     time.Duration
	mu      sync.Mutex
	entries map[string]*listCacheEntry[T]
}

type listCacheEntry[T any] struct {
	done      chan struct{} // closed when the fields below are set
	completed time.Time
	items     []T
	err       error
}

func newListCache[T any]() *listCache[T] {
	return &listCache[T]{ttl: listCacheTTL, entries: map[string]*listCacheEntry[T]{}}
}

// get returns the list for the key. It calls fetch only when the cache has no
// result that is in progress or recent. An error is not kept: the next caller
// makes a new request.
//
// A request in progress does not expire. The SDK can wait for a long time
// when the API answers 429, and a second request in that time makes the load
// worse.
func (c *listCache[T]) get(ctx context.Context, key string, fetch func(ctx context.Context) ([]T, error)) ([]T, error) {
	c.mu.Lock()
	entry, ok := c.entries[key]
	if ok && entry.expired(c.ttl) {
		ok = false
	}
	if !ok {
		entry = &listCacheEntry[T]{done: make(chan struct{})}
		c.entries[key] = entry
		c.mu.Unlock()

		entry.items, entry.err = fetch(ctx)
		entry.completed = time.Now()
		close(entry.done)
		if entry.err != nil {
			c.drop(key, entry)
		}
		return entry.items, entry.err
	}
	c.mu.Unlock()

	select {
	case <-entry.done:
		return entry.items, entry.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// expired reports whether the answer arrived more than ttl ago.
func (e *listCacheEntry[T]) expired(ttl time.Duration) bool {
	select {
	case <-e.done:
		return time.Since(e.completed) >= ttl
	default:
		return false // in progress
	}
}

// invalidate removes the result for the key. Call it after each write that
// changes the list, and before a read that must see the present state. A
// request that is in progress still answers its waiting callers, but no later
// caller uses its result.
func (c *listCache[T]) invalidate(key string) {
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}

// drop removes the entry only if it is still the entry of the key.
func (c *listCache[T]) drop(key string, entry *listCacheEntry[T]) {
	c.mu.Lock()
	if c.entries[key] == entry {
		delete(c.entries, key)
	}
	c.mu.Unlock()
}

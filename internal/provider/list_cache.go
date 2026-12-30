package provider

import (
	"context"
	"sync"
	"time"

	acsdk "github.com/American-Cloud/americancloud-sdk-go"
	acclient "github.com/American-Cloud/americancloud-sdk-go/client"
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
// The key identifies the list: see listID. The first caller makes the
// request. Each caller that arrives before the answer waits for
// that answer. A caller must not change the items: all callers get the same
// slice.
type listCache[K comparable, T any] struct {
	ttl     time.Duration
	mu      sync.Mutex
	entries map[K]*listCacheEntry[T]
}

type listCacheEntry[T any] struct {
	done      chan struct{} // closed when the fields below are set
	completed time.Time
	items     []T
	err       error
}

func newListCache[K comparable, T any]() *listCache[K, T] {
	return &listCache[K, T]{ttl: listCacheTTL, entries: map[K]*listCacheEntry[T]{}}
}

// listID is the cache key of one list: the configured client and the parent
// of the list, for example a DNS zone id or a public IP id. The parent is
// empty for a list of the account. The client is a part of the key, so that
// two provider configurations in one process do not share a list.
type listID struct {
	client *acclient.Client
	parent string
}

// The lists that the resources share. Each resource of this group has no API
// route for one item, so its Read finds the item in the list of its parent.
// Each write of such a resource must invalidate the list that it changes.
var (
	dnsZoneLists                = newListCache[listID, *acsdk.ZoneResponseDto]()               // of the account
	dnsRecordLists              = newListCache[listID, *acsdk.RecordResponseDto]()             // of a zone
	firewallRuleLists           = newListCache[listID, *acsdk.FirewallRuleResponseDto]()       // of a public IP
	portForwardingRuleLists     = newListCache[listID, *acsdk.PortForwardingRuleResponseDto]() // of a public IP
	loadBalancerRuleLists       = newListCache[listID, *acsdk.LoadBalancerRuleResponseDto]()   // of a public IP
	sshKeyLists                 = newListCache[listID, *acsdk.SSHKeyListItemDto]()             // of the account
	objectStorageUnitLists      = newListCache[listID, *acsdk.ObjectStorageUnitDto]()          // of the account
	objectStorageAccessKeyLists = newListCache[listID, *acsdk.ObjectStorageAccessKeyDto]()     // of a storage unit
)

// get returns the list for the key. It calls fetch only when the cache has no
// result that is in progress or recent. An error is not kept: the next caller
// makes a new request.
//
// A request in progress does not expire. The SDK can wait for a long time
// when the API answers 429, and a second request in that time makes the load
// worse.
func (c *listCache[K, T]) get(ctx context.Context, key K, fetch func(ctx context.Context) ([]T, error)) ([]T, error) {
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
func (c *listCache[K, T]) invalidate(key K) {
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}

// drop removes the entry only if it is still the entry of the key.
func (c *listCache[K, T]) drop(key K, entry *listCacheEntry[T]) {
	c.mu.Lock()
	if c.entries[key] == entry {
		delete(c.entries, key)
	}
	c.mu.Unlock()
}

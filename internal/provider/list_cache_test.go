package provider

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Many resources of one parent read at the same time. They must share one
// list request.
func TestListCacheSharesOneRequest(t *testing.T) {
	cache := newListCache[string, int]()
	var calls atomic.Int32
	release := make(chan struct{})
	fetch := func(context.Context) ([]int, error) {
		calls.Add(1)
		<-release
		return []int{1, 2, 3}, nil
	}

	const readers = 50
	var wg sync.WaitGroup
	results := make([][]int, readers)
	for i := range readers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := cache.get(context.Background(), "zone-1", fetch)
			if err != nil {
				t.Errorf("reader %d: %v", i, err)
			}
			results[i] = items
		}()
	}
	// Let each reader arrive before the request completes.
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("list requests = %d, want 1", got)
	}
	for i, items := range results {
		if len(items) != 3 {
			t.Errorf("reader %d: items = %v", i, items)
		}
	}

	// A later reader in the valid time uses the same result.
	if _, err := cache.get(context.Background(), "zone-1", fetch); err != nil || calls.Load() != 1 {
		t.Fatalf("later reader: requests = %d, err = %v, want 1 request", calls.Load(), err)
	}
}

func TestListCacheKeysAreSeparate(t *testing.T) {
	cache := newListCache[string, string]()
	fetch := func(value string) func(context.Context) ([]string, error) {
		return func(context.Context) ([]string, error) { return []string{value}, nil }
	}
	a, _ := cache.get(context.Background(), "zone-a", fetch("a"))
	b, _ := cache.get(context.Background(), "zone-b", fetch("b"))
	if a[0] != "a" || b[0] != "b" {
		t.Fatalf("zone-a = %v, zone-b = %v", a, b)
	}
}

// A write changes the list. The read after it must make a new request.
func TestListCacheInvalidate(t *testing.T) {
	cache := newListCache[string, int]()
	var calls atomic.Int32
	fetch := func(context.Context) ([]int, error) {
		return []int{int(calls.Add(1))}, nil
	}
	first, _ := cache.get(context.Background(), "zone-1", fetch)
	cache.invalidate("zone-1")
	second, _ := cache.get(context.Background(), "zone-1", fetch)
	if first[0] != 1 || second[0] != 2 {
		t.Fatalf("first = %v, second = %v, want 1 then 2", first, second)
	}
}

// A request that started before a write must not answer a reader that comes
// after the write.
func TestListCacheInvalidateDuringRequest(t *testing.T) {
	cache := newListCache[string, string]()
	started := make(chan struct{})
	release := make(chan struct{})
	slow := func(context.Context) ([]string, error) {
		close(started)
		<-release
		return []string{"before the write"}, nil
	}
	done := make(chan []string)
	go func() {
		items, _ := cache.get(context.Background(), "zone-1", slow)
		done <- items
	}()
	<-started
	cache.invalidate("zone-1")

	after, _ := cache.get(context.Background(), "zone-1", func(context.Context) ([]string, error) {
		return []string{"after the write"}, nil
	})
	if after[0] != "after the write" {
		t.Fatalf("reader after the write got %v", after)
	}
	close(release)
	if before := <-done; before[0] != "before the write" {
		t.Fatalf("first reader got %v", before)
	}
	// The slow request must not replace the newer result.
	again, _ := cache.get(context.Background(), "zone-1", func(context.Context) ([]string, error) {
		return []string{"third request"}, nil
	})
	if again[0] != "after the write" {
		t.Fatalf("reader after the slow request got %v", again)
	}
}

// An error is not kept. The next reader makes a new request.
func TestListCacheDoesNotKeepAnError(t *testing.T) {
	cache := newListCache[string, int]()
	failure := errors.New("list failed")
	if _, err := cache.get(context.Background(), "zone-1", func(context.Context) ([]int, error) { return nil, failure }); !errors.Is(err, failure) {
		t.Fatalf("err = %v, want the list error", err)
	}
	items, err := cache.get(context.Background(), "zone-1", func(context.Context) ([]int, error) { return []int{7}, nil })
	if err != nil || len(items) != 1 || items[0] != 7 {
		t.Fatalf("items = %v, err = %v, want a new request", items, err)
	}
}

func TestListCacheExpires(t *testing.T) {
	cache := newListCache[string, int]()
	cache.ttl = 20 * time.Millisecond
	var calls atomic.Int32
	fetch := func(context.Context) ([]int, error) { return []int{int(calls.Add(1))}, nil }
	_, _ = cache.get(context.Background(), "zone-1", fetch)
	time.Sleep(40 * time.Millisecond)
	items, _ := cache.get(context.Background(), "zone-1", fetch)
	if items[0] != 2 {
		t.Fatalf("items = %v, want a new request after the valid time", items)
	}
}

// A request in progress does not expire, however long it takes. The SDK can
// wait on a 429 answer, and a second request in that time adds load.
func TestListCacheRequestInProgressDoesNotExpire(t *testing.T) {
	cache := newListCache[string, int]()
	cache.ttl = 10 * time.Millisecond
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	go func() {
		_, _ = cache.get(context.Background(), "zone-1", func(context.Context) ([]int, error) {
			calls.Add(1)
			close(started)
			<-release
			return []int{1}, nil
		})
	}()
	<-started
	time.Sleep(30 * time.Millisecond) // longer than the valid time

	done := make(chan []int)
	go func() {
		items, _ := cache.get(context.Background(), "zone-1", func(context.Context) ([]int, error) {
			calls.Add(1)
			return []int{2}, nil
		})
		done <- items
	}()
	close(release)
	if items := <-done; items[0] != 1 || calls.Load() != 1 {
		t.Fatalf("items = %v, requests = %d, want the first answer and 1 request", items, calls.Load())
	}
}

// A reader that waits stops when its context ends.
func TestListCacheWaiterStopsWithItsContext(t *testing.T) {
	cache := newListCache[string, int]()
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	go func() {
		_, _ = cache.get(context.Background(), "zone-1", func(context.Context) ([]int, error) {
			close(started)
			<-release
			return nil, nil
		})
	}()
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := cache.get(ctx, "zone-1", func(context.Context) ([]int, error) { return nil, nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

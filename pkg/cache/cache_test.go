package cache

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLRUBoundsTTLAndStats(t *testing.T) {
	now := time.Unix(0, 0)
	cache := New[string, []byte](2, 5, time.Minute, func(value []byte) int64 { return int64(len(value)) })
	cache.now = func() time.Time { return now }
	cache.Set("a", []byte("12"))
	cache.Set("b", []byte("34"))
	if _, ok := cache.Get("a"); !ok {
		t.Fatal("expected cache hit")
	}
	cache.Set("c", []byte("56"))
	if _, ok := cache.Get("b"); ok {
		t.Fatal("least recently used entry was not evicted")
	}
	if cache.Bytes() > 5 || cache.Len() > 2 {
		t.Fatal("cache exceeded configured bounds")
	}
	now = now.Add(2 * time.Minute)
	if _, ok := cache.Get("a"); ok {
		t.Fatal("expired cache entry returned")
	}
	stats := cache.Stats()
	if stats.Hits != 1 || stats.Evictions != 1 || stats.Misses != 2 {
		t.Fatalf("unexpected stats: %#v", stats)
	}
}
func TestCoalescerDeduplicatesConcurrentCalls(t *testing.T) {
	var coalescer Coalescer[int]
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	const workers = 12
	results := make(chan int, workers)
	errors := make(chan error, workers)
	for range workers {
		go func() {
			value, err, _ := coalescer.Do(context.Background(), "same", func(context.Context) (int, error) {
				calls.Add(1)
				once.Do(func() { close(started) })
				<-release
				return 42, nil
			})
			results <- value
			errors <- err
		}()
	}
	<-started
	time.Sleep(10 * time.Millisecond)
	close(release)
	for range workers {
		if err := <-errors; err != nil {
			t.Fatal(err)
		}
		if value := <-results; value != 42 {
			t.Fatalf("unexpected value %d", value)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("coalesced function called %d times", calls.Load())
	}
}

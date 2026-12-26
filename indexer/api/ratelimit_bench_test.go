package api

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// legacyRateLimiterEviction mirrors the pre-#1434 map scan so the benchmark
// below can compare old and new eviction at 1000 clients in one run.
type legacyRateLimiterEviction struct {
	mu      sync.Mutex
	buckets map[string]*clientBucket
	maxSize int
}

func newLegacyRateLimiterEviction(maxSize int) *legacyRateLimiterEviction {
	return &legacyRateLimiterEviction{
		buckets: make(map[string]*clientBucket),
		maxSize: maxSize,
	}
}

func (rl *legacyRateLimiterEviction) allow(clientKey string) bool {
	rl.mu.Lock()
	if _, ok := rl.buckets[clientKey]; !ok {
		rl.buckets[clientKey] = &clientBucket{tokens: 1, last: time.Now()}
		if len(rl.buckets) > rl.maxSize {
			var oldestKey string
			var oldestTime time.Time
			for key, bucket := range rl.buckets {
				bucket.mu.Lock()
				last := bucket.last
				bucket.mu.Unlock()
				if oldestKey == "" || last.Before(oldestTime) {
					oldestKey = key
					oldestTime = last
				}
			}
			if oldestKey != "" {
				delete(rl.buckets, oldestKey)
			}
		}
	}
	rl.mu.Unlock()
	return true
}

func BenchmarkRateLimiterEvictionMapScan(b *testing.B) {
	const maxSize = 1000
	rl := newLegacyRateLimiterEviction(maxSize)
	for i := 0; i < maxSize; i++ {
		rl.allow(fmt.Sprintf("ip:10.0.%d.%d", i/256, i%256))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rl.allow(fmt.Sprintf("ip:new-%d", i))
	}
}

func BenchmarkRateLimiterEvictionLRU(b *testing.B) {
	const maxSize = 1000
	rl := newPerClientRateLimiter(100, 100, maxSize)
	defer rl.Stop()
	for i := 0; i < maxSize; i++ {
		rl.allow(fmt.Sprintf("ip:10.0.%d.%d", i/256, i%256))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rl.allow(fmt.Sprintf("ip:new-%d", i))
	}
}

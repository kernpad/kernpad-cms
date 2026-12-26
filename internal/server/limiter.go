package server

import (
	"sync"
	"time"
)

// keyLimiter is a tiny in-memory token bucket used for login and comment rate
// limiting. It is intentionally per-process: Kernpad targets single-node
// deployments (ADR-010); a shared store would be added with MySQL/PG.
type keyLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	swept   time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newKeyLimiter() *keyLimiter {
	return &keyLimiter{buckets: map[string]*bucket{}, swept: time.Now()}
}

// Allow consumes one token for key. rate is tokens per second, burst the cap.
func (l *keyLimiter) Allow(key string, rate float64, burst int) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.swept) > 10*time.Minute {
		for k, b := range l.buckets {
			if now.Sub(b.last) > 30*time.Minute {
				delete(l.buckets, k)
			}
		}
		l.swept = now
	}
	b := l.buckets[key]
	if b == nil {
		b = &bucket{tokens: float64(burst), last: now}
		l.buckets[key] = b
	}
	b.tokens += now.Sub(b.last).Seconds() * rate
	if b.tokens > float64(burst) {
		b.tokens = float64(burst)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// Reset clears a key after a successful login.
func (l *keyLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.buckets, key)
}

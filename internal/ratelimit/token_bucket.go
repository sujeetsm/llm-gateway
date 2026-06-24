package ratelimit

import (
	"sync"
	"time"
)

// TokenBucket implements a per-tenant token bucket rate limiter.
// Each tenant gets an independent bucket replenished at a fixed rate.
//
// Design choice: in-memory for MVP. In production, swap the store for
// a Redis-backed implementation to support horizontal scaling.
// The interface is the same — callers don't know the difference.
type TokenBucket struct {
	mu       sync.Mutex
	tokens   float64
	capacity float64
	rate     float64 // tokens per second
	lastFill time.Time
}

func NewTokenBucket(capacity float64, ratePerMin float64) *TokenBucket {
	return &TokenBucket{
		tokens:   capacity,
		capacity: capacity,
		rate:     ratePerMin / 60.0,
		lastFill: time.Now(),
	}
}

// Allow returns true if the request can proceed, false if rate limited.
// cost is the number of tokens to consume (1 for request count, N for token-based limiting).
func (tb *TokenBucket) Allow(cost float64) bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(tb.lastFill).Seconds()
	tb.lastFill = now

	tb.tokens = min(tb.capacity, tb.tokens+elapsed*tb.rate)

	if tb.tokens < cost {
		return false
	}
	tb.tokens -= cost
	return true
}

// Store manages one bucket per tenant keyed by tenant ID.
type Store struct {
	mu      sync.RWMutex
	buckets map[string]*TokenBucket
}

func NewStore() *Store {
	return &Store{buckets: make(map[string]*TokenBucket)}
}

func (s *Store) GetOrCreate(tenantID string, capacity float64, ratePerMin float64) *TokenBucket {
	s.mu.RLock()
	if b, ok := s.buckets[tenantID]; ok {
		s.mu.RUnlock()
		return b
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	// Double-check after acquiring write lock
	if b, ok := s.buckets[tenantID]; ok {
		return b
	}
	b := NewTokenBucket(capacity, ratePerMin)
	s.buckets[tenantID] = b
	return b
}

func min(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

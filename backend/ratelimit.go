package main

import (
	"net"
	"net/http"
	"sync"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/time/rate"
)

// rateLimitEntry tracks the limiter and last-seen time for a given key (IP address).
type rateLimitEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// RateLimiter provides per-IP rate limiting for ConnectRPC endpoints.
type RateLimiter struct {
	mu       sync.Mutex
	entries  map[string]*rateLimitEntry
	rate     rate.Limit
	burst    int
	cleanTTL time.Duration
	stopCh   chan struct{}
	stopOnce sync.Once
}

// NewRateLimiter creates a rate limiter that allows 'r' requests per second
// with a burst capacity of 'b' per unique IP address.
// Stale entries are cleaned up after 'cleanTTL'.
func NewRateLimiter(r rate.Limit, b int, cleanTTL time.Duration) *RateLimiter {
	rl := &RateLimiter{
		entries:  make(map[string]*rateLimitEntry),
		rate:     r,
		burst:    b,
		cleanTTL: cleanTTL,
		stopCh:   make(chan struct{}),
	}

	// Background cleanup of stale rate limit entries
	go func() {
		ticker := time.NewTicker(cleanTTL)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				rl.cleanup()
			case <-rl.stopCh:
				return
			}
		}
	}()

	return rl
}

// Close stops the background cleanup goroutine.
func (rl *RateLimiter) Close() {
	if rl == nil {
		return
	}
	rl.stopOnce.Do(func() {
		if rl.stopCh != nil {
			close(rl.stopCh)
		}
	})
}

// getLimiter returns or creates a rate limiter for the given key.
func (rl *RateLimiter) getLimiter(key string) *rate.Limiter {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	entry, exists := rl.entries[key]
	if !exists {
		entry = &rateLimitEntry{
			limiter: rate.NewLimiter(rl.rate, rl.burst),
		}
		rl.entries[key] = entry
	}
	entry.lastSeen = time.Now()
	return entry.limiter
}

// cleanup removes entries that haven't been seen in cleanTTL.
func (rl *RateLimiter) cleanup() {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	cutoff := time.Now().Add(-rl.cleanTTL)
	for key, entry := range rl.entries {
		if entry.lastSeen.Before(cutoff) {
			delete(rl.entries, key)
		}
	}
}

// extractIP extracts the IP address from the ConnectRPC peer address.
// Falls back to the raw address if parsing fails.
func extractIP(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}

// withConnectRateLimit creates an HTTP middleware that enforces per-IP rate limiting
// BEFORE authentication middleware runs, so rate-limited requests cannot trigger Clerk lookups.
// Anonymous Health probes are exempt; all other requests (including authenticated Health) share the per-IP limiter.
func withConnectRateLimit(limiter *RateLimiter) func(http.Handler) http.Handler {
	errWriter := connect.NewErrorWriter()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/zenao.v1.ZenaoService/Health" && r.Header.Get("Authorization") == "" {
				next.ServeHTTP(w, r)
				return
			}

			ip := extractIP(r.RemoteAddr)
			if limiter == nil || !limiter.getLimiter(ip).Allow() {
				if errWriter.IsSupported(r) {
					_ = errWriter.Write(w, r, connect.NewError(connect.CodeResourceExhausted, nil))
					return
				}
				http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

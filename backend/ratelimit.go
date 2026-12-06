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

// readOnlyProcedures lists strictly unauthenticated, side-effect-free DB read RPCs
// eligible for the higher read rate limit.
// Any RPC that calls GetActor/GetOptionalActor/EnsureUserExists, carries an Authorization
// header (authenticated path calling Clerk), external APIs (Clerk/Stripe), password checks,
// heavy exports, mutations, or unknown procedures intentionally remains on the strict mutation limiter.
var readOnlyProcedures = map[string]struct{}{
	"/zenao.v1.ZenaoService/EntityRoles":                {},
	"/zenao.v1.ZenaoService/EntitiesWithRoles":          {},
	"/zenao.v1.ZenaoService/GetCommunity":               {},
	"/zenao.v1.ZenaoService/ListCommunities":            {},
	"/zenao.v1.ZenaoService/ListCommunitiesByEvent":     {},
	"/zenao.v1.ZenaoService/ListCommunitiesByUserRoles": {},
	"/zenao.v1.ZenaoService/GetEvent":                   {},
	"/zenao.v1.ZenaoService/ListEvents":                 {},
	"/zenao.v1.ZenaoService/GetUsersProfile":            {},
}

// withConnectRateLimit creates an HTTP middleware that enforces tiered per-IP rate limiting
// BEFORE authentication middleware runs, so rate-limited requests cannot trigger Clerk lookups.
// Only anonymous requests targeting readOnlyProcedures use readLimiter; all authenticated,
// mutation, sensitive, or unknown requests fall back to mutationLimiter (fail-closed).
func withConnectRateLimit(mutationLimiter, readLimiter *RateLimiter) func(http.Handler) http.Handler {
	errWriter := connect.NewErrorWriter()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hasAuth := r.Header.Get("Authorization") != ""
			if r.URL.Path == "/zenao.v1.ZenaoService/Health" && !hasAuth {
				next.ServeHTTP(w, r)
				return
			}

			activeLimiter := mutationLimiter
			if !hasAuth {
				if _, isReadOnly := readOnlyProcedures[r.URL.Path]; isReadOnly && readLimiter != nil {
					activeLimiter = readLimiter
				}
			}

			ip := extractIP(r.RemoteAddr)
			if activeLimiter == nil || !activeLimiter.getLimiter(ip).Allow() {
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

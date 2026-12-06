package main

import (
	"context"
	"net"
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
	}

	// Background cleanup of stale rate limit entries
	go func() {
		ticker := time.NewTicker(cleanTTL)
		defer ticker.Stop()
		for range ticker.C {
			rl.cleanup()
		}
	}()

	return rl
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

// readOnlyProcedures lists safe read-only query RPCs eligible for the higher read rate limit.
// Sensitive reads (e.g. GetCommunityPayoutStatus calling Stripe, ValidatePassword, ExportParticipants)
// and all mutation or unknown RPCs intentionally stay on the strict mutation limiter (fail-closed).
var readOnlyProcedures = map[string]struct{}{
	"/zenao.v1.ZenaoService/GetUserInfo":                {},
	"/zenao.v1.ZenaoService/GetEventGatekeepers":        {},
	"/zenao.v1.ZenaoService/GetEventTickets":            {},
	"/zenao.v1.ZenaoService/GetUserOrders":              {},
	"/zenao.v1.ZenaoService/GetOrderDetails":            {},
	"/zenao.v1.ZenaoService/GetCommunityAdministrators": {},
	"/zenao.v1.ZenaoService/GetUserTeams":               {},
	"/zenao.v1.ZenaoService/GetTeamMembers":             {},
	"/zenao.v1.ZenaoService/EntityRoles":                {},
	"/zenao.v1.ZenaoService/EntitiesWithRoles":          {},
	"/zenao.v1.ZenaoService/GetCommunity":               {},
	"/zenao.v1.ZenaoService/ListCommunities":            {},
	"/zenao.v1.ZenaoService/ListCommunitiesByEvent":     {},
	"/zenao.v1.ZenaoService/ListCommunitiesByUserRoles": {},
	"/zenao.v1.ZenaoService/GetEvent":                   {},
	"/zenao.v1.ZenaoService/ListEvents":                 {},
	"/zenao.v1.ZenaoService/ListEventsByUserRoles":      {},
	"/zenao.v1.ZenaoService/GetPost":                    {},
	"/zenao.v1.ZenaoService/GetFeedPosts":               {},
	"/zenao.v1.ZenaoService/GetChildrenPosts":           {},
	"/zenao.v1.ZenaoService/GetPoll":                    {},
	"/zenao.v1.ZenaoService/GetUsersProfile":            {},
}

// NewRateLimitInterceptor creates a ConnectRPC unary interceptor that enforces
// tiered per-IP rate limiting across read-only queries and mutation/sensitive RPCs.
// Any procedure not explicitly allowlisted in readOnlyProcedures defaults to mutationLimiter.
func NewRateLimitInterceptor(mutationLimiter, readLimiter *RateLimiter) connect.UnaryInterceptorFunc {
	interceptor := func(next connect.UnaryFunc) connect.UnaryFunc {
		return connect.UnaryFunc(func(
			ctx context.Context,
			req connect.AnyRequest,
		) (connect.AnyResponse, error) {
			proc := req.Spec().Procedure
			if proc == "/zenao.v1.ZenaoService/Health" {
				return next(ctx, req)
			}

			activeLimiter := mutationLimiter
			if _, isReadOnly := readOnlyProcedures[proc]; isReadOnly && readLimiter != nil {
				activeLimiter = readLimiter
			}

			ip := extractIP(req.Peer().Addr)
			if activeLimiter == nil || !activeLimiter.getLimiter(ip).Allow() {
				return nil, connect.NewError(
					connect.CodeResourceExhausted,
					nil,
				)
			}

			return next(ctx, req)
		})
	}
	return connect.UnaryInterceptorFunc(interceptor)
}
